"""Synthetic, isolated coverage for legacy state and container retirement."""

import copy
import dataclasses
import datetime as dt
import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import deploy  # noqa: E402
import legacy_standby as legacy  # noqa: E402


class LegacyOps(deploy.Ops):
    def __init__(self, root):
        self.logs = []
        super().__init__(log=self.logs.append)
        self.root = root
        self.clock = 0.0
        self.commands = []
        self.writes = []
        self.containers = {}
        self.images = {}
        self.runtime = {}
        self.runtime_reads = 0
        self.drain_requests = []
        self.runtime_hook = None
        self.command_hook = None
        self.inspect_hook = None
        self.inspect_unknown = set()
        self.stop_delay = 0
        self.stop_at = {}
        self.drain_code = 200
        self.nginx_dump = None
        self.upstream_file = None
        self.processes = "101 1 nginx: master process nginx\n102 101 nginx: worker process\n"
        self.boot_id = "synthetic-boot"
        self.proc = {101: (1, 50), 102: (101, 250)}
        self.cgroups = {}
        self.network_members_override = None

    def add(self, name, port, *, running=True, image_ref="example/image@sha256:old"):
        cid = hashlib.sha256(name.encode()).hexdigest()
        self.containers[name] = {
            "Id": cid, "Name": "/" + name, "Image": "sha256:" + hashlib.sha256(image_ref.encode()).hexdigest(),
            "State": {"Running": running, "Restarting": False,
                      "StartedAt": "2026-01-01T00:00:00Z", "Status": "running" if running else "exited"},
            "Config": {"Image": image_ref, "Hostname": cid[:12]},
            "HostConfig": {"RestartPolicy": {"Name": "unless-stopped"}, "NetworkMode": "example-network",
                           "PortBindings": {"8080/tcp": [{"HostIp": "127.0.0.1", "HostPort": str(port)}]}},
            "NetworkSettings": {"Ports": {"8080/tcp": [{"HostIp": "127.0.0.1", "HostPort": str(port)}]},
                                "Networks": {"example-network": {
                "Aliases": [name], "DNSNames": [name, cid[:12]], "IPAddress": "192.0.2.10",
                "NetworkID": "synthetic-network-id", "EndpointID": f"endpoint-{name}"}}},
            "port": port,
        }
        self.runtime[name] = {"instance_id": "instance-" + name, "role": "serving",
                              "ready": True, "draining": False, "owns_background": False,
                              "active_http": 0, "hijacked": 0, "active_images": 0, "unresolved_images": 0}
        return self.containers[name]

    def _find(self, identifier):
        return next((c for name, c in self.containers.items() if identifier in (name, c["Id"])), None)

    def _settle(self, container):
        if container and self.clock >= self.stop_at.get(container["Id"], float("inf")):
            container["State"].update(Running=False, Status="exited")

    def inspect(self, name, *, timeout=30):
        if self.inspect_hook:
            self.inspect_hook(name)
        if name in self.inspect_unknown:
            return None
        container = self._find(name)
        self._settle(container)
        return copy.deepcopy(container)

    def run(self, args, *, mutate, timeout=600, check=True):
        args = list(args)
        self.commands.append((args, mutate, timeout))
        if self.command_hook:
            self.command_hook(args)
        if self.dry_run and mutate:
            return subprocess.CompletedProcess(args, 0, "", "")
        output = ""
        if args[:3] == ["docker", "image", "inspect"]:
            image = self.images.get(args[-1])
            return subprocess.CompletedProcess(args, 0 if image else 1, (image or "") + "\n", "")
        if args[:3] == ["docker", "network", "inspect"]:
            containers = {}
            for name, info in self.containers.items():
                endpoint = info["NetworkSettings"]["Networks"].get("example-network")
                if info["State"]["Running"] and endpoint:
                    containers[info["Id"]] = {"Name": name, "EndpointID": endpoint["EndpointID"]}
            if self.network_members_override is not None:
                containers = self.network_members_override
            output = json.dumps([{"Name": name, "Id": "synthetic-network-id", "Containers": containers}
                                 for name in args[3:] if name != "--"])
        elif args[:4] == ["docker", "container", "inspect", "--"]:
            output = json.dumps([c for c in self.containers.values() if c["Id"] in args[4:]])
        elif args[:3] == ["docker", "container", "ls"]:
            output = "\n".join(c["Id"] if args[-1] == "{{.ID}}" else name
                               for name, c in self.containers.items())
        elif args[:2] == ["docker", "update"]:
            container = self._find(args[-1])
            if container is None:
                raise deploy.DeployError("container missing")
            container["HostConfig"]["RestartPolicy"]["Name"] = args[2].split("=", 1)[1]
        elif args[:2] == ["docker", "kill"]:
            container = self._find(args[-1])
            if container is None:
                raise deploy.DeployError("container missing")
            self.stop_at[container["Id"]] = self.clock + self.stop_delay
            self._settle(container)
        elif args[:2] == ["docker", "rm"]:
            container = self._find(args[-1])
            if container is None or container["State"]["Running"]:
                raise deploy.DeployError("container not stopped")
            self.containers.pop(container["Name"].lstrip("/"))
        elif args[-1:] == ["-T"]:
            output = self.nginx_dump if self.nginx_dump is not None else Path(self.upstream_file).read_text()
        elif args[:1] == ["ps"]:
            output = self.processes
        else:
            raise AssertionError(f"unexpected synthetic command: {args}")
        return subprocess.CompletedProcess(args, 0, output, "")

    def http_json(self, url, token=None, method="GET", body=None, timeout=5):
        port = int(url.split(":")[2].split("/")[0])
        container = next((c for c in self.containers.values() if c["port"] == port), None)
        self._settle(container)
        if container is None or not container["State"]["Running"]:
            return 0, None
        name = container["Name"].lstrip("/")
        runtime = self.runtime[name]
        if method == "POST":
            self.drain_requests.append((url, copy.deepcopy(body)))
            if self.drain_code != 200:
                return self.drain_code, None
            if body != {"instance_id": runtime["instance_id"]}:
                return 409, None
            runtime.update(draining=True, ready=False)
        else:
            self.runtime_reads += 1
            if self.runtime_hook:
                self.runtime_hook(name, self.runtime_reads)
        return 200, copy.deepcopy(runtime)

    def read_text(self, path):
        if path == "/proc/sys/kernel/random/boot_id":
            return self.boot_id + "\n"
        if path.startswith("/proc/") and path.endswith("/stat"):
            pid = int(path.split("/")[2])
            if pid not in self.proc:
                raise FileNotFoundError(path)
            parent, ticks = self.proc[pid]
            fields = ["S", str(parent), *(["0"] * 17), str(ticks)]
            return f"{pid} (nginx (synthetic)) " + " ".join(fields) + "\n"
        if path.startswith("/proc/") and path.endswith("/cgroup"):
            pid = int(path.split("/")[2])
            return self.cgroups.get(pid, "0::/system.slice/nginx.service\n")
        return super().read_text(path)

    def write_file_atomic(self, path, text, mode=0o644):
        self.writes.append(path)
        return super().write_file_atomic(path, text, mode)

    def sleep(self, seconds):
        self.clock += seconds

    def monotonic(self):
        return self.clock


def configuration(root):
    return deploy.Config(
        slots={"a": {"serving": 12001, "standby": 12002, "background": 12003},
               "b": {"serving": 12011, "standby": 12012, "background": 12013}},
        name_prefix="example-main", networks=["example-network"], user="1001:1001",
        memory="1g", cpus="1", pids_limit=512, log_max_size="1m", log_max_file="1",
        env_files={"serving": str(root / "serving.env"), "background": str(root / "background.env")},
        mounts={"common": [], "serving": [], "background": []},
        runtime_token_file=str(root / "runtime.token"), upstream_file=str(root / "upstream.conf"),
        nginx_bin="example-nginx", nginx_error_log=str(root / "error.log"),
        assets_dir=str(root / "assets"), work_dir=str(root), state_file=str(root / "state.json"),
        history_file=str(root / "history.jsonl"), lock_file=str(root / "release.lock"),
        public_health_url="https://example.com/health", cgroup_memory_path=str(root / "memory.current"),
    )


class LegacyStandbyTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.cfg = configuration(self.root)
        self.ops = LegacyOps(self.root)
        self.ops.upstream_file = self.cfg.upstream_file
        self.deployer = deploy.Deployer(self.cfg, self.ops)
        Path(self.cfg.runtime_token_file).write_text("synthetic-runtime-token\n")
        self.current = self.view("a")
        self.previous = self.view("b")
        for view in (self.current, self.previous):
            for role, name in view["containers"].items():
                self.ops.add(name, view["ports"][role], image_ref=view["image"])
        self.name = self.current["containers"]["standby"]
        self.cid = self.ops.containers[self.name]["Id"]
        self.route = ("upstream sources_main_serving {\n"
                      "    zone sources_main_serving 64k;\n"
                      "    server 127.0.0.1:12001 max_fails=0;\n}\n"
                      "upstream sources_main_admin {\n    server 127.0.0.1:12003;\n}\n")
        Path(self.cfg.upstream_file).write_text(self.route)
        self.old_state = {"current": self.current, "previous": self.previous,
                          "slots": {"a": self.current, "b": self.previous}, "in_progress": None,
                          "last_route": {"serving": {"backup": {"port": 12002}}},
                          "last_route_sync": {"result": "ok", "slot": "a", "after_sha256": self.route_hash(),
                                              "finished_at": deploy.now(), "changed": False}}
        deploy.save_state(self.cfg, self.old_state)

    def view(self, slot):
        return {"slot": slot, "image": "example/image@sha256:" + slot,
                "containers": {role: "example-" + slot + "-" + role
                               for role in ("serving", "standby", "background")},
                "ports": copy.deepcopy(self.cfg.slots[slot]),
                "runtime_token_files": {role: self.cfg.runtime_token_file
                                        for role in ("serving", "standby", "background")}}

    def state(self):
        return deploy.load_state(self.cfg)

    def entry(self):
        return next(item for item in self.state()["legacy_standby"] if item["container_id"] == self.cid)

    def route_hash(self):
        return hashlib.sha256(Path(self.cfg.upstream_file).read_bytes()).hexdigest()

    def migrate(self):
        legacy.migrate_state(self.deployer)

    def evidence(self, **overrides):
        checked = dt.datetime.now(dt.timezone.utc).isoformat()
        dump = self.ops.nginx_dump if self.ops.nginx_dump is not None else Path(self.cfg.upstream_file).read_text()
        payload = {"container_id": self.cid, "image_id": self.ops.containers[self.name]["Image"],
                   "upstream_sha256": self.route_hash(), "checked_at": checked,
                   "nginx_reload": {"observed": True, "note": "Synthetic reload accepted and observed",
                                    "observed_at": checked, "config_sha256": hashlib.sha256(dump.encode()).hexdigest(),
                                    "boot_id": "synthetic-boot", "master_pid": 101, "master_started_ticks": 50,
                                    "reload_started_ticks": 200, "before_workers": {"103": 100},
                                    "after_workers": {"102": 250}},
                   "external_routes_verified": True,
                   "external_routes_note": "Synthetic ingress routes to the single serving instance.",
                   "internal_clients_verified": True,
                   "internal_clients_note": "Synthetic clients verified against the remaining serving instance.",
                   "stopped_acceptance_verified": True,
                   "stopped_acceptance_note": "Synthetic health remained stable with the standby stopped."}
        payload.update(overrides)
        path = self.root / "evidence.json"
        path.write_text(json.dumps(payload))
        return str(path)

    def retire(self, **kwargs):
        if "evidence_file" not in kwargs:
            kwargs["evidence_file"] = self.evidence()
        kwargs.setdefault("timeout", 3)
        return legacy.retire_legacy(self.deployer, self.cid, **kwargs)

    def mutations(self):
        return [args for args, mutate, _ in self.ops.commands if mutate]

    def assert_no_signal_or_remove(self):
        self.assertFalse(any(args[:2] in (["docker", "kill"], ["docker", "rm"])
                             for args in self.mutations()))

    def test_complete_old_state_migrates_with_precise_inventory_and_backup(self):
        original = Path(self.cfg.state_file).read_bytes()
        self.migrate()
        state = self.state()
        self.assertFalse(legacy.needs_migration(state))
        self.assertEqual(legacy.TOPOLOGY, state["main_topology"])
        self.assertEqual(2, len(state["legacy_standby"]))
        for _, view in legacy.views(state):
            for field in ("containers", "ports", "runtime_token_files"):
                self.assertNotIn("standby", view[field])
        self.assertEqual(["current", "slots.a"], self.entry()["sources"])
        self.assertEqual(self.ops.containers[self.name]["Image"], self.entry()["image_id"])
        self.assertEqual(self.cfg.runtime_token_file, self.entry()["runtime_token_file"])
        self.assertEqual({"Name": "unless-stopped"}, self.entry()["original_restart_policy"])
        self.assertEqual(self.old_state["last_route"], state["last_route"])
        self.assertEqual(original, Path(state["topology_migration"]["backup_file"]).read_bytes())
        self.assertEqual(hashlib.sha256(original).hexdigest(), state["topology_migration"]["before_sha256"])
        self.assertEqual([], self.mutations())
        self.assertTrue(self.ops.containers[self.name]["State"]["Running"])

    def test_installed_layout_without_slots_preserves_current_previous_and_shared_token(self):
        # Shape of the pre-upgrade tool: no slots or route metadata, and the
        # token file is shared by all roles in both releases. All values are synthetic.
        current, previous = (copy.deepcopy(view) for view in (self.current, self.previous))
        current["deployed_at"] = "2026-01-10T00:00:00+00:00"
        previous["deployed_at"] = "2026-01-09T00:00:00+00:00"
        original = json.dumps({"current": current, "previous": previous, "in_progress": None},
                              ensure_ascii=False, indent=2).replace("\n", "\r\n").encode()
        Path(self.cfg.state_file).write_bytes(original)
        report = deploy.status(self.cfg, self.ops)
        self.assertTrue(report["migration_required"])
        self.assertIn("standby", report["current"]["containers"])
        self.assertIn("standby", report["previous"]["containers"])
        self.assertEqual(original, Path(self.cfg.state_file).read_bytes())
        self.migrate()
        state = self.state()
        self.assertNotIn("slots", state)
        for release in ("current", "previous"):
            migrated = state[release]
            old = current if release == "current" else previous
            self.assertEqual(old["deployed_at"], migrated["deployed_at"])
            self.assertEqual(old["image"], migrated["image"])
            self.assertEqual({"serving", "background"}, set(migrated["containers"]))
            self.assertEqual({"serving", "background"}, set(migrated["runtime_token_files"]))
        self.assertEqual({("current",), ("previous",)},
                         {tuple(item["sources"]) for item in state["legacy_standby"]})
        self.assertEqual({self.cfg.runtime_token_file},
                         {item["runtime_token_file"] for item in state["legacy_standby"]})
        self.assertEqual(original, Path(state["topology_migration"]["backup_file"]).read_bytes())
        self.assertEqual(hashlib.sha256(original).hexdigest(), state["topology_migration"]["before_sha256"])
        self.assertFalse(self.deployer.route()["changed"])
        background = state["current"]["containers"]["background"]
        self.ops.runtime[background].update(role="background", owns_background=True)
        with deploy.release_lock(self.cfg.lock_file):
            receipt = self.deployer.route(sync=True)
        self.assertEqual("ok", receipt["result"])
        self.assertFalse(receipt["changed"])
        self.assertEqual(receipt["after_sha256"], self.state()["last_route_sync"]["after_sha256"])
        self.assertEqual(self.route, Path(self.cfg.upstream_file).read_text())
        self.assertEqual([], self.mutations())

    def test_migration_refuses_a_legacy_role_overlapping_an_active_or_reserved_endpoint(self):
        for field, value in (("containers", self.cfg.container("b", "serving")),
                             ("ports", self.cfg.slots["b"]["background"])):
            with self.subTest(field=field):
                state = copy.deepcopy(self.old_state)
                state["current"][field]["standby"] = value
                deploy.save_state(self.cfg, state)
                before = Path(self.cfg.state_file).read_bytes()
                with self.assertRaisesRegex(deploy.DeployError, "overlaps an active or reserved"):
                    self.migrate()
                self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.ops.writes)

    def test_migration_is_idempotent(self):
        self.migrate()
        before = Path(self.cfg.state_file).read_bytes()
        writes = list(self.ops.writes)
        self.migrate()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual(writes, self.ops.writes)

    def test_old_config_remains_loadable(self):
        path = self.root / "config.json"
        path.write_text(json.dumps(dataclasses.asdict(self.cfg)))
        loaded = deploy.Config.load(str(path))
        self.assertEqual(self.cfg.slots["a"]["standby"], loaded.slots["a"]["standby"])

    def test_any_in_progress_refuses_migration_without_losing_state(self):
        for phase in ("held", "aborting", "deploying", "route-sync"):
            with self.subTest(phase=phase):
                state = copy.deepcopy(self.old_state)
                state["in_progress"] = {"phase": phase, "target": self.previous}
                deploy.save_state(self.cfg, state)
                before = Path(self.cfg.state_file).read_bytes()
                with self.assertRaises(deploy.DeployError):
                    self.migrate()
                self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.mutations())

    def test_empty_in_progress_still_refuses_migration_and_retirement(self):
        state = self.state()
        state["in_progress"] = {}
        deploy.save_state(self.cfg, state)
        before = Path(self.cfg.state_file).read_bytes()
        with self.assertRaises(deploy.DeployError):
            self.migrate()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        state["in_progress"] = None
        deploy.save_state(self.cfg, state)
        self.migrate()
        state = self.state()
        state["in_progress"] = {}
        deploy.save_state(self.cfg, state)
        before = Path(self.cfg.state_file).read_bytes()
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.mutations())

    def test_migration_preserves_a_concurrent_state_update(self):
        replacement = None

        def change_state_while_inspecting(name):
            nonlocal replacement
            if name == self.name and replacement is None:
                state = self.state()
                state["concurrent_note"] = "synthetic concurrent update"
                deploy.save_state(self.cfg, state)
                replacement = Path(self.cfg.state_file).read_bytes()

        self.ops.inspect_hook = change_state_while_inspecting
        with self.assertRaisesRegex(deploy.DeployError, "state changed"):
            self.migrate()
        self.assertIsNotNone(replacement)
        self.assertEqual(replacement, Path(self.cfg.state_file).read_bytes())
        self.assertTrue(legacy.needs_migration(self.state()))
        self.assertEqual([], self.ops.writes)
        self.assertEqual([], self.mutations())

    def test_unknown_or_mismatched_identity_refuses_migration(self):
        for mode in ("unreadable", "missing-image-id", "wrong-name", "different-image-ref"):
            with self.subTest(mode=mode):
                saved = copy.deepcopy(self.ops.containers[self.name])
                if mode == "unreadable":
                    self.ops.inspect_unknown.add(self.name)
                elif mode == "missing-image-id":
                    self.ops.containers[self.name].pop("Image")
                elif mode == "wrong-name":
                    self.ops.containers[self.name]["Name"] = "/different-container"
                else:
                    self.ops.containers[self.name]["Config"]["Image"] = "example/unrelated:other"
                before = Path(self.cfg.state_file).read_bytes()
                with self.assertRaises(deploy.DeployError):
                    self.migrate()
                self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
                self.ops.containers[self.name] = saved
                self.ops.inspect_unknown.clear()

    def test_migration_resolves_recorded_ref_for_container_created_by_image_id(self):
        item = self.ops.containers[self.name]
        item["Config"]["Image"] = item["Image"]
        self.ops.images[self.current["image"]] = item["Image"]
        self.migrate()
        self.assertEqual(item["Image"], self.entry()["image_id"])
        self.assertEqual(self.current["image"], self.entry()["image_ref"])
        self.assertEqual([], self.mutations())

    def test_migration_refuses_a_recorded_ref_that_resolves_to_different_image_id(self):
        item = self.ops.containers[self.name]
        item["Config"]["Image"] = item["Image"]
        self.ops.images[self.current["image"]] = "sha256:" + "9" * 64
        before = Path(self.cfg.state_file).read_bytes()
        with self.assertRaisesRegex(deploy.DeployError, "does not match the recorded release"):
            self.migrate()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.mutations())

    def test_inconsistent_duplicate_reference_refuses_migration(self):
        state = self.state()
        state["slots"]["a"]["ports"]["standby"] += 1
        deploy.save_state(self.cfg, state)
        with self.assertRaises(deploy.DeployError):
            self.migrate()
        self.assertTrue(legacy.needs_migration(self.state()))

    def test_confirmed_absence_is_recorded_without_guessing_an_id(self):
        self.ops.containers.pop(self.name)
        self.migrate()
        item = next(item for item in self.state()["legacy_standby"] if item["name"] == self.name)
        self.assertEqual("missing", item["phase"])
        self.assertIsNone(item["container_id"])
        self.assertEqual([], self.mutations())

    def test_migration_dry_run_preserves_state_and_containers(self):
        self.ops.dry_run = True
        before = Path(self.cfg.state_file).read_bytes()
        self.migrate()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.mutations())

    def test_retirement_requires_explicit_migration(self):
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assertEqual([], self.mutations())

    def test_retirement_refuses_an_unfinished_release(self):
        self.migrate()
        state = self.state()
        state["in_progress"] = {"phase": "held"}
        deploy.save_state(self.cfg, state)
        before = Path(self.cfg.state_file).read_bytes()
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.mutations())

    def test_live_shared_docker_alias_blocks_even_with_manual_evidence_and_idle_runtime(self):
        self.migrate()
        self.ops.containers[self.name]["NetworkSettings"]["Networks"]["example-network"]["Aliases"].append(
            self.cfg.serving_alias)
        with self.assertRaisesRegex(deploy.DeployError, "shared serving alias"):
            self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_previous_shared_alias_is_checked_after_config_changes(self):
        old_alias = self.cfg.serving_alias
        self.migrate()
        self.cfg.serving_alias = "different-serving"
        self.ops.containers[self.name]["NetworkSettings"]["Networks"]["example-network"]["Aliases"].append(old_alias)
        with self.assertRaisesRegex(deploy.DeployError, "shared serving alias"):
            self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_alias_renamed_before_migration_still_blocks_retirement(self):
        old_alias = self.cfg.serving_alias
        self.cfg.serving_alias = "different-serving"
        endpoint = self.ops.containers[self.name]["NetworkSettings"]["Networks"]["example-network"]
        endpoint["Aliases"] = [self.name, old_alias]
        self.migrate()
        with self.assertRaisesRegex(deploy.DeployError, "non-identity .* alias"):
            self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_nginx_reference_to_legacy_name_alias_or_address_blocks_retirement(self):
        self.migrate()
        endpoint = self.ops.containers[self.name]["NetworkSettings"]["Networks"]["example-network"]
        endpoint["GlobalIPv6Address"] = "2001:db8::f"
        hosts = (self.name.upper(), self.name + ".", self.name.upper() + ".", self.cid[:12].upper() + ".",
                 endpoint["IPAddress"], "[2001:0DB8:0:0:0:0:0:000F]")
        for host in hosts:
            with self.subTest(host=host):
                self.ops.nginx_dump = self.route + f"location /example {{ proxy_pass http://{host}:8080; }}\n"
                with self.assertRaisesRegex(deploy.DeployError, "still referenced by Nginx"):
                    self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_custom_hostname_blocks_retirement_with_no_configured_alias(self):
        self.cfg.serving_alias = ""
        info = self.ops.containers[self.name]
        info["Config"]["Hostname"] = "old-service-name"
        # Older Docker may not include DNSNames. A custom hostname still
        # cannot be assumed to be unrelated to service discovery.
        del info["NetworkSettings"]["Networks"]["example-network"]["DNSNames"]
        self.migrate()
        with self.assertRaisesRegex(deploy.DeployError, "non-identity .* alias"):
            self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_extra_alias_reattach_after_drain_blocks_term_even_with_idle_runtime(self):
        self.migrate()

        def attach(args):
            if args[:2] == ["docker", "update"]:
                endpoint = self.ops.containers[self.name]["NetworkSettings"]["Networks"]["example-network"]
                endpoint["DNSNames"].append("PREVIOUS-UNRECORDED-SERVING.")

        self.ops.command_hook = attach
        with self.assertRaisesRegex(deploy.DeployError, "non-identity .* alias"):
            self.retire()
        self.assertEqual(1, len(self.ops.drain_requests))
        self.assert_no_signal_or_remove()
        self.assertTrue(self.ops.containers[self.name]["State"]["Running"])

    def test_disagreement_in_live_docker_network_membership_blocks_drain(self):
        self.migrate()
        self.ops.network_members_override = {}
        with self.assertRaisesRegex(deploy.DeployError, "Docker network and container disagree"):
            self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_noop_route_receipt_does_not_prove_live_nginx_reload(self):
        self.migrate()
        for changed in (False, True):
            with self.subTest(route_sync_changed=changed):
                state = self.state()
                state["last_route_sync"]["changed"] = changed
                deploy.save_state(self.cfg, state)
                with self.assertRaisesRegex(deploy.DeployError, "observed Nginx reload"):
                    self.retire(evidence_file=self.evidence(nginx_reload=None))
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_worker_without_shutdown_title_still_blocks_if_its_old_pid_exists(self):
        self.migrate()
        self.ops.proc[103] = (101, 100)
        with self.assertRaisesRegex(deploy.DeployError, "pre-reload Nginx worker PID still exists"):
            self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_reload_proof_requires_same_master_full_config_and_new_worker_start(self):
        self.migrate()
        path = self.evidence()
        original = json.loads(Path(path).read_text())["nginx_reload"]
        changes = (({"boot_id": "wrong-boot"}, "master process and boot"),
                   ({"master_started_ticks": 40}, "master process and boot"),
                   ({"config_sha256": "wrong-config"}, "full configuration"),
                   ({"after_workers": {"102": 200}}, "distinguish old and new"),
                   ({"after_workers": {"102": 251}}, "current Nginx worker generation"))
        for override, error in changes:
            with self.subTest(override=override):
                path = self.evidence(nginx_reload={**original, **override})
                with self.assertRaisesRegex(deploy.DeployError, error):
                    self.retire(evidence_file=path)
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_default_retirement_drains_then_stops_and_retains_exact_id(self):
        self.migrate()
        info = self.ops.containers[self.name]
        info["Config"]["Hostname"] = self.name.upper() + "."
        info["NetworkSettings"]["Networks"]["example-network"]["DNSNames"].append(self.cid.upper() + ".")
        # A different domain whose first label happens to match the container
        # name is not a direct reference to the old endpoint.
        self.ops.nginx_dump = self.route + f"location /example {{ proxy_pass http://{self.name}.example:8080; }}\n"
        self.retire()
        self.assertEqual("stopped", self.entry()["phase"])
        self.assertFalse(self.ops.containers[self.name]["State"]["Running"])
        self.assertEqual("no", self.ops.containers[self.name]["HostConfig"]["RestartPolicy"]["Name"])
        self.assertEqual([["docker", "update", "--restart=no", self.cid],
                          ["docker", "kill", "--signal=TERM", self.cid]], self.mutations())
        self.assertTrue(self.ops.runtime[self.name]["draining"])

    def test_existing_stopped_container_is_retained_then_explicitly_removable(self):
        self.ops.containers[self.name]["State"].update(Running=False, Status="exited")
        self.migrate()
        self.assertEqual("recorded", self.entry()["phase"])
        with self.assertRaises(deploy.DeployError):
            self.retire(remove=True)
        with self.assertRaises(deploy.DeployError):
            self.retire(evidence_file=None)
        self.assertEqual([], self.mutations())
        self.retire()
        self.assertEqual("stopped", self.entry()["phase"])
        self.assert_no_signal_or_remove()
        with self.assertRaisesRegex(deploy.DeployError, "stopped_acceptance"):
            self.retire(remove=True, evidence_file=self.evidence(stopped_acceptance_verified=False))
        self.assert_no_signal_or_remove()
        self.retire(remove=True)
        self.assertNotIn(self.name, self.ops.containers)
        self.assertEqual("removed", self.entry()["phase"])
        self.assertIn(["docker", "rm", self.cid], self.mutations())

    def test_stopped_legacy_name_reused_by_an_active_role_is_not_retired(self):
        self.ops.containers[self.name]["State"].update(Running=False, Status="exited")
        self.migrate()
        for role in ("serving", "background"):
            with self.subTest(role=role):
                state = self.state()
                original = state["current"]["containers"][role]
                state["current"]["containers"][role] = self.name
                deploy.save_state(self.cfg, state)
                with self.assertRaisesRegex(deploy.DeployError, "active deployment role"):
                    self.retire(evidence_file=None)
                self.assertEqual([], self.mutations())
                self.assertEqual([], self.ops.drain_requests)
                self.assertEqual("recorded", self.entry()["phase"])
                state = self.state()
                state["current"]["containers"][role] = original
                deploy.save_state(self.cfg, state)

    def test_remove_never_stops_a_running_container(self):
        self.migrate()
        with self.assertRaises(deploy.DeployError):
            self.retire(remove=True)
        self.assertEqual([], self.mutations())

    def test_same_name_replacement_and_image_change_are_never_mutated(self):
        self.migrate()
        for field, replacement in (("Id", "different-id"), ("Image", "sha256:different-image")):
            with self.subTest(field=field):
                saved = self.ops.containers[self.name][field]
                self.ops.containers[self.name][field] = replacement
                with self.assertRaises(deploy.DeployError):
                    self.retire()
                self.assertEqual([], self.mutations())
                self.ops.containers[self.name][field] = saved

    def test_changed_port_binding_or_host_network_never_receives_drain(self):
        self.migrate()
        pristine = copy.deepcopy(self.ops.containers[self.name]["HostConfig"])
        variants = (
            {**pristine, "NetworkMode": "host"},
            {**pristine, "PortBindings": {"8080/tcp": [{"HostIp": "0.0.0.0", "HostPort": "12002"}]}},
            {**pristine, "PortBindings": {"8080/tcp": [{"HostIp": "127.0.0.1", "HostPort": "12012"}]}},
            {**pristine, "PortBindings": {}},
        )
        for host_config in variants:
            with self.subTest(host_config=host_config):
                self.ops.containers[self.name]["HostConfig"] = host_config
                with self.assertRaises(deploy.DeployError):
                    self.retire()
                self.assertEqual([], self.ops.drain_requests)
                self.assertEqual([], self.mutations())

    def test_migration_refuses_wrong_port_binding_without_writing(self):
        for section, key in (("HostConfig", "PortBindings"), ("NetworkSettings", "Ports")):
            with self.subTest(section=section):
                original = Path(self.cfg.state_file).read_bytes()
                bindings = self.ops.containers[self.name][section]
                self.ops.containers[self.name][section] = {**bindings, key: {}}
                with self.assertRaises(deploy.DeployError):
                    self.migrate()
                self.ops.containers[self.name][section] = bindings
                self.assertEqual(original, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.ops.writes)

    def test_missing_name_with_existing_id_is_not_treated_as_removed(self):
        self.migrate()
        container = self.ops.containers.pop(self.name)
        container["Name"] = "/renamed-container"
        self.ops.containers["renamed-container"] = container
        with self.assertRaises(deploy.DeployError):
            self.retire(evidence_file=None)
        self.assertNotEqual("removed", self.entry()["phase"])
        self.assertEqual([], self.mutations())

    def test_confirmed_removed_container_is_idempotent(self):
        self.migrate()
        self.ops.containers.pop(self.name)
        self.retire(evidence_file=None)
        self.assertEqual("removed", self.entry()["phase"])
        self.retire(evidence_file=None)
        self.assertEqual([], self.mutations())

    def test_worker_and_route_preconditions_block_signals(self):
        self.migrate()
        cases = ("old-worker", "no-worker", "other-master", "wrong-parent", "route-reference", "route-mismatch",
                 "wrong-current", "direct-legacy-port", "legacy-alias", "legacy-ip", "missing-sync")
        for mode in cases:
            with self.subTest(mode=mode):
                original_state = self.state()
                self.ops.processes = "101 1 nginx: master process nginx\n102 101 nginx: worker process\n"
                self.ops.nginx_dump = None
                Path(self.cfg.upstream_file).write_text(self.route)
                if mode == "old-worker":
                    self.ops.processes += "103 101 nginx: worker process is shutting down\n"
                elif mode == "no-worker":
                    self.ops.processes = ""
                elif mode == "other-master":
                    self.ops.processes += "109 1 nginx: master process another-config\n"
                elif mode == "wrong-parent":
                    self.ops.processes = self.ops.processes.replace("102 101", "102 1")
                elif mode in ("route-reference", "wrong-current"):
                    changed_port = ":12002" if mode == "route-reference" else ":12011"
                    Path(self.cfg.upstream_file).write_text(self.route.replace(":12001", changed_port))
                    state = self.state()
                    state["last_route_sync"]["after_sha256"] = self.route_hash()
                    deploy.save_state(self.cfg, state)
                elif mode == "route-mismatch":
                    self.ops.nginx_dump = self.route.replace(":12001", ":12011")
                elif mode in ("direct-legacy-port", "legacy-alias", "legacy-ip"):
                    direct = {"direct-legacy-port": "localhost:12002", "legacy-alias": f"{self.cid[:12]}:8080",
                              "legacy-ip": "192.0.2.10:8080"}[mode]
                    self.ops.nginx_dump = self.route + f"location /example {{ proxy_pass http://{direct}; }}\n"
                else:
                    state = self.state()
                    state.pop("last_route_sync")
                    deploy.save_state(self.cfg, state)
                with self.assertRaises(deploy.DeployError):
                    self.retire()
                self.assertEqual([], self.mutations())
                deploy.save_state(self.cfg, original_state)

    def test_container_nginx_processes_do_not_hide_the_host_master(self):
        self.migrate()
        self.ops.processes = (
            "101 1 nginx: master process /usr/sbin/nginx -g daemon on\n"
            "102 101 nginx: worker process\n"
            "701 700 nginx: master process nginx -g daemon off;\n"
            "702 701 nginx: worker process\n"
        )
        self.ops.proc = {101: (1, 50), 102: (101, 250), 701: (700, 60), 702: (701, 90)}
        self.ops.cgroups = {701: "0::/system.slice/docker-abc123.scope\n",
                            702: "0::/system.slice/docker-abc123.scope\n"}
        self.retire()
        self.assertEqual("stopped", self.entry()["phase"])
        self.assertIn(["docker", "kill", "--signal=TERM", self.cid], self.mutations())

    def test_container_nginx_does_not_become_the_only_master(self):
        self.migrate()
        self.ops.processes = ("701 700 nginx: master process nginx -g daemon off;\n"
                              "702 701 nginx: worker process\n")
        self.ops.proc = {701: (700, 60), 702: (701, 90)}
        self.ops.cgroups = {701: "0::/system.slice/docker-abc123.scope\n",
                            702: "0::/system.slice/docker-abc123.scope\n"}
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assert_no_signal_or_remove()

    def test_private_evidence_requires_identity_freshness_and_internal_confirmation(self):
        self.migrate()
        old = dt.datetime.now(dt.timezone.utc) - dt.timedelta(hours=1)
        future = dt.datetime.now(dt.timezone.utc) + dt.timedelta(hours=1)
        overrides = ({"container_id": "other"}, {"image_id": "other"}, {"upstream_sha256": "other"},
                     {"checked_at": old.isoformat()}, {"checked_at": future.isoformat()},
                     {"checked_at": "2026-01-01T00:00:00"}, {"internal_clients_verified": False},
                     {"internal_clients_note": ""}, {"external_routes_verified": False},
                     {"external_routes_note": ""}, {"external_routes_note": ["not a note"]})
        for override in overrides:
            with self.subTest(override=override):
                with self.assertRaises(deploy.DeployError):
                    self.retire(evidence_file=self.evidence(**override))
        with self.assertRaises(deploy.DeployError):
            self.retire(evidence_file=None)
        path = self.root / "bad-evidence.json"
        path.write_text("[]")
        with self.assertRaises(deploy.DeployError):
            self.retire(evidence_file=str(path))
        self.assertEqual([], self.mutations())

    def test_malformed_evidence_fields_raise_deploy_error_and_preserve_inventory(self):
        self.migrate()
        before = self.entry()
        for checked_at in (None, 42, [], {}):
            with self.subTest(checked_at=checked_at):
                with self.assertRaises(deploy.DeployError):
                    self.retire(evidence_file=self.evidence(checked_at=checked_at))
                after = self.entry()
                self.assertEqual(before["container_id"], after["container_id"])
                self.assertEqual(before["image_id"], after["image_id"])
                self.assertEqual("recorded", after["phase"])
                self.assertTrue(after["last_error"])
        path = self.root / "malformed-evidence.json"
        for payload in (None, 42, [], "invalid"):
            with self.subTest(payload=payload):
                path.write_text(json.dumps(payload))
                with self.assertRaises(deploy.DeployError):
                    self.retire(evidence_file=str(path))
                self.assertEqual(before["container_id"], self.entry()["container_id"])
                self.assertEqual("recorded", self.entry()["phase"])
                self.assertTrue(self.entry()["last_error"])
        self.assertEqual([], self.mutations())

    def test_every_activity_counter_blocks_term_until_it_is_zero(self):
        self.migrate()
        for counter in legacy.COUNTERS:
            with self.subTest(counter=counter):
                self.ops.runtime[self.name][counter] = 1
                with self.assertRaises(deploy.DeployError):
                    self.retire(timeout=2)
                self.assert_no_signal_or_remove()
                self.assertEqual("draining", self.entry()["phase"])
                self.ops.runtime[self.name][counter] = 0
        self.retire()
        self.assertEqual("stopped", self.entry()["phase"])

    def test_admission_work_and_unknown_runtime_counters_block_term(self):
        self.migrate()
        pristine = copy.deepcopy(self.ops.runtime[self.name])
        admission = {"active": 0, "pending_legacy": 0, "switching": False, "faulted": False}
        for field in admission:
            with self.subTest(field=field):
                self.ops.runtime[self.name] = copy.deepcopy(pristine)
                self.ops.runtime[self.name]["admission"] = {**admission, field: True if type(admission[field]) is bool else 1}
                with self.assertRaises(deploy.DeployError):
                    self.retire(timeout=1)
                self.assert_no_signal_or_remove()
        for field in legacy.COUNTERS:
            for value in (None, True, -1):
                with self.subTest(field=field, value=value):
                    self.ops.runtime[self.name] = copy.deepcopy(pristine)
                    self.ops.runtime[self.name][field] = value
                    with self.assertRaises(deploy.DeployError):
                        self.retire()
                    self.assert_no_signal_or_remove()
        self.ops.runtime[self.name] = copy.deepcopy(pristine)
        self.ops.runtime[self.name].pop("hijacked")
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assert_no_signal_or_remove()

    def test_drain_rejection_does_not_signal(self):
        self.migrate()
        self.ops.drain_code = 409
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assert_no_signal_or_remove()
        self.assertEqual("drain_requested", self.entry()["phase"])

    def test_wrong_runtime_role_or_unknown_admission_cannot_signal(self):
        self.migrate()
        pristine = copy.deepcopy(self.ops.runtime[self.name])
        changes = ({"role": "background"}, {"owns_background": True}, {"ready": None},
                   {"draining": None}, {"instance_id": ""}, {"admission": {}},
                   {"admission": {"active": 0, "pending_legacy": 0, "switching": False}},
                   {"admission": {"active": True, "pending_legacy": 0, "switching": False, "faulted": False}})
        for fields in changes:
            with self.subTest(fields=fields):
                self.ops.runtime[self.name] = {**pristine, **fields}
                with self.assertRaises(deploy.DeployError):
                    self.retire()
                self.assert_no_signal_or_remove()

    def test_restart_during_initial_runtime_probe_never_receives_drain(self):
        self.migrate()
        def restart(name, reads):
            if name == self.name and reads == 1:
                self.ops.containers[name]["State"]["StartedAt"] = "2026-01-02T00:00:00Z"
        self.ops.runtime_hook = restart
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assertEqual([], self.ops.drain_requests)
        self.assertEqual([], self.mutations())

    def test_work_arriving_after_idle_probe_is_caught_before_term(self):
        self.migrate()
        def arrive(name, reads):
            if name == self.name and reads == 2:
                self.ops.runtime[name]["active_http"] = 1
        self.ops.runtime_hook = arrive
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assert_no_signal_or_remove()

    def test_nginx_workers_changed_after_disabling_restart_blocks_term(self):
        self.migrate()

        def reload_while_draining(args):
            if args[:2] == ["docker", "update"]:
                self.ops.processes = self.ops.processes.replace("102 101", "104 101")

        self.ops.command_hook = reload_while_draining
        with self.assertRaisesRegex(deploy.DeployError, "current Nginx worker generation"):
            self.retire()
        self.assert_no_signal_or_remove()
        self.assertTrue(self.ops.containers[self.name]["State"]["Running"])

    def test_restart_policy_must_be_confirmed_before_term(self):
        self.migrate()

        def ignore_update(args):
            if args[:2] == ["docker", "update"]:
                self.ops.dry_run = True

        self.ops.command_hook = ignore_update
        with self.assertRaisesRegex(deploy.DeployError, "restart policy could not be confirmed"):
            self.retire()
        self.assert_no_signal_or_remove()
        self.assertTrue(self.ops.containers[self.name]["State"]["Running"])

    def test_watch_reports_interrupted_retirement_without_a_state_write(self):
        self.migrate()
        state = self.state()
        item = next(item for item in state["legacy_standby"] if item["container_id"] == self.cid)
        item.update(phase="term_requested", last_error=None)
        deploy.save_state(self.cfg, state)
        before = Path(self.cfg.state_file).read_bytes()
        with deploy.release_lock(self.cfg.lock_file):
            self.assertFalse(any("legacy_retirement_incomplete" in alert["alert"]
                                 for alert in deploy.watch_once(self.cfg, self.ops, {})))
        alerts = [alert for alert in deploy.watch_once(self.cfg, self.ops, {})
                  if "legacy_retirement_incomplete" in alert["alert"]]
        self.assertEqual([self.cid], [alert["container_id"] for alert in alerts])
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.mutations())

    def test_process_generation_change_invalidates_drain_evidence(self):
        self.migrate()
        self.ops.runtime[self.name]["active_http"] = 1
        def restart(name, reads):
            if name == self.name and reads == 2:
                self.ops.runtime[name].update(instance_id="replacement-generation", active_http=0)
        self.ops.runtime_hook = restart
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assert_no_signal_or_remove()
        self.assertIn("generation", self.entry()["last_error"])

    def test_term_timeout_keeps_record_and_retry_does_not_signal_twice(self):
        self.migrate()
        self.ops.stop_delay = 4
        with self.assertRaises(deploy.DeployError):
            self.retire(timeout=2)
        self.assertEqual("stopping", self.entry()["phase"])
        self.assertTrue(self.ops.containers[self.name]["State"]["Running"])
        self.retire(timeout=4, evidence_file=None)
        signals = [args for args in self.mutations() if args[:2] == ["docker", "kill"]]
        self.assertEqual([["docker", "kill", "--signal=TERM", self.cid]], signals)
        self.assertEqual("stopped", self.entry()["phase"])
        self.assertIsNone(self.entry()["last_error"])

    def test_disabling_restart_failure_is_recoverable_without_early_term(self):
        self.migrate()
        def fail_update(args):
            if args[:2] == ["docker", "update"]:
                raise deploy.DeployError("synthetic update failure")
        self.ops.command_hook = fail_update
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assertEqual("restart_disabling", self.entry()["phase"])
        self.assert_no_signal_or_remove()
        self.ops.command_hook = None
        self.retire()
        self.assertEqual("stopped", self.entry()["phase"])

    def test_ambiguous_term_delivery_is_never_replayed(self):
        self.migrate()
        def fail_term(args):
            if args[:2] == ["docker", "kill"]:
                raise subprocess.TimeoutExpired(args, 1)
        self.ops.command_hook = fail_term
        with self.assertRaises(deploy.DeployError):
            self.retire()
        self.assertEqual("term_requested", self.entry()["phase"])
        self.assertIn("unconfirmed", self.entry()["last_error"])
        self.ops.command_hook = None
        with self.assertRaises(deploy.DeployError):
            self.retire(timeout=1)
        signals = [args for args in self.mutations() if args[:2] == ["docker", "kill"]]
        self.assertEqual(1, len(signals))
        self.assertTrue(self.ops.containers[self.name]["State"]["Running"])

    def test_interrupt_retains_phase_without_rolling_back_main(self):
        self.migrate()
        before = self.state()
        def interrupt(args):
            if args[:2] == ["docker", "update"]:
                raise KeyboardInterrupt()
        self.ops.command_hook = interrupt
        with self.assertRaises(deploy.DeployError):
            self.retire()
        after = self.state()
        self.assertEqual(before["current"], after["current"])
        self.assertEqual(before["previous"], after["previous"])
        self.assertIsNone(after["in_progress"])
        self.assertEqual("restart_disabling", self.entry()["phase"])
        self.assertIn("interrupted", self.entry()["last_error"])
        self.assert_no_signal_or_remove()

    def test_remove_rechecks_stopped_state_before_mutating(self):
        self.migrate()
        self.retire()
        fired = False
        def restart_during_verification(args):
            nonlocal fired
            if args[:1] == ["ps"] and not fired:
                fired = True
                self.ops.stop_at.pop(self.cid, None)
                self.ops.containers[self.name]["State"].update(Running=True, Status="running")
        self.ops.command_hook = restart_during_verification
        with self.assertRaises(deploy.DeployError):
            self.retire(remove=True)
        self.assertTrue(fired)
        self.assertFalse(any(args[:2] == ["docker", "rm"] for args in self.mutations()))

    def test_rm_failure_keeps_identity_and_can_be_retried(self):
        self.migrate()
        self.retire()
        def fail_remove(args):
            if args[:2] == ["docker", "rm"]:
                raise deploy.DeployError("synthetic remove failure")
        self.ops.command_hook = fail_remove
        with self.assertRaises(deploy.DeployError):
            self.retire(remove=True)
        self.assertEqual(self.cid, self.entry()["container_id"])
        self.assertEqual("removing", self.entry()["phase"])
        self.ops.command_hook = None
        self.retire(remove=True)
        self.assertEqual("removed", self.entry()["phase"])

    def test_new_route_reference_after_stopping_blocks_deletion(self):
        self.migrate()
        self.retire()
        Path(self.cfg.upstream_file).write_text(self.route.replace(":12001", ":12002"))
        state = self.state()
        state["last_route_sync"]["after_sha256"] = self.route_hash()
        deploy.save_state(self.cfg, state)
        with self.assertRaises(deploy.DeployError):
            self.retire(remove=True)
        self.assertFalse(any(args[:2] == ["docker", "rm"] for args in self.mutations()))
        self.assertIn(self.name, self.ops.containers)

    def test_dry_run_retirement_does_not_change_state_or_runtime(self):
        self.migrate()
        self.ops.dry_run = True
        before = Path(self.cfg.state_file).read_bytes()
        runtime = copy.deepcopy(self.ops.runtime)
        self.retire()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual(runtime, self.ops.runtime)
        self.assertEqual([], self.mutations())


if __name__ == "__main__":
    unittest.main()
