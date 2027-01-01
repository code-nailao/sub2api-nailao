"""Conservative, durable retirement of serving processes exposed through Nginx.

This is deliberately opt-in. Deferred processes keep their listener and Docker
networks until an explicit locked finalization verifies their old ingress is
quiescent. A successful route switch is not a retirement receipt.
"""
from __future__ import annotations

import datetime as dt
import hashlib
import json
import os
from pathlib import Path
from typing import Any

import deploy


def _now() -> str:
    # These events are ordered against Docker's subsecond StartedAt, unlike
    # the human-readable deployment history timestamps.
    return dt.datetime.now(dt.timezone.utc).isoformat(timespec='microseconds')


# Run in the Nginx host's PID/network namespace. Only identities, port states
# and process start ticks leave this probe; no request data or environment.
PROBE = r'''
import functools, ipaddress, json, os, pathlib, re, subprocess, sys
P=pathlib.Path
ports=set(json.loads(sys.argv[1])); rows=[]
selfnet=os.stat('/proc/self/ns/net').st_ino
for p in P('/proc').iterdir():
 if not p.name.isdecimal():continue
 try:
  title=(p/'cmdline').read_bytes().split(b'\0',1)[0].decode(errors='replace')
  if not title.startswith(('nginx: master process','nginx: worker process')):continue
  if os.stat(p/'ns/net').st_ino!=selfnet:continue
  stat=(p/'stat').read_text().rsplit(')',1)[1].split()
  if stat[0] in ('Z','X'):continue
  rows.append({'pid':int(p.name),'parent':int(stat[1]),'start':int(stat[19]),'master':title.startswith('nginx: master process'),'exiting':'shutting down' in title})
 except FileNotFoundError:continue
masters=[r for r in rows if r['master']]
if len(masters)!=1:raise RuntimeError('cannot identify one host Nginx master')
m=masters[0]; workers=[r for r in rows if not r['master']]
if not workers or any(r['parent']!=m['pid'] for r in workers):raise RuntimeError('cannot identify host Nginx workers')

def normalize(address):
    return getattr(address, 'ipv4_mapped', None) or address

def proc_address(raw, width):
    # Linux prints native-endian 32-bit words, including all four in tcp6.
    if len(raw) != width or not re.fullmatch('[0-9A-Fa-f]+', raw):
        return None
    packed = b''.join(int(raw[i:i+8], 16).to_bytes(4, sys.byteorder) for i in range(0, width, 8))
    return normalize(ipaddress.ip_address(packed))

@functools.lru_cache(maxsize=1)
def host_addresses():
    # Include secondary addresses in this network namespace. An incomplete
    # dump must never turn an unknown peer into a confirmed off-host client.
    try:
        result = subprocess.run(['ip', '-j', 'address', 'show'], capture_output=True, check=True, timeout=2)
        if result.stderr:
            return set()
        addresses = set()
        for interface in json.loads(result.stdout):
            if not isinstance(interface['addr_info'], list):
                return set()
            for entry in interface['addr_info']:
                if not isinstance(entry['local'], str) or '%' in entry['local']:
                    return set()
                address = ipaddress.ip_address(entry['local'])
                if entry['family'] != ('inet' if address.version == 4 else 'inet6'):
                    return set()
                addresses.add(normalize(address))
        return addresses
    except (OSError, subprocess.SubprocessError, KeyError, TypeError, ValueError):
        return set()

def unrelated_inbound(local, peer, port, state, listeners, width):
    # Only discount a peer-side match on another listening endpoint. A
    # missing listener, SYN_SENT or unknown state leaves direction uncertain.
    if not port or state not in ('01', '03', '04', '05', '08', '09', '0B', '0C'):
        return False
    if (local, port) not in listeners and ('0' * width, port) not in listeners:
        return False
    server, client = proc_address(local, width), proc_address(peer, width)
    if not server or not client or server.version != client.version:
        return False
    if any(a.is_loopback or a.is_unspecified or a.is_link_local or a.is_multicast or a.is_reserved
           or (a.version == 4 and a.packed[0] == 0) for a in (server, client)):
        return False
    addresses = host_addresses()
    return server in addresses and client not in addresses

tcp = []
for table, width in (('tcp', 8), ('tcp6', 32)):
    listeners, candidates = set(), []
    for line in (P('/proc/net') / table).read_text().splitlines()[1:]:
        local, peer, state = line.split(None, 4)[1:4]
        local, port = local.rsplit(':', 1)
        peer, remote = peer.rsplit(':', 1)
        port, remote = int(port, 16), int(remote, 16)
        # LISTEN establishes direction only. TIME_WAIT has no in-flight work.
        if state == '0A':
            listeners.add((local, port))
        elif state != '06' and (port in ports or remote in ports):
            candidates.append((local, port, peer, remote, state))
    for local, port, peer, remote, state in candidates:
        if port in ports:
            tcp.append({'port': port, 'state': state})
        if remote in ports and remote != port:
            if not unrelated_inbound(local, peer, port, state, listeners, width):
                tcp.append({'port': remote, 'state': state})
print(json.dumps({'verified':True,'boot_id':P('/proc/sys/kernel/random/boot_id').read_text().strip(),'master':{'pid':m['pid'],'start':m['start']},'workers':[{'pid':r['pid'],'start':r['start'],'exiting':r['exiting']}for r in workers],'tcp':tcp}))
'''


def observe(cfg: Any, ops: Any, ports: list[int]) -> dict[str, Any]:
    result = ops.run(['python3', '-c', PROBE, json.dumps(ports)], mutate=False, timeout=10)
    try:
        value = json.loads(result.stdout)
        validate_observation(value)
    except (ValueError, TypeError, KeyError) as err:
        raise deploy.DeployError('cannot verify Nginx generation and TCP references; instances retained') from err
    return value


def identity(value: dict[str, Any]) -> tuple[int, int]:
    if (not isinstance(value, dict) or type(value.get('pid')) is not int or value['pid'] <= 0
            or type(value.get('start')) is not int or value['start'] <= 0):
        raise ValueError('invalid process identity')
    return value['pid'], value['start']


def validate_observation(value: dict[str, Any]) -> None:
    if value.get('verified') is not True or not isinstance(value.get('boot_id'), str) or not value['boot_id']:
        raise ValueError('unverified host observation')
    identity(value['master'])
    workers = value['workers']
    if not isinstance(workers, list) or not workers or len({identity(w) for w in workers}) != len(workers):
        raise ValueError('invalid worker identities')
    if any(type(w.get('exiting')) is not bool for w in workers) or not isinstance(value['tcp'], list):
        raise ValueError('invalid worker or TCP observation')
    for row in value['tcp']:
        if type(row.get('port')) is not int or not isinstance(row.get('state'), str):
            raise ValueError('invalid TCP reference')


def enabled(runner: Any) -> bool:
    return bool(getattr(runner.cfg, 'defer_serving_retirement', False) or any(
        e.get('phase') in ('pending', 'stopping')
        for e in deploy.load_state(runner.cfg).get('serving_retirements', [])))


def _read(runner: Any) -> dict[str, Any]:
    return deploy.load_state(runner.cfg)


def _save(runner: Any, state: dict[str, Any]) -> None:
    if not runner.ops.dry_run:
        deploy.save_state(runner.cfg, state)
        # Exposure/TERM intent must survive a lost command reply and a crash.
        path = Path(runner.cfg.state_file)
        with path.open('rb') as stream:
            os.fsync(stream.fileno())
        fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)


def _probe(runner: Any, ports: list[int]) -> dict[str, Any]:
    value = observe(runner.cfg, runner.ops, ports)
    try:
        validate_observation(value)
    except (ValueError, TypeError, KeyError) as err:
        raise deploy.DeployError('invalid retirement observation; instances retained') from err
    return value


def record_alias_start(runner: Any, view: dict[str, Any]) -> None:
    """Persist possible internal ingress before starting a shared-alias owner.

    StartedAt is not known until Docker starts the process. The intent pins the
    container first so a lost start reply cannot lead to force-removal; defer()
    binds the eventual process generation before explicit retirement.
    """
    if not runner.cfg.serving_alias or not enabled(runner) or runner.ops.dry_run:
        return
    name, port = view['containers']['serving'], view['ports']['serving']
    info = runner.ops.inspect(name) or {}
    if not info.get('Id'):
        raise deploy.DeployError('cannot pin shared-alias serving before start')
    if (info.get('State') or {}).get('Running'):
        return  # Reactivating the same retained process creates no new generation.
    text = runner.current_upstreams()
    serving, admin = deploy.loaded_upstream_ports(text or '')
    if text is None or port in serving or port == admin:
        raise deploy.DeployError('shared-alias candidate is already referenced by the managed route')
    sample = _probe(runner, [port])
    if any(w['exiting'] for w in sample['workers']) or sample['tcp']:
        raise deploy.DeployError('old workers or connections remain before shared-alias start')
    state = _read(runner)
    entries = state.setdefault('serving_alias_exposures', [])
    prior = next((entry for entry in entries if entry.get('container_id') == info['Id']), None)
    if prior:
        state.setdefault('serving_alias_exposure_history', []).append(prior)
        entries.remove(prior)
    entries.append({'container_id': info['Id'], 'name': name, 'image_id': info.get('Image'),
                    'port': port, 'recorded_at': _now(), 'observation': sample,
                    'previous_started_at': (info.get('State') or {}).get('StartedAt'), 'started_at': None,
                    'upstream_sha256': hashlib.sha256(text.encode()).hexdigest()})
    _save(runner, state)


def _bind_alias_process(state: dict[str, Any], info: dict[str, Any]) -> None:
    for entry in state.get('serving_alias_exposures', []):
        if entry.get('container_id') == info.get('Id') and entry.get('started_at') is None:
            entry['started_at'] = (info.get('State') or {}).get('StartedAt')


def confirm_alias_start(runner: Any, view: dict[str, Any]) -> None:
    """Bind a successful start before any later Nginx exposure is possible."""
    if runner.ops.dry_run or not runner.cfg.serving_alias or not enabled(runner):
        return
    state = _read(runner)
    info = runner.ops.inspect(view['containers']['serving']) or {}
    if not info.get('Id') or not (info.get('State') or {}).get('StartedAt'):
        raise deploy.DeployError('cannot confirm shared-alias serving process after start')
    _bind_alias_process(state, info)
    _save(runner, state)


def record_route_change(runner: Any, old: str | None, new: str) -> dict[str, Any] | None:
    """Journal exposure BEFORE reload can be delivered, even if its reply is lost."""
    if not enabled(runner) or runner.ops.dry_run:
        return None
    before_ports = deploy.loaded_upstream_ports(old or '')[0]
    after_ports = deploy.loaded_upstream_ports(new)[0]
    sample = _probe(runner, sorted(set(before_ports + after_ports)))
    state = _read(runner)
    entries = state.setdefault('serving_route_exposures', [])
    views = list(runner.known_views(())) + [v for v in (state.get('current'), state.get('previous'),
             (state.get('in_progress') or {}).get('target')) if v]
    for port in after_ports:
        view = next((v for v in views if (v.get('ports') or {}).get('serving') == port), None)
        if view is None:
            raise deploy.DeployError('cannot bind serving exposure to a recorded slot')
        info = runner.ops.inspect(view['containers']['serving']) or {}
        started = (info.get('State') or {}).get('StartedAt')
        if not info.get('Id') or not started:
            raise deploy.DeployError('cannot bind serving exposure to a process identity')
        exposure = {'port': port, 'container_id': info['Id'], 'started_at': started}
        if exposure not in entries:
            entries.append(exposure)
    fence = {'at': _now(), 'before_ports': before_ports, 'after_ports': after_ports,
             'before_sha256': hashlib.sha256((old or '').encode()).hexdigest(),
             'after_sha256': hashlib.sha256(new.encode()).hexdigest(), 'observation': sample,
             'reload_confirmed': False}
    # A separate record is kept for every removal: a serving/admin second
    # reload must not replace the fence that actually removed this serving.
    fences = state.setdefault('serving_retirement_fences', {})
    for port in set(before_ports) - set(after_ports):
        fences[str(port)] = fence
    state['serving_last_reload'] = fence
    _save(runner, state)
    return fence


def confirm_route_change(runner: Any, fence: dict[str, Any] | None) -> None:
    """Prove a new generation exists; do not mistake signal acceptance for load."""
    if fence is None:
        return
    initial = fence['observation']
    before = {identity(w) for w in initial['workers']}
    deadline = runner.ops.monotonic() + 10
    while True:
        sample = _probe(runner, sorted(set(fence['before_ports'] + fence['after_ports'])))
        if (sample['boot_id'] != initial['boot_id'] or sample['master'] != initial['master']):
            raise deploy.DeployError('Nginx master changed during reload; exposure remains unconfirmed')
        active = {identity(w) for w in sample['workers'] if not w['exiting']}
        if active and not (active & before):
            state = _read(runner)
            confirmed = {**fence, 'reload_confirmed': True, 'after_observation': sample}
            if state.get('serving_last_reload') != fence:
                raise deploy.DeployError('Nginx route journal changed during reload')
            state['serving_last_reload'] = confirmed
            for port, prior in state.get('serving_retirement_fences', {}).items():
                if prior == fence:
                    state['serving_retirement_fences'][port] = confirmed
            _save(runner, state)
            return
        if runner.ops.monotonic() >= deadline:
            raise deploy.DeployError('Nginx new worker generation unconfirmed; serving instances retained')
        runner.ops.sleep(min(0.2, deadline - runner.ops.monotonic()))


def exposed(runner: Any, view: dict[str, Any]) -> bool:
    state = _read(runner)
    name, port = view['containers']['serving'], view['ports']['serving']
    records = [entry for entry in state.get('serving_route_exposures', []) if entry.get('port') == port]
    aliases = [entry for entry in state.get('serving_alias_exposures', [])
               if entry.get('name') == name and entry.get('port') == port]
    if not records and not aliases:
        return False
    info, missing = runner.inspect_or_missing(name)
    if missing:
        return False
    # An inspection failure cannot rule out a match with exposure records.
    if not info or not info.get('Id') or not (info.get('State') or {}).get('StartedAt'):
        return True
    # Workers can still target the same port after this container restarts.
    return any(entry.get('container_id') == info['Id'] for entry in records + aliases)


def _confirmed_route_excludes(runner: Any, state: dict[str, Any], entry: dict[str, Any]) -> bool:
    text = runner.current_upstreams()
    if not text:
        return False
    serving, admin = deploy.loaded_upstream_ports(text)
    if not serving or admin is None or entry['port'] in serving or entry['port'] == admin:
        return False
    route_sha = hashlib.sha256(text.encode()).hexdigest()
    last_reload = state.get('serving_last_reload')
    if last_reload is not None:
        return last_reload.get('reload_confirmed') is True and last_reload.get('after_sha256') == route_sha
    # Alias-only retirement can be verified without a managed route reload.
    return (entry.get('verification') or {}).get('upstream_sha256') == route_sha


def defer(runner: Any, view: dict[str, Any], reason: str = 'route switched') -> None:
    """Keep the listener and network intact; record precise process identity."""
    if runner.ops.dry_run:
        runner.log('DRY-RUN would retain serving and record pending retirement')
        return
    name = view['containers']['serving']
    info, missing = runner.inspect_or_missing(name)
    if missing:
        raise deploy.DeployError('exposed serving disappeared before its retirement could be recorded')
    process = (info or {}).get('State') or {}
    if not info or not info.get('Id') or not process.get('StartedAt'):
        raise deploy.DeployError('cannot pin deferred serving process identity')
    state = _read(runner)
    entries = state.setdefault('serving_retirements', [])
    entry = {'container_id': info['Id'], 'name': name, 'image_id': info.get('Image'),
             'started_at': process['StartedAt'], 'view': view, 'port': view['ports']['serving'],
             'phase': 'pending', 'recorded_at': _now(), 'reason': reason,
             'alias_retained': bool(runner.cfg.serving_alias)}
    prior = next((x for x in entries if x['container_id'] == entry['container_id']), None)
    if prior:
        same_generation = all(prior.get(k) == entry[k] for k in ('name', 'started_at', 'image_id', 'port'))
        if prior.get('phase') == 'retired':
            if (same_generation and entry['image_id'] and prior.get('retired_at')
                    and process.get('Running') is False and not process.get('Restarting')
                    and _confirmed_route_excludes(runner, state, prior)):
                # A failed attempt before start can still see historical exposure.
                # Keep the exit receipt and leave any new start intent unbound.
                runner.log('serving retirement already confirmed; no changes')
                return
            # A restart or uncertain route requires fresh retirement evidence.
            state.setdefault('serving_retirement_history', []).append(dict(prior))
            entries[entries.index(prior)] = entry
        else:
            if not same_generation:
                raise deploy.DeployError('deferred container restarted or changed identity; retain for review')
            if prior.get('phase') == 'active':
                prior.update(entry)
    else:
        entries.append(entry)
    _bind_alias_process(state, info)
    _save(runner, state)
    runner.log('serving retained with listener and aliases; retirement pending explicit verification')


def preflight(runner: Any, target: Any) -> None:
    state = _read(runner)
    ports = list(target.ports.values())
    if any(e.get('phase') in ('pending', 'stopping') and e.get('port') in ports
           for e in state.get('serving_retirements', [])):
        raise deploy.DeployError('target slot has pending serving retirement; cannot reuse')
    if not enabled(runner):
        return
    sample = _probe(runner, ports)
    if any(w['exiting'] for w in sample['workers']) or sample['tcp']:
        raise deploy.DeployError('old Nginx workers or target-slot TCP references remain; cannot reuse')


def _update(runner: Any, cid: str, **fields: Any) -> dict[str, Any]:
    state = _read(runner)
    for item in state.get('serving_retirements', []):
        if item.get('container_id') == cid:
            item.update(fields)
            _save(runner, state)
            return item
    raise deploy.DeployError('pending retirement record disappeared')


def _inactive_state(runner: Any, entry: dict[str, Any]) -> dict[str, Any]:
    state = _read(runner)
    if state.get('in_progress'):
        raise deploy.DeployError('finish or recover the active release before retirement')
    current = state.get('current') or {}
    if (current.get('containers') or {}).get('serving') == entry['name']:
        raise deploy.DeployError('current serving cannot be retired')
    return state


def _verify_route(runner: Any, state: dict[str, Any], entry: dict[str, Any], info: dict[str, Any],
                  *, allow_draining_tcp: bool = False) -> dict[str, Any]:
    text = runner.current_upstreams()
    if text is None:
        raise deploy.DeployError('cannot read the managed route for serving retirement')
    serving_ports, admin_port = deploy.loaded_upstream_ports(text)
    if not serving_ports or admin_port is None:
        raise deploy.DeployError('cannot verify the managed route for serving retirement')
    if entry['port'] in serving_ports or entry['port'] == admin_port:
        raise deploy.DeployError('pending serving is still referenced by the managed route')
    alias = next((item for item in state.get('serving_alias_exposures', [])
                  if all(item.get(k) == entry.get(k)
                         for k in ('container_id', 'name', 'image_id', 'port', 'started_at'))), None)
    routed = any(item.get('container_id') == entry['container_id'] and item.get('port') == entry['port']
                 and item.get('started_at') == entry['started_at']
                 for item in state.get('serving_route_exposures', []))
    # Only an explicitly journaled alias-only candidate can omit a removal
    # fence. Adopted or Nginx-exposed processes must retain the strict fence.
    fence = state.get('serving_retirement_fences', {}).get(str(entry['port']))
    if routed or alias is None:
        if not fence or fence.get('reload_confirmed') is not True:
            raise deploy.DeployError('no confirmed route-removal generation for this serving')
        try:
            if dt.datetime.fromisoformat(fence['at']) < dt.datetime.fromisoformat(entry['started_at']):
                raise ValueError('removal predates serving')
        except (TypeError, ValueError, KeyError) as err:
            raise deploy.DeployError('route-removal evidence predates the serving process') from err
        old, route_sha = fence['observation'], fence['after_sha256']
        old_workers = {identity(w) for w in old['workers']}
    else:
        old, route_sha = alias['observation'], alias['upstream_sha256']
        old_workers = set()
    digest = hashlib.sha256(text.encode()).hexdigest()
    last = state.get('serving_last_reload') or {}
    # Admin-only reloads can change the digest after serving removal.
    if ((last and last.get('reload_confirmed') is not True)
            or (route_sha != digest and last.get('after_sha256') != digest)):
        raise deploy.DeployError('current route has no confirmed reload receipt')
    sample = _probe(runner, [entry['port']])
    if sample['boot_id'] != old['boot_id'] or sample['master'] != old['master']:
        raise deploy.DeployError('Nginx master generation changed; retirement requires review')
    if (old_workers & {identity(w) for w in sample['workers']}
            or any(w['exiting'] for w in sample['workers'])
            or (sample['tcp'] and not allow_draining_tcp)):
        raise deploy.DeployError('old Nginx generation or TCP references remain; serving retained')
    dump = runner.ops.run([runner.cfg.nginx_bin, '-T'], mutate=False, timeout=10).stdout
    # A literal Nginx endpoint is checked separately from the private
    # evidence about external routes and callers using the shared alias.
    if deploy.legacy_module()._references_legacy_endpoint(text + '\n' + dump, entry['port'], info):
        raise deploy.DeployError('Nginx still references the old endpoint or alias')
    return {'checked_at': _now(), 'observation': sample, 'upstream_sha256': digest}


def _observe_generation(runner: Any, entry: dict[str, Any]) -> dict[str, Any]:
    info, missing = runner.inspect_or_missing(entry['name'])
    if missing:
        raise deploy.DeployError('serving container is missing; its exit cannot be confirmed')
    process = (info or {}).get('State') or {}
    if not info or not info.get('Id') or not process.get('StartedAt') or type(process.get('Running')) is not bool:
        raise deploy.DeployError('cannot observe serving process identity or running state')
    if (info['Id'] != entry['container_id'] or info.get('Image') != entry.get('image_id')
            or process['StartedAt'] != entry['started_at'] or process.get('Restarting')):
        raise deploy.DeployError('serving identity changed or is restarting; its exit cannot be confirmed')
    return info


def _verify(runner: Any, entry: dict[str, Any], evidence: dict[str, Any]) -> dict[str, Any]:
    state = _inactive_state(runner, entry)
    current = state.get('current') or {}
    if entry['container_id'] == (runner.ops.inspect((current.get('containers') or {}).get('serving', '')) or {}).get('Id'):
        raise deploy.DeployError('current serving cannot be retired')
    info = _observe_generation(runner, entry)
    process = info['State']
    proof = _verify_route(runner, state, entry, info)
    try:
        checked = dt.datetime.fromisoformat(evidence['checked_at'])
        age = (dt.datetime.now(dt.timezone.utc) - checked).total_seconds()
    except (KeyError, ValueError, TypeError) as err:
        raise deploy.DeployError('timestamped private retirement evidence is required') from err
    if not 0 <= age <= 300:
        raise deploy.DeployError('retirement evidence is stale or future dated')
    required = {'container_id': entry['container_id'], 'started_at': entry['started_at'],
                'upstream_sha256': proof['upstream_sha256'],
                'external_routes_verified': True, 'internal_clients_verified': True}
    if any(evidence.get(k) != v for k, v in required.items()) or any(
            not isinstance(evidence.get(k), str) or not evidence[k].strip()
            for k in ('external_routes_note', 'internal_clients_note')):
        raise deploy.DeployError('private evidence must verify external routes and internal clients no longer target this process')
    if process.get('Running'):
        runtime = runner.runtime(entry['port'], runner.token_for(entry['view'], 'serving')) or {}
        if (runtime.get('role') != 'serving' or not runtime.get('instance_id')
                or any(runtime.get(k) != 0 for k in ('active_http', 'active_images', 'unresolved_images', 'hijacked'))):
            raise deploy.DeployError('old serving still has active or unverified work; retained')
    return proof


def finalize(runner: Any, container_id: str, *, evidence_file: str | None = None, timeout: int = 300) -> None:
    if type(timeout) is not int or not 1 <= timeout <= 3600:
        raise deploy.DeployError('retirement timeout must be between 1 and 3600 seconds')
    entries = _read(runner).get('serving_retirements', [])
    entry = next((e for e in entries if e.get('container_id') == container_id), None)
    if entry is None:
        raise deploy.DeployError('unknown pending serving container ID')
    if entry.get('phase') == 'retired':
        runner.log('serving retirement already confirmed; no changes')
        return
    if entry.get('phase') not in ('pending', 'stopping'):
        raise deploy.DeployError('serving is not pending retirement')
    if entry.get('term_attempted_at'):
        # TERM delivery could be unknown. The original verification is on
        # disk, and no second signal or HTTP listener is required to check exit.
        _inactive_state(runner, entry)
        verification = entry.get('verification')
        if not isinstance(verification, dict) or not verification.get('upstream_sha256'):
            raise deploy.DeployError('recorded retirement verification is missing; serving retained')
        _wait_exit(runner, entry, timeout, check_route_now=True)
        return
    if not evidence_file:
        raise deploy.DeployError('--evidence-file is required before the first stop attempt')
    try:
        evidence = json.loads(Path(evidence_file).read_text())
        if not isinstance(evidence, dict):
            raise ValueError('object required')
    except (OSError, ValueError) as err:
        raise deploy.DeployError('readable private JSON evidence is required') from err
    proof = _verify(runner, entry, evidence)
    if runner.ops.dry_run:
        runner.log('DRY-RUN verified retirement; would send TERM and confirm exit')
        return
    _update(runner, container_id, phase='stopping', verification=proof)
    info = runner.ops.inspect(entry['name']) or {}
    if info.get('Id') != container_id or (info.get('State') or {}).get('StartedAt') != entry['started_at']:
        raise deploy.DeployError('serving identity changed at the stop boundary')
    if (info.get('State') or {}).get('Running'):
        runner.ops.run(['docker', 'update', '--restart=no', container_id], mutate=True, timeout=10)
        # Docker may restart the process between the first inspect and the
        # update. Once restart is disabled, recheck the generation before TERM.
        info = runner.ops.inspect(entry['name']) or {}
        process = info.get('State') or {}
        if (info.get('Id') != container_id or process.get('StartedAt') != entry['started_at']
                or process.get('Restarting') or process.get('Running') is not True
                or ((info.get('HostConfig') or {}).get('RestartPolicy') or {}).get('Name') != 'no'):
            raise deploy.DeployError('serving identity or restart policy changed before TERM; retained')
        _update(runner, container_id, term_attempted_at=_now())
        runner.ops.run(['docker', 'kill', '--signal=TERM', container_id], mutate=True, timeout=10)
    _wait_exit(runner, entry, timeout)


def _wait_exit(runner: Any, entry: dict[str, Any], timeout: int, *, check_route_now: bool = False) -> None:
    deadline = runner.ops.monotonic() + timeout
    while True:
        info = _observe_generation(runner, entry)
        running = info['State']['Running']
        if check_route_now or runner.ops.dry_run or not running:
            state = _inactive_state(runner, entry)
            _verify_route(runner, state, entry, info, allow_draining_tcp=running)
            check_route_now = False
        if runner.ops.dry_run:
            if running:
                runner.log('DRY-RUN recorded serving generation is still running. Retirement remains unconfirmed.')
            else:
                runner.log('DRY-RUN recorded serving generation has exited. State unchanged.')
            return
        if not running:
            # The route checks can take time. Pin the generation again before
            # writing an exit receipt, even after a successful dry run.
            process = _observe_generation(runner, entry)['State']
            if process['Running']:
                raise deploy.DeployError('serving is running again; its exit cannot be confirmed')
            _update(runner, entry['container_id'], phase='retired', retired_at=_now(), exit_code=process.get('ExitCode'))
            runner.log('serving exit confirmed; container retained')
            return
        if runner.ops.monotonic() >= deadline:
            raise deploy.DeployError('serving still draining; no force-stop, pending retirement retained')
        runner.ops.sleep(min(1, deadline - runner.ops.monotonic()))


def activated(runner: Any, view: dict[str, Any]) -> None:
    """A rollback may promote the retained process without restarting it."""
    if runner.ops.dry_run:
        return
    state = _read(runner)
    if not state.get('serving_retirements'):
        return
    info = runner.ops.inspect(view['containers']['serving']) or {}
    for entry in state.get('serving_retirements', []):
        if entry.get('container_id') == info.get('Id') and entry.get('phase') != 'retired':
            if entry.get('term_attempted_at'):
                raise deploy.DeployError('a serving already sent TERM cannot be promoted as retained')
            if entry.get('started_at') != (info.get('State') or {}).get('StartedAt'):
                raise deploy.DeployError('retained serving process restarted before activation')
            entry.update(phase='active', activated_at=_now())
    _save(runner, state)


def check_reactivation(runner: Any, view: dict[str, Any], info: dict[str, Any]) -> None:
    """Do not restart a process with an unresolved graceful-stop attempt."""
    for entry in _read(runner).get('serving_retirements', []):
        if entry.get('container_id') != info.get('Id') or entry.get('phase') == 'retired':
            continue
        process = info.get('State') or {}
        if (entry.get('term_attempted_at') or process.get('Running') is not True
                or process.get('StartedAt') != entry.get('started_at')):
            raise deploy.DeployError('previous serving retirement is unresolved; finalize it before rollback')
