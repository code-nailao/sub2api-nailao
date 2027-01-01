"""Durable evidence for Main's one-off commands before any slot is changed."""

from __future__ import annotations

import contextlib
import re
import secrets
import subprocess
from typing import Any

import deploy

INTERRUPTED = "Preparation interrupted. Inspect the saved operations, then run 'resume' or 'abort'."
OP_LABEL = "com.sources.deploy.prepare-operation"
ID = re.compile(r"[0-9a-f]{64}")
IMAGE_ID = re.compile(r"sha256:[0-9a-f]{64}")
TIMEOUT = deploy.DOCKER_STATUS_TIMEOUT_SECONDS
OPERATIONS = {
    ("background", "-list-pending-migrations"): "list migrations",
    ("background", "-check-migration-admission"): "migration admission",
    ("background", "-migrate-only"): "apply migrations",
    ("serving", "-check-startup"): "check serving",
    ("background", "-check-startup"): "check background",
    ("serving", "-export-web-assets"): "export assets",
}


def _process(info: dict[str, Any]) -> dict[str, Any]:
    return info.get("State") or {}


class Preparation:
    def __init__(self, runner: Any, state: dict[str, Any], target: deploy.Target, progress: dict[str, Any]):
        self.runner, self.ops, self.cfg = runner, runner.ops, runner.cfg
        self.state, self.target, self.progress = state, target, progress
        self.operations = progress["operations"]
        self.recovering = False
        self.completed_checks = set()

    @classmethod
    def begin(cls, runner: Any, state: dict[str, Any], target: deploy.Target, **options: bool) -> Preparation:
        progress = {"phase": "preparing", "step": "list migrations", "since": deploy.now(),
                    "target": target.view(), "current": state["current"], "image_id": target.image_id,
                    "fingerprints": runner.hold_fingerprints(), "options": options,
                    "operations": {}, "id": secrets.token_hex(16)}
        run = cls(runner, state, target, progress)
        progress["current_containers"] = run.slots(state["current"], idle=False)
        progress["target_containers"] = run.slots(target.view(), idle=True)
        fresh = deploy.load_state(runner.cfg)
        if fresh.get("in_progress") or fresh.get("current") != state["current"]:
            raise deploy.DeployError("release state changed before preparing")
        run.save(fresh)
        return run

    @classmethod
    def reopen(cls, runner: Any, state: dict[str, Any]) -> Preparation:
        progress = state["in_progress"]
        try:
            current = state["current"]
            target = deploy.Target.from_view(progress["target"], runner.cfg.runtime_token_file)
            target.image_id = progress["image_id"]
            cfg_target = runner.cfg.slot_view(target.slot)
            matches = (target.slot != current["slot"] and target.containers == cfg_target["containers"]
                       and target.ports == cfg_target["ports"]
                       and not set(target.containers.values()) & set(current["containers"].values())
                       and IMAGE_ID.fullmatch(target.image_id))
        except (KeyError, TypeError, ValueError) as err:
            raise deploy.DeployError("prepared slot or image identity could not be read") from err
        if not matches:
            raise deploy.DeployError("prepared slot or image identity does not match configuration")
        run = cls(runner, state, target, progress)
        run.recovering = True
        run.completed_checks = {role for role in deploy.ROLES
                                if run.operations.get(f"check {role}", {}).get("stage") in
                                ("starting", "cleanup", "done")}
        return run

    def slots(self, view: dict[str, Any], *, idle: bool) -> dict[str, Any]:
        identities = {}
        for role in deploy.ROLES:
            name = view["containers"][role]
            info, missing = self.runner.inspect_or_missing(name)
            if missing:
                identities[role] = None
                continue
            live = _process(info or {})
            if (not info or not info.get("Id") or info.get("Name") != "/" + name or not live.get("StartedAt")
                    or type(live.get("Running")) is not bool or live.get("Restarting")
                    or (idle and live["Running"])):
                raise deploy.DeployError(f"cannot confirm the {'idle target' if idle else 'current'} {role} identity")
            identities[role] = {"id": info["Id"], "started_at": live["StartedAt"],
                                "image": info.get("Image"), "running": live["Running"]}
        return identities

    def verify_context(self, *, recovery: bool) -> None:
        fresh = self.own_state()
        current = fresh["current"]
        self.runner.check_hold_fingerprints(self.progress["fingerprints"])
        if self.slots(self.target.view(), idle=True) != self.progress["target_containers"]:
            raise deploy.DeployError("target slot changed during preparation")
        if not recovery:
            return
        current_ids = self.slots(current, idle=False)
        if (current_ids != self.progress["current_containers"]
                or any(not item or not item["running"] for item in current_ids.values())):
            raise deploy.DeployError("current container generation changed during preparation")
        serving, admin, known = deploy.observe_upstream_ports(self.cfg, self.ops)
        if not known or serving != [current["ports"]["serving"]] or admin != current["ports"]["background"]:
            raise deploy.DeployError("current release and managed route disagree; preparation retained")
        reload = fresh.get("serving_last_reload")
        if reload is not None and (reload.get("reload_confirmed") is not True
                                   or reload.get("after_sha256") != self.progress["fingerprints"]["upstream_fingerprint"]):
            raise deploy.DeployError("managed route reload is not confirmed; preparation retained")
        if (not self.runner.background_answering(current)
                or not self.runner.held_serving_readiness(current, "serving")[1]):
            raise deploy.DeployError("current serving or background lock could not be confirmed healthy")

    def own_state(self) -> dict[str, Any]:
        fresh = deploy.load_state(self.cfg)
        if ((fresh.get("in_progress") or {}).get("id") != self.progress["id"]
                or fresh.get("current") != self.progress["current"]):
            raise deploy.DeployError("release state changed during preparation")
        return fresh

    def save(self, fresh: dict[str, Any] | None = None) -> None:
        if self.ops.dry_run:
            return
        updated = self.own_state() if fresh is None else fresh
        updated["in_progress"] = self.progress
        deploy.save_state(self.cfg, updated)
        self.state["in_progress"] = self.progress

    def clear(self) -> None:
        if not self.ops.dry_run:
            fresh = self.own_state()
            fresh["in_progress"] = None
            deploy.save_state(self.cfg, fresh)
            self.state["in_progress"] = None

    def has_export_intent(self) -> bool:
        return "export assets" in self.operations

    def asset_receipt(self) -> dict[str, Any]:
        return self.operations["export assets"]["assets"]

    def _inspect(self, operation: dict[str, Any]) -> tuple[dict[str, Any] | None, bool]:
        info, missing = self.runner.inspect_or_missing(operation["container"])
        if info is None:
            container_id = operation.get("container_id")
            if missing and container_id:
                # Names may disappear without deleting their recorded ID.
                present = self.ops.container_id_present(container_id, timeout=TIMEOUT)
                if present is None:
                    return None, False
                if present:
                    raise deploy.DeployError("one-off name changed while its exact container ID still exists")
            return None, missing
        config = info.get("Config") or {}
        labels = config.get("Labels") or {}
        restart = (info.get("HostConfig") or {}).get("RestartPolicy") or {}
        cid = info.get("Id") or ""
        if (not ID.fullmatch(cid) or info.get("Name") != "/" + operation["container"]
                or info.get("Image") != self.target.image_id
                or config.get("Entrypoint") != ["/app/sub2api"] or config.get("Cmd") != operation["command"]
                or labels.get(OP_LABEL) != operation["nonce"] or restart.get("Name") != "no"
                or (operation.get("container_id") and cid != operation["container_id"])):
            raise deploy.DeployError(f"{self.progress['step']}: one-off container identity changed; left in place")
        return info, False

    def _require_info(self, operation: dict[str, Any]) -> dict[str, Any]:
        info, _ = self._inspect(operation)
        if info is None:
            raise deploy.DeployError(f"{self.progress['step']}: one-off creation or execution outcome is unknown")
        return info

    def _remove(self, operation: dict[str, Any]) -> None:
        info, missing = self._inspect(operation)
        if missing:
            return
        if info is None or _process(info).get("Running") is not False:
            raise deploy.DeployError("cannot confirm stopped one-off before removal")
        try:
            self.ops.run(["docker", "rm", info["Id"]], mutate=True, timeout=TIMEOUT)
        except (deploy.DeployError, OSError, subprocess.SubprocessError, KeyboardInterrupt) as err:
            with contextlib.suppress(OSError, ValueError, subprocess.SubprocessError, deploy.DeployError):
                _, missing = self._inspect(operation)
                if missing:
                    return
            raise deploy.OneOffUnconfirmed(operation["container"], "cleanup", str(err)) from err

    def _create(self, operation: dict[str, Any], mounts: list[Any]) -> None:
        role = operation["role"]
        role_mounts = [mount for mount in self.cfg.mounts["common"] + self.cfg.mounts[role]
                       if not mount.per_container_copy]
        args = ["docker", "create", "--name", operation["container"], "--user", self.cfg.user,
                "--entrypoint", "/app/sub2api", "--restart=no", "--network", self.cfg.networks[0],
                "--label", "com.sources.deploy.role=oneoff", "--label", f"{OP_LABEL}={operation['nonce']}"]
        args += self.runner.docker_env_args(role) + self.runner.mount_args(role_mounts + mounts)
        args += [self.target.image_id, *operation["command"]]
        try:
            receipt = self.ops.run(args, mutate=True).stdout.strip()
        except (deploy.DeployError, OSError, subprocess.SubprocessError, KeyboardInterrupt) as err:
            raise deploy.OneOffUnconfirmed(operation["container"], "create", str(err)) from err
        if not ID.fullmatch(receipt):
            raise deploy.DeployError("Docker did not return an exact one-off ID")
        operation.update(stage="created", container_id=receipt)
        self.save()

    def _unstarted(self, operation: dict[str, Any]) -> dict[str, Any]:
        info = self._require_info(operation)
        live = _process(info)
        if (live.get("Status") != "created" or live.get("Running") is not False
                or not re.fullmatch(r"0001-01-01T00:00:00(?:\.0+)?Z", live.get("StartedAt") or "")):
            raise deploy.DeployError("cannot confirm that the one-off was never started")
        return info

    def _start(self, operation: dict[str, Any], timeout: float) -> str:
        info = self._unstarted(operation)
        networks = (info.get("NetworkSettings") or {}).get("Networks") or {}
        cid = info["Id"]
        if self.cfg.networks[0] not in networks or set(networks) - set(self.cfg.networks):
            raise deploy.DeployError("unexpected one-off container networks")
        for network in self.cfg.networks[1:]:
            if network not in networks:
                self.ops.run(["docker", "network", "connect", network, cid], mutate=True)
        operation.update(stage="starting", container_id=cid)
        self.save()
        proc = self.ops.run(["docker", "start", "--attach", cid], mutate=True, timeout=timeout, check=False)
        if proc.returncode:
            raise deploy.DeployError(f"{self.progress['step']}: one-off exited with code {proc.returncode}; "
                                     "container retained for inspection")
        return proc.stdout

    def _exited(self, operation: dict[str, Any]) -> dict[str, Any]:
        live = _process(self._require_info(operation))
        if (live.get("Status") != "exited" or live.get("Running") is not False or live.get("Restarting")
                or type(live.get("ExitCode")) is not int):
            raise deploy.DeployError(f"{self.progress['step']}: one-off execution outcome is unknown; "
                                     "wait for exit and inspect 'status'")
        return live

    def _successful_exit(self, key: str, operation: dict[str, Any], *, recovering: bool) -> None:
        exit_state = self._exited(operation)
        if exit_state["ExitCode"] != 0 or exit_state.get("OOMKilled"):
            raise deploy.DeployError(f"{key}: one-off did not complete successfully; container retained")
        if recovering and key == "export assets":
            # A log count does not reconstruct the published bytes if the driver
            # died before saving their digest.
            raise deploy.DeployError("export exited without a saved asset receipt; inspect or abort preparation")

    def _capture(self, key: str, operation: dict[str, Any], output: str | None) -> None:
        self._successful_exit(key, operation, recovering=output is None)
        if output is None:
            output = "" if key == "apply migrations" else self.ops.run(
                ["docker", "logs", "--tail", "100", operation["container_id"]],
                mutate=False, timeout=TIMEOUT).stdout
        result = ""
        if key == "list migrations":
            raw = self.runner.result_line(output, deploy.PENDING_PREFIX)
            if raw and (not re.fullmatch(r"[A-Za-z0-9_.-]+\.sql(?:,[A-Za-z0-9_.-]+\.sql)*", raw)
                        or len(raw.split(",")) != len(set(raw.split(",")))):
                raise deploy.DeployError("invalid pending migrations receipt")
            result = f"{deploy.PENDING_PREFIX} {raw}"
        elif key == "migration admission":
            receipt = self.runner.migration_admission_receipt(output)
            if receipt:
                result = f"{deploy.MIGRATION_ADMISSION_PREFIX} {receipt}"
        elif operation["command"] == ["-check-startup"]:
            self.runner.result_line(output, deploy.CHECK_PREFIX)
            result = f"{deploy.CHECK_PREFIX} verified"
        elif key == "export assets":
            raw = self.runner.result_line(output, deploy.ASSETS_PREFIX)
            if not re.fullmatch(r"[1-9][0-9]{0,8}", raw):
                raise deploy.DeployError("invalid exported asset count")
            count = int(raw)
            staging = operation["asset_staging"]
            digest = self.ops.publish_assets(staging, self.cfg.assets_dir, count)
            operation["assets"] = {"asset_count": count, "asset_digest": digest}
            self.runner.log(f"   verified {count} public assets (existing files are kept)")
            result = f"{deploy.ASSETS_PREFIX} {count}"
        operation.update(stage="cleanup", result=result)
        self.save()

    @staticmethod
    def tracks(role: str, command: list[str]) -> bool:
        return bool(command) and (role, command[0]) in OPERATIONS

    def migration_will_start(self) -> bool:
        return self.operations.get("apply migrations", {}).get("stage") in (None, "creating", "created")

    def forget_completed(self, key: str) -> None:
        if self.operations.get(key, {}).get("stage") != "done":
            return
        _, missing = self._inspect(self.operations[key])
        if not missing:
            raise deploy.DeployError(f"{key}: cannot confirm the completed one-off is still absent")
        del self.operations[key]
        self.save()

    def refresh_admission(self, image: str, command: list[str]) -> None:
        # An admission result describes a point in time. On resume, reconcile
        # any old attempt before taking a new sample for the upcoming start.
        stage = self.operations.get("migration admission", {}).get("stage")
        if stage in ("starting", "cleanup"):
            self.one_off(image, "background", command, None, deploy.MIGRATION_ADMISSION_TIMEOUT_SECONDS)
        self.forget_completed("migration admission")

    def one_off(self, image: str, role: str, command: list[str],
                mounts: list[Any] | None, timeout: float, *, key: str | None = None) -> str:
        key = key or OPERATIONS[(role, command[0])]
        if self.progress.get("discarding") or image != self.target.image_id:
            raise deploy.DeployError("cannot run a one-off outside its recorded preparation")
        operation = self.operations.get(key)
        self.progress["step"] = key
        if operation is None:
            nonce = secrets.token_hex(16)
            operation = {"role": role, "command": command, "nonce": nonce,
                         "container": f"{self.cfg.name_prefix}-oneoff-{nonce}", "stage": "creating"}
            if key == "export assets":
                operation["asset_staging"] = mounts[0].source
            self.operations[key] = operation
            self.save()
            self._create(operation, mounts or [])
        elif operation["role"] != role or operation["command"] != command:
            raise deploy.DeployError("prepared one-off arguments changed")
        if key == "export assets" and (not mounts or operation["asset_staging"] != mounts[0].source):
            raise deploy.DeployError("prepared asset staging path changed")
        if operation["stage"] == "done" and self.recovering:
            _, missing = self._inspect(operation)
            if not missing:
                raise deploy.DeployError(f"{key}: cannot confirm the completed one-off is still absent")
        if operation["stage"] in ("creating", "created"):
            self._capture(key, operation, self._start(operation, timeout))
        elif operation["stage"] == "starting":
            self._capture(key, operation, None)
        if operation["stage"] == "cleanup":
            self._remove(operation)
            operation["stage"] = "done"
            self.save()
        if operation["stage"] != "done":
            raise deploy.DeployError("invalid preparation stage; inspect 'status'")
        return operation["result"]

    def refresh_check(self, image: str, role: str) -> str:
        # A stale startup receipt is still evidence the operation finished.
        # Recheck live configuration and the read-only migration checksum
        # ledger before relying on it in a new release process.
        key = f"verify {role} startup"
        # A previous resume can itself have stopped after this check ran.
        # Settle its receipt before issuing a fresh read in this process.
        if self.operations.get(key, {}).get("stage") in ("starting", "cleanup"):
            self.one_off(image, role, ["-check-startup"], None, 600, key=key)
        self.forget_completed(key)
        return self.one_off(image, role, ["-check-startup"], None, 600, key=key)

    def review_resume(self) -> None:
        """Reject unknown prior work before any new preparation command runs."""
        if self.progress.get("discarding"):
            raise deploy.DeployError("preparation cleanup is incomplete; retry 'abort'")
        for key, operation in self.operations.items():
            stage = operation["stage"]
            if stage in ("creating", "created"):
                self._unstarted(operation)
            elif stage == "starting":
                self._successful_exit(key, operation, recovering=True)
            elif stage in ("cleanup", "done"):
                info, missing = self._inspect(operation)
                stopped = stage == "cleanup" and _process(info or {}).get("Running") is False
                if not missing and not stopped:
                    raise deploy.DeployError(f"{key}: one-off cleanup outcome is unconfirmed")
            else:
                raise deploy.DeployError(f"{key}: invalid preparation stage; inspect 'status'")
            if self.ops.dry_run:
                self.runner.log(f"   {key}: verified preparation stage {stage}")
        if self.ops.dry_run:
            self.runner.log("DRY-RUN checked the current release, target identities and one-off records.")

    def abort(self) -> None:
        self.verify_context(recovery=True)
        for key, operation in self.operations.items():
            stage = operation["stage"]
            if stage not in ("creating", "created", "starting", "cleanup", "discarding", "done"):
                raise deploy.DeployError(f"{key}: invalid preparation stage; inspect 'status'")
            info, missing = self._inspect(operation)
            if stage == "done":
                if not missing:
                    raise deploy.DeployError(f"{key}: cannot confirm the completed one-off is still absent")
                continue
            if stage not in ("cleanup", "discarding") or not missing:
                if info is None or _process(info).get("Running") is not False:
                    raise deploy.DeployError(f"{key}: no confirmed stopped one-off to discard")
                if stage == "starting":
                    live = self._exited(operation)
                    if key == "apply migrations" and (live["ExitCode"] != 0 or live.get("OOMKilled")):
                        raise deploy.DeployError("migration outcome needs ledger review before abort; container retained")
                elif stage in ("creating", "created") and _process(info).get("Status") != "created":
                    raise deploy.DeployError(f"{key}: unexpected one-off process; container retained")
            if not self.ops.dry_run:
                self.progress["discarding"] = True
                operation.update(stage="discarding", container_id=(info or {}).get("Id") or operation.get("container_id"))
                self.save()
                self._remove(operation)
                operation["stage"] = "done"
                self.save()
        self.clear()
        self.runner.log("DRY-RUN would discard preparation" if self.ops.dry_run else "aborted preparation")
