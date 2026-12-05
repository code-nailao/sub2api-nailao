"""Explicit migration and conservative retirement of former standby containers.

The inventory is recovery evidence, not an active deployment role. None of
these operations runs as a side effect of status, release, or rollback.
"""

from __future__ import annotations

import copy
import datetime as dt
import hashlib
import ipaddress
import json
import re
import subprocess
from pathlib import Path
from typing import Any

import deploy

TOPOLOGY = "single-serving-v1"
EVIDENCE_MAX_AGE_SECONDS = 1800
COUNTERS = ("active_http", "hijacked", "active_images", "unresolved_images")
TRANSIENT_PHASES = {"drain_requested", "draining", "restart_disabling", "restart_disabled",
                    "term_requested", "stopping", "removing"}
CONTAINER_ID = re.compile(r"[a-f0-9]{64}")
IMAGE_ID = re.compile(r"sha256:[a-f0-9]{64}")


def views(state: dict[str, Any]):
    for key in ("current", "previous"):
        if state.get(key):
            yield key, state[key]
    for slot, view in (state.get("slots") or {}).items():
        yield f"slots.{slot}", view


def needs_migration(state: dict[str, Any]) -> bool:
    candidates = [view for _, view in views(state)]
    progress = state.get("in_progress") or {}
    candidates += [progress[key] for key in ("target", "current", "expected_current") if progress.get(key)]
    return ("standby" in (progress.get("containers") or {})
            or any("standby" in (view.get(field) or {}) for view in candidates
                   for field in ("containers", "ports", "runtime_token_files")))


def require_migrated(state: dict[str, Any]) -> None:
    if needs_migration(state):
        raise deploy.DeployError("legacy standby state requires 'migrate-state'; resolve any unfinished "
                                 "release with its matching tool before migrating")


def _idle_release(state: dict[str, Any]) -> None:
    if state.get("in_progress") is not None:
        raise deploy.DeployError("an unfinished release is recorded; legacy migration/retirement refused")


def _network_snapshot(info: dict[str, Any]) -> dict[str, Any]:
    return {name: {"aliases": endpoint.get("Aliases") or [],
                   "dns_names": endpoint.get("DNSNames") or [],
                   "address": endpoint.get("IPAddress") or "",
                   "address_v6": endpoint.get("GlobalIPv6Address") or ""}
            for name, endpoint in (info.get("NetworkSettings", {}).get("Networks") or {}).items()}


def _verify_port(info: dict[str, Any], port: int) -> None:
    host = info.get("HostConfig") or {}
    expected = [{"HostIp": "127.0.0.1", "HostPort": str(port)}]
    configured = (host.get("PortBindings") or {}).get("8080/tcp")
    published = ((info.get("NetworkSettings") or {}).get("Ports") or {}).get("8080/tcp")
    if (host.get("NetworkMode") == "host" or configured != expected
            or ((info.get("State") or {}).get("Running") and published != expected)):
        raise deploy.DeployError("legacy runtime port is not bound exclusively to the recorded loopback endpoint")


def _matches_release_image(ops: deploy.Ops, info: dict[str, Any], image_ref: Any) -> bool:
    if not isinstance(image_ref, str) or not image_ref or image_ref.startswith("-"):
        return False
    if image_ref in (info["Image"], (info.get("Config") or {}).get("Image")):
        return True
    # A tested hold can create/activate its container by local ID while its
    # release view keeps the original ref. Do not pull or retag during migration.
    try:
        local = ops.run(["docker", "image", "inspect", "--format", "{{.Id}}", image_ref], mutate=False,
                        check=False, timeout=deploy.DOCKER_STATUS_TIMEOUT_SECONDS)
    except (OSError, subprocess.SubprocessError):
        return False
    return local.returncode == 0 and local.stdout.strip() == info["Image"]


def migrate_state(deployer: deploy.Deployer) -> None:
    """Caller holds the release lock. Preserve identities before dropping roles."""
    cfg, ops = deployer.cfg, deployer.ops
    state_path = Path(cfg.state_file)
    try:
        original = state_path.read_bytes()
        state = json.loads(original)
    except FileNotFoundError:
        ops.log("no state has been recorded; no migration needed")
        return
    except (OSError, ValueError) as err:
        raise deploy.DeployError("cannot read deployment state; no migration attempted") from err
    if not isinstance(state, dict):
        raise deploy.DeployError("deployment state must be a JSON object; no migration attempted")
    _idle_release(state)
    if not needs_migration(state):
        ops.log("state already uses serving/background; no migration needed")
        return
    digest = hashlib.sha256(original).hexdigest()
    inventory = copy.deepcopy(state.get("legacy_standby") or [])
    by_name = {item["name"]: item for item in inventory}
    declarations: dict[str, dict[str, Any]] = {}
    active = [view for _, view in views(state)] + [cfg.slot_view(slot) for slot in cfg.slots]
    for source, view in views(state):
        containers, ports = view.get("containers") or {}, view.get("ports") or {}
        name = containers.get("standby")
        if not name:
            if "standby" in containers or "standby" in ports or "standby" in (view.get("runtime_token_files") or {}):
                raise deploy.DeployError(f"incomplete standby identity in {source}; state left unchanged")
            continue
        port = ports.get("standby")
        if not isinstance(name, str) or type(port) is not int or not 0 < port < 65536:
            raise deploy.DeployError(f"invalid standby identity in {source}; state left unchanged")
        if any((view.get("containers") or {}).get(role) == name or (view.get("ports") or {}).get(role) == port
               for view in active for role in deploy.ROLES):
            raise deploy.DeployError("legacy standby overlaps an active or reserved deployment role; state left unchanged")
        declaration = {"name": name, "port": port, "image_ref": view.get("image"),
                       "runtime_token_file": (view.get("runtime_token_files") or {}).get("standby")
                       or cfg.runtime_token_file}
        if name in declarations and declaration != declarations[name]:
            raise deploy.DeployError("conflicting standby references; state left unchanged")
        declarations[name] = declaration
        if name in by_name:
            item = by_name[name]
            if any(item.get(key) != value for key, value in declaration.items()):
                raise deploy.DeployError("legacy inventory conflicts with state; state left unchanged")
        else:
            info, missing = deployer.inspect_or_missing(name)
            if info is None and not missing:
                raise deploy.DeployError("cannot confirm standby identity; state left unchanged")
            if info is not None:
                cid, image_id = info.get("Id"), info.get("Image")
                if (not isinstance(cid, str) or not CONTAINER_ID.fullmatch(cid)
                        or not isinstance(image_id, str) or not IMAGE_ID.fullmatch(image_id)
                        or type((info.get("State") or {}).get("Running")) is not bool):
                    raise deploy.DeployError("incomplete Docker identity; state left unchanged")
            if info is not None and (info.get("Name") != "/" + name
                                     or not _matches_release_image(ops, info, declaration["image_ref"])):
                raise deploy.DeployError("Docker identity does not match the recorded release; state left unchanged")
            if info is not None:
                _verify_port(info, port)
            item = {**declaration, "container_id": info.get("Id") if info else None,
                    "image_id": info.get("Image") if info else None, "sources": [], "slots": [],
                    "networks": _network_snapshot(info or {}), "serving_alias": cfg.serving_alias,
                    "original_restart_policy": (info or {}).get("HostConfig", {}).get("RestartPolicy"),
                    "phase": "missing" if missing else "recorded",
                    "observed_running": info["State"]["Running"] if info else None,
                    "recorded_at": deploy.now()}
            inventory.append(item)
            by_name[name] = item
        item["sources"] = sorted(set(item["sources"]) | {source})
        item["slots"] = sorted(set(item["slots"]) | {view.get("slot", source)})
    updated = copy.deepcopy(state)
    for _, view in views(updated):
        for field in ("containers", "ports", "runtime_token_files"):
            if isinstance(view.get(field), dict):
                view[field].pop("standby", None)
    backup = cfg.state_file + ".pre-single-serving-" + digest[:12] + ".json"
    updated.update(main_topology=TOPOLOGY, legacy_standby=inventory,
                   topology_migration={"at": deploy.now(), "before_sha256": digest, "backup_file": backup})
    if ops.dry_run:
        ops.log(f"DRY-RUN migrate standby identities ({len(inventory)}) to a separate recovery inventory")
        return
    if Path(backup).exists() and Path(backup).read_bytes() != original:
        raise deploy.DeployError("migration backup already exists with different content")
    if state_path.read_bytes() != original:
        raise deploy.DeployError("state changed during migration; no state update made")
    ops.write_file_atomic(backup, original.decode(), mode=0o600)
    deploy.save_state(cfg, updated)
    ops.log("state migrated; all legacy containers were left unchanged")


def _remaining(deployer: deploy.Deployer, deadline: float) -> float:
    remaining = deadline - deployer.ops.monotonic()
    if remaining <= 0:
        raise deploy.DeployError("legacy retirement deadline reached; container and recovery record retained")
    return min(remaining, deploy.DOCKER_STATUS_TIMEOUT_SECONDS)


def _identity(deployer: deploy.Deployer, entry: dict[str, Any], deadline: float):
    ops = deployer.ops
    info = ops.inspect(entry["name"], timeout=_remaining(deployer, deadline))
    _remaining(deployer, deadline)
    if info:
        if (info.get("Id") != entry["container_id"] or info.get("Image") != entry["image_id"]
                or info.get("Name") != "/" + entry["name"]):
            raise deploy.DeployError("legacy container identity/image changed; no mutation allowed")
        _verify_port(info, entry["port"])
        if type((info.get("State") or {}).get("Running")) is not bool:
            raise deploy.DeployError("legacy container running state is unknown")
        if info["State"].get("Restarting"):
            raise deploy.DeployError("legacy container is restarting; process identity is unstable")
        if entry.get("process_started_at") and info["State"].get("StartedAt") != entry["process_started_at"]:
            raise deploy.DeployError("legacy container process restarted; old drain evidence cannot be reused")
        return info
    result = ops.run(["docker", "container", "ls", "--all", "--no-trunc", "--format", "{{.ID}}"],
                     mutate=False, timeout=_remaining(deployer, deadline))
    _remaining(deployer, deadline)
    if entry["container_id"] in result.stdout.splitlines():
        raise deploy.DeployError("legacy container name changed or inspection failed; no mutation allowed")
    return None


def _docker_endpoints(info: dict[str, Any]) -> dict[str, Any]:
    endpoints = (info.get("NetworkSettings") or {}).get("Networks")
    if (not isinstance(endpoints, dict) or any(not name or not isinstance(ep, dict)
                                              for name, ep in endpoints.items())):
        raise deploy.DeployError("cannot verify live Docker network endpoints for the legacy ID")
    return endpoints


def _dns_name(name: str) -> str:
    return name.casefold().rstrip(".")


def _identity_dns_names(info: dict[str, Any]) -> set[str]:
    return {_dns_name(info["Name"].lstrip("/")), info["Id"], info["Id"][:12]}


def _shared_aliases(deployer: deploy.Deployer, entry: dict[str, Any]) -> set[str]:
    return {_dns_name(alias) for alias in (deployer.cfg.serving_alias, entry.get("serving_alias")) if alias}


def _docker_hostname(info: dict[str, Any]) -> str:
    name = (info.get("Config") or {}).get("Hostname")
    if name is not None and not isinstance(name, str):
        raise deploy.DeployError("Docker container hostname could not be verified")
    return _dns_name(name) if name else ""


def _reported_dns_names(endpoint: dict[str, Any]) -> set[str]:
    if "Aliases" not in endpoint and "DNSNames" not in endpoint:
        raise deploy.DeployError("Docker endpoint DNS aliases could not be verified")
    result = set()
    for key in ("Aliases", "DNSNames"):
        values = endpoint.get(key)
        if values is not None and (not isinstance(values, list) or not all(isinstance(v, str) for v in values)):
            raise deploy.DeployError("Docker endpoint DNS aliases could not be verified")
        result.update(_dns_name(value) for value in values or [])
    return result


def _reject_legacy_aliases(info: dict[str, Any], shared: set[str]) -> None:
    identity_names = _identity_dns_names(info)
    hostname = _docker_hostname(info)
    for endpoint in _docker_endpoints(info).values():
        names = identity_names | _reported_dns_names(endpoint)
        # Older Docker inspect may not report DNSNames. A custom hostname is
        # not proof of identity, even if it is configured on this container.
        if hostname:
            names.add(hostname)
        if names & shared:
            raise deploy.DeployError("legacy container still publishes the shared serving alias; retained")
        if names - identity_names:
            raise deploy.DeployError("legacy container still publishes a non-identity Docker alias; retained")


def _verify_legacy_aliases_detached(deployer: deploy.Deployer, entry: dict[str, Any], info: dict[str, Any],
                                    deadline: float) -> None:
    aliases = _shared_aliases(deployer, entry)
    _reject_legacy_aliases(info, aliases)
    endpoints = _docker_endpoints(info)
    names = set(endpoints) | set(deployer.cfg.networks)
    result = deployer.ops.run(["docker", "network", "inspect", *sorted(names)], mutate=False,
                               timeout=_remaining(deployer, deadline))
    inspected = json.loads(result.stdout)
    if not isinstance(inspected, list) or not all(isinstance(net, dict) and isinstance(net.get("Name"), str)
                                                 for net in inspected):
        raise deploy.DeployError("cannot verify live Docker network membership for the legacy ID")
    networks = {net.get("Name"): net for net in inspected}
    if set(networks) != names or len(inspected) != len(names):
        raise deploy.DeployError("cannot verify live Docker network membership for the legacy ID")
    for name, network in networks.items():
        members = network.get("Containers")
        if not isinstance(members, dict):
            raise deploy.DeployError("cannot verify live Docker network membership for the legacy ID")
        ep, member = endpoints.get(name), members.get(entry["container_id"])
        if ep is None and entry["container_id"] not in members:
            continue
        if (not ep or not isinstance(member, dict) or member.get("Name") != entry["name"]
                or not ep.get("EndpointID") or ep["EndpointID"] != member.get("EndpointID")
                or not ep.get("NetworkID") or ep["NetworkID"] != network.get("Id")):
            raise deploy.DeployError("Docker network and container disagree on the legacy endpoint; retained")
    fresh = _identity(deployer, entry, deadline)
    if (fresh is None or not fresh["State"]["Running"]
            or fresh["State"].get("StartedAt") != info["State"].get("StartedAt")):
        raise deploy.DeployError("legacy process changed during Docker network verification; retained")
    _reject_legacy_aliases(fresh, aliases)
    if _docker_endpoints(fresh) != endpoints:
        raise deploy.DeployError("legacy Docker endpoints changed during verification; retained")


def _record(deployer: deploy.Deployer, entry: dict[str, Any], **fields) -> None:
    if all(entry.get(key) == value for key, value in fields.items()):
        return
    entry.update(fields, updated_at=deploy.now())
    if deployer.ops.dry_run:
        return
    state = deploy.load_state(deployer.cfg)
    _idle_release(state)
    inventory = state.get("legacy_standby") or []
    for index, item in enumerate(inventory):
        if item.get("container_id") == entry["container_id"]:
            if any(item.get(key) != entry[key] for key in ("name", "image_id", "port", "runtime_token_file")):
                raise deploy.DeployError("legacy recovery inventory changed during retirement")
            inventory[index] = copy.deepcopy(entry)
            break
    else:
        raise deploy.DeployError("legacy recovery inventory changed during retirement")
    state["legacy_standby"] = inventory
    deploy.save_state(deployer.cfg, state)


def _container_scoped(ops: deploy.Ops, pid: int) -> bool:
    """A host may run unrelated Nginx masters inside containers. Their cgroup is
    a Docker scope, so only a master outside one can be the host's own Nginx."""
    try:
        cgroup = ops.read_text(f"/proc/{pid}/cgroup")
    except FileNotFoundError:
        return False
    return any(re.search(r"(?:^|[:/])(?:docker|containerd|kubepods|libpod)[-/][0-9a-z]",
                         line, re.IGNORECASE) for line in cgroup.splitlines())


def _nginx_workers(processes: str,
                   container_scoped: Callable[[int], bool] = lambda _pid: False) -> tuple[int, list[int]]:
    masters = []
    workers = []
    for line in processes.splitlines():
        columns = line.split(None, 2)
        if len(columns) != 3 or not all(col.isdigit() for col in columns[:2]):
            continue
        pid, parent, title = int(columns[0]), int(columns[1]), columns[2]
        nginx_process = title.startswith(("nginx: master process", "nginx: worker process"))
        if nginx_process and container_scoped(pid):
            continue
        if title.startswith("nginx: master process"):
            masters.append(pid)
        if title.startswith("nginx: worker process"):
            if "shutting down" in title:
                raise deploy.DeployError("old Nginx workers are still draining")
            workers.append((pid, parent))
    if len(masters) != 1 or not workers or any(parent != masters[0] for _, parent in workers):
        raise deploy.DeployError("cannot uniquely verify the Nginx master and worker generation")
    return masters[0], sorted(pid for pid, _ in workers)


def _timestamp(value: Any) -> dt.datetime:
    if not isinstance(value, str):
        raise ValueError("timestamp must be a string")
    date = dt.datetime.fromisoformat(value.replace("Z", "+00:00"))
    if date.utcoffset() is None:
        raise ValueError("timezone required")
    return date


def _process_start(ops: deploy.Ops, pid: int) -> tuple[int, int]:
    fields = ops.read_text(f"/proc/{pid}/stat")
    # comm (field 2) is parenthesized and may contain spaces or ')'.
    if not fields.startswith(f"{pid} (") or ")" not in fields:
        raise deploy.DeployError("cannot verify Nginx process start identity")
    tail = fields.rsplit(")", 1)[1].split()
    if len(tail) < 20 or tail[0] in ("Z", "X") or not tail[1].isdigit() or not tail[19].isdigit():
        raise deploy.DeployError("cannot verify Nginx process start identity")
    return int(tail[1]), int(tail[19])


def _worker_start_map(raw: Any) -> dict[int, int]:
    if not isinstance(raw, dict) or not raw:
        raise deploy.DeployError("Nginx reload evidence needs both worker generations")
    if any(not re.fullmatch(r"[1-9][0-9]{0,9}", pid) or type(ticks) is not int or ticks <= 0
           for pid, ticks in raw.items()):
        raise deploy.DeployError("invalid worker start identity in Nginx reload evidence")
    return {int(pid): ticks for pid, ticks in raw.items()}


def _verify_nginx_reload(ops: deploy.Ops, proof: Any, dump: str, master: int, workers: list[int],
                         checked: dt.datetime) -> None:
    if (not isinstance(proof, dict) or proof.get("observed") is not True
            or not isinstance(proof.get("note"), str) or not proof["note"].strip()):
        raise deploy.DeployError("separate evidence of an observed Nginx reload is required; route sync alone is insufficient")
    try:
        if _timestamp(proof.get("observed_at")) > checked:
            raise ValueError("reload after acceptance")
    except ValueError as err:
        raise deploy.DeployError("Nginx reload evidence must predate the retirement check") from err
    if proof.get("config_sha256") != hashlib.sha256(dump.encode()).hexdigest():
        raise deploy.DeployError("Nginx reload evidence does not match the current full configuration")
    boot_id = ops.read_text("/proc/sys/kernel/random/boot_id").strip()
    _, master_started = _process_start(ops, master)
    if (not boot_id or proof.get("boot_id") != boot_id or proof.get("master_pid") != master
            or proof.get("master_started_ticks") != master_started):
        raise deploy.DeployError("Nginx reload evidence does not match the current master process and boot")
    before = _worker_start_map(proof.get("before_workers"))
    after = _worker_start_map(proof.get("after_workers"))
    boundary = proof.get("reload_started_ticks")
    if (type(boundary) is not int or master in before or master in after or before.keys() & after.keys()
            or any(not master_started <= ticks <= boundary for ticks in before.values())
            or any(ticks <= boundary for ticks in after.values())):
        raise deploy.DeployError("Nginx reload evidence does not distinguish old and new worker generations")
    for old in before:
        try:
            ops.read_text(f"/proc/{old}/stat")
        except FileNotFoundError:
            continue
        raise deploy.DeployError("a pre-reload Nginx worker PID still exists; retained")
    if set(after) != set(workers) or any(_process_start(ops, pid) != (master, ticks) for pid, ticks in after.items()):
        raise deploy.DeployError("current Nginx worker generation does not match the observed reload; retained")


def _references_legacy_endpoint(config: str, port: int, info: dict[str, Any]) -> bool:
    # A DNS host may have different casing or a final root label. Keep the
    # token boundaries so, e.g., another domain with that prefix is distinct.
    bare = re.sub(r"#[^\n]*", "", config).casefold()
    if re.search(rf":{port}(?!\d)", bare):
        return True
    names = _identity_dns_names(info)
    hostname = _docker_hostname(info)
    if hostname:
        names.add(hostname)
    addresses_v6 = set()
    for endpoint in _docker_endpoints(info).values():
        names.update(_reported_dns_names(endpoint))
        if endpoint.get("IPAddress"):
            names.add(endpoint["IPAddress"])
        if endpoint.get("GlobalIPv6Address"):
            address = _dns_name(endpoint["GlobalIPv6Address"])
            names.add(address)
            addresses_v6.add(ipaddress.IPv6Address(address.split("%", 1)[0]))
    if any(re.search(rf"(?<![\w.-]){re.escape(name)}\.*(?![\w.-])", bare) for name in names if name):
        return True
    if addresses_v6:
        for address in re.findall(r"\[([0-9a-f:.]+)(?:%[^\]\s]+)?\]", bare):
            try:
                if ipaddress.IPv6Address(address) in addresses_v6:
                    return True
            except ValueError:
                continue
    return False


def _verify_detached(deployer: deploy.Deployer, entry: dict[str, Any], info: dict[str, Any],
                     evidence_file: str | None, deadline: float, *, remove: bool = False) -> dict[str, Any]:
    cfg, ops = deployer.cfg, deployer.ops
    state = _not_active(deployer, entry)
    current, text, expected = deployer.route_plan(state)
    if text != expected:
        raise deploy.DeployError("the managed upstream is not the current single serving route")
    digest = hashlib.sha256(text.encode()).hexdigest()
    receipt = state.get("last_route_sync") or {}
    if (receipt.get("result"), receipt.get("slot"), receipt.get("after_sha256")) != ("ok", current["slot"], digest):
        raise deploy.DeployError("a successful route --sync receipt matching the current upstream is required")
    dump = ops.run([cfg.nginx_bin, "-T"], mutate=False,
                   timeout=_remaining(deployer, deadline)).stdout
    if deploy.loaded_upstream_ports(dump) != deploy.loaded_upstream_ports(text):
        raise deploy.DeployError("cannot verify the configured Nginx route")
    # This checks the on-disk config, not the route inside a live worker.
    # Catch explicit endpoints; indirect variables or other ingresses need the human evidence below.
    if _references_legacy_endpoint(text + "\n" + dump, entry["port"], info):
        raise deploy.DeployError("legacy port, address or alias is still referenced by Nginx")
    processes = ops.run(["ps", "-eo", "pid=,ppid=,args="], mutate=False,
                        timeout=_remaining(deployer, deadline)).stdout
    master, workers = _nginx_workers(processes, lambda pid: _container_scoped(ops, pid))
    if not evidence_file:
        raise deploy.DeployError("private --evidence-file is required to attest external routes and internal clients")
    evidence_bytes = Path(evidence_file).read_bytes()
    evidence = json.loads(evidence_bytes)
    if not isinstance(evidence, dict):
        raise deploy.DeployError("retirement evidence must be a JSON object")
    for key, value in (("container_id", entry["container_id"]), ("image_id", entry["image_id"]),
                       ("upstream_sha256", digest)):
        if evidence.get(key) != value:
            raise deploy.DeployError(f"retirement evidence does not match {key}")
    try:
        checked = _timestamp(evidence.get("checked_at"))
        synced = _timestamp(receipt.get("finished_at"))
        started = _timestamp(info["State"]["StartedAt"]) if info["State"].get("Running") else None
    except (KeyError, ValueError) as err:
        raise deploy.DeployError("retirement evidence, route sync and running process need timezone-qualified timestamps") from err
    age = (dt.datetime.now(dt.timezone.utc) - checked).total_seconds()
    if not 0 <= age <= EVIDENCE_MAX_AGE_SECONDS or checked < synced or (started and checked < started):
        raise deploy.DeployError("retirement evidence is stale, future-dated or predates route sync or this process")
    required = ["external_routes", "internal_clients"]
    if remove:
        required.append("stopped_acceptance")
        try:
            if checked < _timestamp(entry.get("stopped_at")):
                raise deploy.DeployError("removal evidence predates the confirmed stop")
        except ValueError as err:
            raise deploy.DeployError("removal requires a recorded stop timestamp") from err
    for check in required:
        note = evidence.get(f"{check}_note")
        if evidence.get(f"{check}_verified") is not True or not isinstance(note, str) or not note.strip():
            raise deploy.DeployError(f"{check} requires an explicit human verification note")
    _verify_nginx_reload(ops, evidence.get("nginx_reload"), dump, master, workers, checked)
    if deployer.current_upstreams() != text:
        raise deploy.DeployError("upstream changed during legacy retirement verification")
    return {"checked_at": evidence["checked_at"], "upstream_sha256": digest,
            **{f"{check}_verified": True for check in required},
            "evidence_sha256": hashlib.sha256(evidence_bytes).hexdigest(),
            "nginx_master": master, "nginx_workers": workers}


def _not_active(deployer: deploy.Deployer, entry: dict[str, Any]) -> dict[str, Any]:
    state = deploy.load_state(deployer.cfg)
    _idle_release(state)
    if any((view.get("containers") or {}).get(role) == entry["name"]
           or (view.get("ports") or {}).get(role) == entry["port"]
           for _, view in views(state) for role in deploy.ROLES):
        raise deploy.DeployError("legacy container is still an active deployment role")
    return state


def _runtime_valid(runtime: Any, instance: str | None = None, *, drained: bool = False) -> bool:
    if not isinstance(runtime, dict) or not isinstance(runtime.get("instance_id"), str) or not runtime["instance_id"]:
        raise deploy.DeployError("legacy runtime identity is unknown")
    if instance is not None and runtime["instance_id"] != instance:
        raise deploy.DeployError("legacy process generation changed; old drain evidence cannot be reused")
    if runtime.get("role") != "serving" or runtime.get("owns_background") is not False:
        raise deploy.DeployError("legacy runtime is not an ordinary serving process")
    if type(runtime.get("ready")) is not bool or type(runtime.get("draining")) is not bool:
        raise deploy.DeployError("legacy runtime drain state is unknown")
    if any(type(runtime.get(key)) is not int or runtime[key] < 0 for key in COUNTERS):
        raise deploy.DeployError("legacy runtime has missing or invalid activity counters")
    idle = all(runtime[key] == 0 for key in COUNTERS)
    admission = runtime.get("admission")
    if admission is not None:
        if not isinstance(admission, dict) or any(type(admission.get(key)) is not int or admission[key] < 0
                                                 for key in ("active", "pending_legacy")):
            raise deploy.DeployError("legacy runtime admission counters are unknown")
        if any(type(admission.get(key)) is not bool for key in ("switching", "faulted")):
            raise deploy.DeployError("legacy runtime admission state is unknown")
        idle = idle and not any(admission[key] for key in ("active", "pending_legacy", "switching", "faulted"))
    if drained and (runtime["draining"] is not True or runtime["ready"] is not False):
        raise deploy.DeployError("legacy process did not confirm draining")
    return idle


def _restart_disabled(info: dict[str, Any]) -> bool:
    return ((info.get("HostConfig") or {}).get("RestartPolicy") or {}).get("Name") == "no"


def _disable_restart(deployer: deploy.Deployer, entry: dict[str, Any], info: dict[str, Any],
                     deadline: float) -> dict[str, Any]:
    if not _restart_disabled(info):
        _record(deployer, entry, phase="restart_disabling")
        deployer.ops.run(["docker", "update", "--restart=no", entry["container_id"]], mutate=True,
                         timeout=_remaining(deployer, deadline))
    latest = _identity(deployer, entry, deadline)
    if latest is None or not _restart_disabled(latest):
        raise deploy.DeployError("disabled restart policy could not be confirmed on the exact legacy ID")
    _record(deployer, entry, phase="restart_disabled")
    return latest


def _record_stopped(deployer: deploy.Deployer, entry: dict[str, Any], info: dict[str, Any]) -> None:
    if info["State"]["Running"] or not _restart_disabled(info):
        raise deploy.DeployError("legacy exit or disabled restart policy could not be confirmed")
    _record(deployer, entry, phase="stopped", last_error=None,
            stopped_at=entry.get("stopped_at") or dt.datetime.now(dt.timezone.utc).isoformat())
    deployer.ops.log("legacy container is stopped and retained")


def _activity(runtime: dict[str, Any]) -> dict[str, Any]:
    summary = {key: runtime[key] for key in ("draining", "ready", *COUNTERS)}
    if runtime.get("admission") is not None:
        summary["admission"] = {key: runtime["admission"][key]
                                for key in ("active", "pending_legacy", "switching", "faulted")}
    return summary


def retire_legacy(deployer: deploy.Deployer, container_id: str, *, evidence_file: str | None = None,
                  remove: bool = False, timeout: int = 300) -> None:
    """Stop and retain by default; deletion is a separate, explicit invocation."""
    if timeout <= 0:
        raise deploy.DeployError("retirement timeout must be positive")
    if not CONTAINER_ID.fullmatch(container_id):
        raise deploy.DeployError("retirement requires the full recorded container ID")
    state = deploy.load_state(deployer.cfg)
    _idle_release(state)
    require_migrated(state)
    matches = [item for item in state.get("legacy_standby") or [] if item.get("container_id") == container_id]
    if len(matches) != 1:
        raise deploy.DeployError("container ID must identify exactly one recorded legacy standby")
    entry = copy.deepcopy(matches[0])
    ops = deployer.ops
    deadline = ops.monotonic() + timeout
    try:
        _not_active(deployer, entry)
        info = _identity(deployer, entry, deadline)
        if info is None:
            _record(deployer, entry, phase="removed", last_error=None)
            ops.log("legacy container is confirmed absent")
            return
        running = info["State"]["Running"]
        if remove:
            if entry["phase"] not in ("stopped", "removing") or running:
                raise deploy.DeployError("--remove requires a previously confirmed stopped legacy container")
            evidence = _verify_detached(deployer, entry, info, evidence_file, deadline, remove=True)
            latest = _identity(deployer, entry, deadline)
            if latest is None or latest["State"]["Running"] or not _restart_disabled(latest):
                raise deploy.DeployError("legacy exit or disabled restart policy could not be confirmed before removal")
            _record(deployer, entry, phase="removing", verification=evidence, last_error=None)
            ops.run(["docker", "rm", container_id], mutate=True, timeout=_remaining(deployer, deadline))
            if not ops.dry_run and _identity(deployer, entry, deadline) is not None:
                raise deploy.DeployError("legacy removal could not be confirmed")
            _record(deployer, entry, phase="removed", last_error=None)
            ops.log("DRY-RUN would remove the stopped legacy container" if ops.dry_run else "legacy container removed")
            return
        if entry["phase"] in ("term_requested", "stopping"):
            # A crash may happen between sending TERM and recording its result.
            # Do not issue a second signal when delivery is unknown.
            if ops.dry_run:
                ops.log("DRY-RUN would observe the earlier TERM without issuing another signal")
                return
        elif not running:
            if not _restart_disabled(info):
                evidence = _verify_detached(deployer, entry, info, evidence_file, deadline)
                if ops.dry_run:
                    ops.log("DRY-RUN would disable restart for this stopped legacy container and retain it")
                    return
                info = _identity(deployer, entry, deadline)
                if info is None or info["State"]["Running"]:
                    raise deploy.DeployError("legacy container changed before disabling restart")
                _record(deployer, entry, verification=evidence)
                info = _disable_restart(deployer, entry, info, deadline)
            _record_stopped(deployer, entry, info)
            return
        else:
            _reject_legacy_aliases(info, _shared_aliases(deployer, entry))
            evidence = _verify_detached(deployer, entry, info, evidence_file, deadline)
            if ops.dry_run:
                _verify_legacy_aliases_detached(deployer, entry, info, deadline)
                ops.log("DRY-RUN would verify runtime drain, wait for activity to finish, then TERM and retain this ID")
                return
            token = ops.read_text(entry["runtime_token_file"]).strip()
            info = _identity(deployer, entry, deadline)
            if info is None or not info["State"]["Running"] or not info["State"].get("StartedAt"):
                raise deploy.DeployError("legacy process start identity is unavailable")
            runtime = deployer.runtime(entry["port"], token, timeout=_remaining(deployer, deadline))
            _runtime_valid(runtime, entry.get("instance_id"))
            instance = runtime["instance_id"]
            checked = _identity(deployer, entry, deadline)
            if (checked is None or not checked["State"]["Running"]
                    or checked["State"].get("StartedAt") != info["State"]["StartedAt"]):
                raise deploy.DeployError("legacy process changed while reading runtime; drain not sent")
            _verify_legacy_aliases_detached(deployer, entry, checked, deadline)
            _record(deployer, entry, phase="drain_requested", instance_id=instance,
                    process_started_at=info["State"]["StartedAt"], verification=evidence, last_error=None)
            code, runtime = ops.http_json(f"http://127.0.0.1:{entry['port']}/internal/sources/drain", token=token,
                                         method="POST", body={"instance_id": instance}, timeout=_remaining(deployer, deadline))
            if code != 200:
                raise deploy.DeployError("legacy process did not accept drain")
            while True:
                idle = _runtime_valid(runtime, instance, drained=True)
                _record(deployer, entry, phase="draining", last_runtime=_activity(runtime))
                info = _identity(deployer, entry, deadline)
                if info is None or not info["State"]["Running"]:
                    raise deploy.DeployError("legacy process exited during drain; retry to reconcile")
                if idle:
                    break
                ops.sleep(min(1, _remaining(deployer, deadline)))
                runtime = deployer.runtime(entry["port"], token, timeout=_remaining(deployer, deadline))
            latest_evidence = _verify_detached(deployer, entry, info, evidence_file, deadline)
            if latest_evidence != evidence:
                raise deploy.DeployError("legacy retirement evidence or Nginx workers changed during drain; retained for retry")
            info = _identity(deployer, entry, deadline)
            if info is None or not info["State"]["Running"]:
                raise deploy.DeployError("legacy process exited during drain; retry to reconcile")
            info = _disable_restart(deployer, entry, info, deadline)
            if not info["State"]["Running"]:
                _record_stopped(deployer, entry, info)
                return
            _verify_legacy_aliases_detached(deployer, entry, info, deadline)
            latest_evidence = _verify_detached(deployer, entry, info, evidence_file, deadline)
            if latest_evidence != evidence:
                raise deploy.DeployError("legacy retirement evidence or Nginx workers changed before TERM; retained for retry")
            runtime = deployer.runtime(entry["port"], token, timeout=_remaining(deployer, deadline))
            if not _runtime_valid(runtime, instance, drained=True):
                raise deploy.DeployError("legacy process received new work before TERM; retained for retry")
            info = _identity(deployer, entry, deadline)
            if info is None or not info["State"]["Running"] or not _restart_disabled(info):
                raise deploy.DeployError("legacy process or restart policy changed before TERM; retained for retry")
            _reject_legacy_aliases(info, _shared_aliases(deployer, entry))
            if hashlib.sha256(ops.read_text(deployer.cfg.upstream_file).encode()).hexdigest() != evidence["upstream_sha256"]:
                raise deploy.DeployError("upstream changed before TERM; retained for retry")
            _record(deployer, entry, phase="term_requested", last_runtime=_activity(runtime))
            ops.run(["docker", "kill", "--signal=TERM", container_id], mutate=True, timeout=_remaining(deployer, deadline))
            _record(deployer, entry, phase="stopping")
        while True:
            info = _identity(deployer, entry, deadline)
            if info is None:
                _record(deployer, entry, phase="removed", last_error=None)
                ops.log("legacy container is confirmed absent")
                return
            if not info["State"]["Running"]:
                _record_stopped(deployer, entry, info)
                return
            ops.sleep(min(1, _remaining(deployer, deadline)))
    except (deploy.DeployError, OSError, ValueError, subprocess.SubprocessError, KeyboardInterrupt) as err:
        message = str(err) or "interrupted"
        if entry.get("phase") == "term_requested":
            message += "; TERM delivery is unconfirmed: retries only observe, verify delivery before recovery"
        _record(deployer, entry, last_error=message)
        if entry.get("phase") == "term_requested":
            raise deploy.DeployError(message) from err
        if isinstance(err, deploy.DeployError):
            raise
        raise deploy.DeployError(f"legacy retirement incomplete; recovery record retained: {err}") from err
