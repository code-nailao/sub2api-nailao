"""Deferred retirement preserves endpoints still reachable by earlier workers."""
import copy
import datetime as dt
import hashlib
import io
import ipaddress
import json
import struct
import subprocess
import unittest
from pathlib import Path, PurePosixPath
from types import SimpleNamespace
from unittest import mock

import deploy
import serving_retirement
import test_deploy


# Synthetic /proc rows use native-endian 32-bit words, including in tcp6.
def socket_row(local, port, peer, remote, state="01"):
    def endpoint(address, number):
        words = struct.iter_unpack("=I", ipaddress.ip_address(address).packed)
        return "".join(f"{word:08X}" for word, in words) + f":{number:04X}"

    return f"  0: {endpoint(local, port)} {endpoint(peer, remote)} {state} 00000000:00000000"


HOST_ADDRESSES = [
    {"addr_info": [{"family": "inet", "local": "127.0.0.1"}, {"family": "inet6", "local": "::1"}]},
    {"addr_info": [{"family": "inet", "local": "192.0.2.1"}, {"family": "inet6", "local": "2001:db8::1"}]},
    {"addr_info": [{"family": "inet", "local": "192.0.2.2"}, {"family": "inet6", "local": "2001:db8::2"}]},
]


def probe_tcp(ports, *, tcp=(), tcp6=(), addresses=HOST_ADDRESSES):
    """Exercise the actual embedded probe without host files, commands or sockets."""
    class Proc(PurePosixPath):
        def iterdir(self):
            return iter([self / "100", self / "101"])

        def read_bytes(self):
            role = "master" if self.parent.name == "100" else "worker"
            return f"nginx: {role} process".encode()

        def read_text(self):
            if self.name == "stat":
                return f"{self.parent.name} (nginx) S 100 " + "0 " * 17 + "1000"
            if self.name == "boot_id":
                return "fixture-boot"
            lines = {"tcp": tcp, "tcp6": tcp6}[self.name]
            return "sl local_address rem_address st\n" + "\n".join(lines)

    ip = mock.Mock()
    if isinstance(addresses, Exception):
        ip.side_effect = addresses
    elif isinstance(addresses, subprocess.CompletedProcess):
        ip.return_value = addresses
    else:
        ip.return_value = subprocess.CompletedProcess([], 0, json.dumps(addresses), "")
    output = mock.Mock()
    with (mock.patch("pathlib.Path", Proc), mock.patch("os.stat", return_value=SimpleNamespace(st_ino=42)),
          mock.patch("sys.argv", ["-c", json.dumps(ports)]), mock.patch("subprocess.run", ip)):
        exec(serving_retirement.PROBE, {"print": output})
    if ip.called:
        ip.assert_called_once_with(["ip", "-j", "address", "show"], capture_output=True, check=True, timeout=2)
    value = json.loads(output.call_args.args[0])
    serving_retirement.validate_observation(value)
    return value["tcp"]


class RetirementTCPTest(unittest.TestCase):
    target = 54321
    ingress = 443
    reference = [{"port": target, "state": "01"}]

    def test_only_remote_port_on_unrelated_inbound_connections_is_ignored(self):
        for table, local, peer, bind, any_ip in (
            ("tcp", "192.0.2.1", "198.51.100.7", "0.0.0.0", "0.0.0.0"),
            ("tcp6", "2001:db8::1", "2001:db8:1::7", "2001:db8::1", "::"),
            ("tcp6", "::ffff:192.0.2.1", "::ffff:198.51.100.7", "::", "::"),
        ):
            with self.subTest(table=table, local=local):
                connection = socket_row(local, self.ingress, peer, self.target)
                listener = socket_row(bind, self.ingress, any_ip, 0, "0A")
                self.assertEqual([], probe_tcp([self.target], **{table: [connection, listener]}))

    def test_loopback_and_host_aliases_are_still_references_even_with_an_ingress_listener(self):
        for table, local, any_ip, peers in (
            ("tcp", "192.0.2.1", "0.0.0.0", ("127.0.0.1", "127.0.0.9", "192.0.2.1", "192.0.2.2")),
            ("tcp6", "2001:db8::1", "::", ("::1", "2001:db8::2")),
            ("tcp6", "::ffff:192.0.2.1", "::", ("::ffff:127.0.0.1", "::ffff:192.0.2.2")),
        ):
            listener = socket_row(any_ip, self.ingress, any_ip, 0, "0A")
            for peer in peers:
                with self.subTest(peer=peer):
                    row = socket_row(local, self.ingress, peer, self.target)
                    self.assertEqual(self.reference, probe_tcp([self.target], **{table: [listener, row]}))

    def test_target_local_port_and_outbound_connections_are_preserved(self):
        for table, local, peer in (("tcp", "127.0.0.1", "127.0.0.1"), ("tcp6", "::1", "::1")):
            for source, dest in ((self.target, 60000), (60000, self.target), (self.target, self.target)):
                with self.subTest(table=table, source=source, dest=dest):
                    row = socket_row(local, source, peer, dest)
                    self.assertEqual(self.reference, probe_tcp([self.target], **{table: [row]}))
        row = socket_row("192.0.2.1", self.target, "198.51.100.7", self.ingress)
        self.assertEqual(self.reference, probe_tcp([self.target], tcp=[row]))

    def test_listener_must_match_the_local_address_port_and_family(self):
        row = socket_row("192.0.2.1", self.ingress, "198.51.100.7", self.target)
        other_address = socket_row("192.0.2.2", self.ingress, "0.0.0.0", 0, "0A")
        other_port = socket_row("0.0.0.0", 8443, "0.0.0.0", 0, "0A")
        other_family = socket_row("::", self.ingress, "::", 0, "0A")
        self.assertEqual(self.reference, probe_tcp([self.target], tcp=[row, other_address, other_port],
                                                   tcp6=[other_family]))

    def test_unknown_direction_or_address_keeps_the_reference(self):
        listener = socket_row("0.0.0.0", self.ingress, "0.0.0.0", 0, "0A")
        row = socket_row("192.0.2.1", self.ingress, "198.51.100.7", self.target)
        self.assertEqual(self.reference, probe_tcp([self.target], tcp=[row]))
        for addresses in ([], HOST_ADDRESSES[:1], HOST_ADDRESSES + [{}], HOST_ADDRESSES + [{"addr_info": {}}],
                          HOST_ADDRESSES + [{"addr_info": [{"family": "inet6", "local": "192.0.2.2"}]}],
                          FileNotFoundError(), subprocess.TimeoutExpired("ip", 1), subprocess.CalledProcessError(1, "ip"),
                          subprocess.CompletedProcess([], 0, "invalid", ""),
                          subprocess.CompletedProcess([], 0, json.dumps(HOST_ADDRESSES), "incomplete dump")):
            with self.subTest(addresses=addresses):
                self.assertEqual(self.reference, probe_tcp([self.target], tcp=[listener, row], addresses=addresses))
        for local, peer in (("0.0.0.0", "198.51.100.7"), ("192.0.2.1", "0.0.0.0"),
                            ("192.0.2.1", "169.254.1.1"), ("192.0.2.9", "198.51.100.7")):
            with self.subTest(local=local, peer=peer):
                row = socket_row(local, self.ingress, peer, self.target)
                self.assertEqual(self.reference, probe_tcp([self.target], tcp=[listener, row]))

    def test_invalid_or_ambiguous_peer_and_outbound_state_are_never_discounted(self):
        listener = socket_row("::", self.ingress, "::", 0, "0A")
        row = socket_row("2001:db8::1", self.ingress, "2001:db8:1::7", self.target)
        peer = row.split()[2].split(":")[0]
        for raw in ("F" * 8, "Z" * 32, "0" * 32):
            with self.subTest(raw=raw):
                self.assertEqual(self.reference, probe_tcp([self.target], tcp6=[listener, row.replace(peer, raw)]))
        for address in ("fe80::7", "ff02::1", "::ffff:198.51.100.7"):
            connection = socket_row("2001:db8::1", self.ingress, address, self.target)
            self.assertEqual(self.reference, probe_tcp([self.target], tcp6=[listener, connection]))
        for state in ("02", "FF"):
            connection = socket_row("2001:db8::1", self.ingress, "2001:db8:1::7", self.target, state)
            self.assertEqual([{"port": self.target, "state": state}],
                             probe_tcp([self.target], tcp6=[listener, connection]))

    def test_local_match_survives_peer_collision_and_host_snapshot_is_shared(self):
        tcp = [socket_row("0.0.0.0", self.ingress, "0.0.0.0", 0, "0A"),
               socket_row("192.0.2.1", self.ingress, "198.51.100.7", self.target)]
        tcp6 = [socket_row("::", self.ingress, "::", 0, "0A"),
                socket_row("2001:db8::1", self.ingress, "2001:db8:1::7", self.target)]
        self.assertEqual([{"port": self.ingress, "state": "01"}] * 2,
                         probe_tcp([self.target, self.ingress], tcp=tcp, tcp6=tcp6))

    def test_terminal_states_do_not_hide_live_references_on_other_ports_or_families(self):
        tcp = [socket_row("0.0.0.0", self.target, "0.0.0.0", 0, "0A"),
               socket_row("127.0.0.1", self.target, "127.0.0.1", 60000, "06"),
               socket_row("0.0.0.0", self.ingress, "0.0.0.0", 0, "0A"),
               socket_row("192.0.2.1", self.ingress, "198.51.100.7", self.target)]
        tcp6 = [socket_row("::1", 60000, "::1", 54322, "02"), socket_row("::1", self.target, "::1", 60001, "08")]
        self.assertEqual([{"port": 54322, "state": "02"}, {"port": self.target, "state": "08"}],
                         probe_tcp([self.target, 54322], tcp=tcp, tcp6=tcp6))


class DeferredServingRetirementTest(unittest.TestCase):
    def setUp(self):
        fixture = test_deploy.DeployTest()
        fixture.setUp()
        self.addCleanup(fixture.tearDown)
        self.cfg, self.ops, self.tmp = fixture.cfg, fixture.ops, fixture.tmp
        self.state, self.history = fixture.state, fixture.history
        self.cfg.defer_serving_retirement = True
        self.started = "2020-01-01T00:00:00+00:00"
        for value in self.ops.containers.values():
            value["State"]["StartedAt"] = self.started
            value["Image"] = "sha256:old-fixture"
            for endpoint in value["NetworkSettings"]["Networks"].values():
                endpoint["Aliases"] = []
        self.module = serving_retirement
        self.master = {"pid": 100, "start": 1000}
        self.workers = [{"pid": 101, "start": 1001, "exiting": False}]
        self.tcp = []
        self.observations = []
        self.http_calls = []
        self.reload_count = 0
        self.reload_failure = None
        self.run_original = self.ops.run
        self.addCleanup(mock.patch.stopall)
        mock.patch.object(self.module, "observe", side_effect=self.observe).start()
        mock.patch.object(self.ops, "run", side_effect=self.run_command).start()
        original_http = self.ops.http_json

        def http(url, **kwargs):
            self.http_calls.append((url, kwargs))
            status, value = original_http(url, **kwargs)
            if isinstance(value, dict) and value.get("role") == "serving":
                value = {"active_images": 0, "unresolved_images": 0, "hijacked": 0, **value}
            return status, value

        mock.patch.object(self.ops, "http_json", side_effect=http).start()

    def observe(self, cfg, ops, ports):
        sample = {"verified": True, "boot_id": "fixture-boot", "master": copy.deepcopy(self.master),
                  "workers": copy.deepcopy(self.workers),
                  "tcp": [copy.deepcopy(item) for item in self.tcp if item["port"] in ports]}
        self.observations.append((list(ports), sample))
        return sample

    def run_command(self, args, **kwargs):
        # The real Docker CLI accepts both names and IDs. The shared fixture
        # historically keyed mutation commands by name only.
        normalized = list(args)
        if args[:2] in (["docker", "kill"], ["docker", "update"], ["docker", "start"]):
            name = next((name for name, value in self.ops.containers.items()
                         if value["Id"] == args[-1]), None)
            if name:
                normalized[-1] = name
        was_running = None
        if normalized[:2] == ["docker", "start"]:
            info = self.ops.containers.get(normalized[-1])
            if info and info["State"]["Running"]:
                was_running = info["State"]["StartedAt"]
        result = self.run_original(normalized, **kwargs)
        if normalized[:2] == ["docker", "create"] and "--name" in normalized:
            name = normalized[normalized.index("--name") + 1]
            info = self.ops.containers[name]
            info["Image"] = "sha256:" + hashlib.sha256(info["Config"]["Image"].encode()).hexdigest()
            aliases = [normalized[i + 1] for i, value in enumerate(normalized[:-1])
                       if value == "--network-alias"]
            for endpoint in self.ops.containers[name]["NetworkSettings"]["Networks"].values():
                endpoint["Aliases"] = list(aliases)
        if normalized[:2] == ["docker", "start"] and "--attach" not in normalized:
            started = was_running or (dt.datetime.fromisoformat(self.started) +
                                      dt.timedelta(seconds=self.ops.clock + 1)).isoformat()
            self.ops.containers[normalized[-1]]["State"]["StartedAt"] = started
        if args == [self.cfg.nginx_bin, "-s", "reload"]:
            self.reload_count += 1
            for worker in self.workers:
                worker["exiting"] = True
            self.workers.append({"pid": 101 + self.reload_count,
                                 "start": 1001 + self.reload_count,
                                 "exiting": False})
            if self.reload_failure == self.reload_count:
                raise subprocess.TimeoutExpired(args, kwargs.get("timeout", 1))
        return result

    def runner(self):
        return deploy.Deployer(self.cfg, self.ops)

    def pending(self):
        return self.state().get("serving_retirements", [])

    def pending_for(self, name):
        entries = [entry for entry in self.pending() if entry["name"] == name]
        self.assertEqual(1, len(entries), self.pending())
        return entries[0]

    def assert_preserved(self, name):
        self.assertIn(name, self.ops.containers)
        self.assertTrue(self.ops.containers[name]["State"]["Running"])
        identifier = self.ops.containers[name]["Id"]
        created = [index for index, cmd in enumerate(self.ops.commands)
                   if cmd[:2] == ["docker", "create"] and "--name" in cmd
                   and cmd[cmd.index("--name") + 1] == name]
        start = created[-1] + 1 if created else 0
        damaging = [cmd for cmd in self.ops.commands[start:]
                    if cmd[:2] in (["docker", "kill"], ["docker", "rm"])
                    and cmd[-1] in (name, identifier)]
        self.assertEqual([], damaging)
        port = self.ops.containers[name]["port"]
        self.assertFalse(any(url == f"http://127.0.0.1:{port}/internal/sources/drain"
                             for url, _ in self.http_calls))

    def test_success_keeps_previous_serving_and_records_pending_after_restart(self):
        old = self.state()["current"]["containers"]["serving"]
        old_id = self.ops.containers[old]["Id"]
        self.runner().deploy("example/new@sha256:2")
        self.assert_preserved(old)
        entry = self.pending_for(old)
        self.assertEqual(old_id, entry["container_id"])
        self.assertEqual(self.started, entry["started_at"])
        self.assertIsNone(self.state()["in_progress"])
        self.assertEqual("a", self.state()["current"]["slot"])
        self.assertEqual("ok", self.history()[-1]["result"])
        before = Path(self.cfg.state_file).read_bytes()
        self.runner()
        report = deploy.status(self.cfg, self.ops)
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertIn(entry, report["serving_retirements"])

    def test_guard_rollback_keeps_candidate_while_old_workers_can_reference_it(self):
        self.ops.memory_after_switch = 20 * test_deploy.GIB
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/new@sha256:2")
        candidate = self.cfg.slot_view("a")["containers"]["serving"]
        self.assert_preserved(candidate)
        self.pending_for(candidate)
        self.assertEqual("legacy", self.state()["current"]["slot"])
        self.assertEqual([test_deploy.LEGACY["ports"]["serving"]],
                         deploy.loaded_upstream_ports(self.ops.loaded_upstreams)[0])

    def test_unknown_first_reload_does_not_force_remove_exposed_candidate(self):
        self.reload_failure = 1
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/new@sha256:2")
        candidate = self.cfg.slot_view("a")["containers"]["serving"]
        self.assert_preserved(candidate)
        self.pending_for(candidate)

    def test_partial_second_reload_does_not_force_remove_exposed_candidate(self):
        self.reload_failure = 2
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/new@sha256:2")
        candidate = self.cfg.slot_view("a")["containers"]["serving"]
        self.assert_preserved(candidate)
        self.pending_for(candidate)

    def fail_before_first_reload(self):
        runner = self.runner()
        candidate = self.cfg.slot_view("a")["containers"]["serving"]

        def handoff_failure(*args, **kwargs):
            # A request can enter through Docker DNS as soon as start returns,
            # even though Nginx has never selected this candidate.
            self.ops.containers[candidate]["active_http"] = int(bool(self.cfg.serving_alias))
            raise deploy.DeployError("synthetic handoff failure after internal ingress")

        with mock.patch.object(runner, "handoff_background", side_effect=handoff_failure):
            with self.assertRaises(deploy.DeployError):
                runner.deploy("example/new@sha256:2")
        self.assertEqual(0, self.reload_count)
        return candidate

    def test_internal_request_before_first_reload_survives_failed_handoff(self):
        candidate = self.fail_before_first_reload()
        self.assert_preserved(candidate)
        self.pending_for(candidate)
        self.assertIsNone(self.state()["in_progress"])
        self.assertEqual("legacy", self.state()["current"]["slot"])

    def test_alias_intent_is_durable_before_start_even_when_start_reply_is_lost(self):
        candidate = self.cfg.slot_view("a")["containers"]["serving"]
        original = self.ops.run

        def lost_reply(args, **kwargs):
            if args == ["docker", "start", candidate]:
                intents = self.state().get("serving_alias_exposures", [])
                self.assertTrue(any(item["container_id"] == self.ops.containers[candidate]["Id"]
                                    for item in intents))
                original(args, **kwargs)
                self.ops.containers[candidate]["active_http"] = 1
                raise deploy.DeployError("synthetic lost start reply")
            return original(args, **kwargs)

        with mock.patch.object(self.ops, "run", side_effect=lost_reply):
            with self.assertRaises(deploy.DeployError):
                self.runner().deploy("example/new@sha256:2")
        self.assertEqual(0, self.reload_count)
        self.assert_preserved(candidate)
        self.pending_for(candidate)

    def test_failed_cleanup_retains_exposed_container_when_inspect_is_unavailable(self):
        candidate = self.cfg.slot_view("a")["containers"]["serving"]
        runner = self.runner()
        inspect_original = self.ops.inspect
        inspect_unavailable = False

        def inspect(name, **kwargs):
            if name == candidate and inspect_unavailable:
                return None
            return inspect_original(name, **kwargs)

        def failed_handoff(*args, **kwargs):
            nonlocal inspect_unavailable
            inspect_unavailable = True
            raise deploy.DeployError("synthetic failure after alias exposure")

        with (mock.patch.object(self.ops, "inspect", side_effect=inspect),
              mock.patch.object(runner, "handoff_background", side_effect=failed_handoff)):
            with self.assertRaisesRegex(deploy.DeployError, "cannot pin deferred serving process"):
                runner.deploy("example/new@sha256:2")

        self.assert_preserved(candidate)
        self.assertEqual("background handoff", self.state()["in_progress"]["step"])

    def test_failed_switch_retains_a_restarted_routed_container_without_alias(self):
        self.cfg.serving_alias = ""
        candidate = self.cfg.slot_view("a")["containers"]["serving"]
        runner = self.runner()
        switch_original = runner.switch_to
        restarted_at = "2021-01-01T00:00:00+00:00"

        def restarted_after_switch(view, **kwargs):
            switch_original(view, **kwargs)
            if view["slot"] == "a":
                self.ops.containers[candidate]["State"]["StartedAt"] = restarted_at
                raise deploy.DeployError("synthetic failure after route exposure and restart")

        with mock.patch.object(runner, "switch_to", side_effect=restarted_after_switch):
            with self.assertRaisesRegex(deploy.DeployError, "route exposure and restart"):
                runner.deploy("example/new@sha256:2")

        self.assert_preserved(candidate)
        self.assertEqual(restarted_at, self.pending_for(candidate)["started_at"])
        self.assertEqual("pending", self.pending_for(candidate)["phase"])
        self.assertEqual("legacy", self.state()["current"]["slot"])

    def test_no_shared_alias_does_not_claim_pre_reload_exposure(self):
        self.cfg.serving_alias = ""
        candidate = self.fail_before_first_reload()
        self.assertNotIn(candidate, self.ops.containers)
        self.assertEqual([], self.state().get("serving_alias_exposures", []))

    def test_slot_preflight_rejects_exiting_worker_without_creating_candidate(self):
        self.workers[0]["exiting"] = True
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/new@sha256:2")
        permanent = [cmd for cmd in self.ops.commands if cmd[:2] == ["docker", "create"]
                     and "oneoff" not in cmd[cmd.index("--name") + 1]]
        self.assertEqual([], permanent)
        self.assert_preserved("old-serving")

    def test_slot_preflight_rejects_existing_target_port_reference(self):
        self.tcp = [{"port": self.cfg.slots["a"]["serving"], "state": "ESTAB"}]
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/new@sha256:2")
        permanent = [cmd for cmd in self.ops.commands if cmd[:2] == ["docker", "create"]
                     and "oneoff" not in cmd[cmd.index("--name") + 1]]
        self.assertEqual([], permanent)
        self.assert_preserved("old-serving")

    def test_dry_run_preflight_still_checks_real_worker_and_tcp_evidence(self):
        self.ops.dry_run = True
        before = Path(self.cfg.state_file).read_bytes()
        target = deploy.Target.from_view({**self.cfg.slot_view("a"), "image": "example/new@sha256:2"},
                                         self.cfg.runtime_token_file)
        for exiting, tcp in ((True, []), (False, [{"port": target.ports["serving"], "state": "01"}])):
            with self.subTest(exiting=exiting):
                self.workers[0]["exiting"], self.tcp = exiting, tcp
                with self.assertRaises(deploy.DeployError):
                    self.module.preflight(self.runner(), target)
        self.assertEqual(2, len(self.observations))
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())

    def test_pending_slot_is_not_reused_even_if_process_was_stopped_out_of_band(self):
        self.runner().deploy("example/new@sha256:2")
        # Finish the observed Nginx generations, then deploy to the other slot.
        self.workers = [self.workers[-1]]
        self.runner().deploy("example/newer@sha256:3")
        self.workers = [self.workers[-1]]
        retired = self.state()["previous"]["containers"]["serving"]
        self.ops.containers[retired]["State"].update(Running=False, Status="exited")
        before = len(self.ops.commands)
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/newest@sha256:4")
        self.assertFalse(any(cmd[:2] == ["docker", "rm"] and cmd[-1] == retired
                             for cmd in self.ops.commands[before:]))
        self.pending_for(retired)

    def prepared_retirement(self):
        old = self.state()["current"]["containers"]["serving"]
        self.runner().deploy("example/new@sha256:2")
        self.workers = [self.workers[-1]]
        entry = self.pending_for(old)
        path, evidence = self.evidence_for(entry)
        return old, entry, path, evidence

    def evidence_for(self, entry):
        evidence = {
            "checked_at": dt.datetime.now(dt.timezone.utc).isoformat(),
            "container_id": entry["container_id"], "started_at": entry["started_at"],
            "upstream_sha256": hashlib.sha256(self.ops.files[self.cfg.upstream_file].encode()).hexdigest(),
            "external_routes_verified": True, "internal_clients_verified": True,
            "external_routes_note": "All synthetic ingress entries now select the candidate.",
            "internal_clients_note": "Synthetic internal clients have finished old connections.",
        }
        path = self.tmp / "retirement-evidence.json"
        path.write_text(json.dumps(evidence))
        return path, evidence

    def finalize(self, entry, path, **kwargs):
        return self.module.finalize(self.runner(), entry["container_id"],
                                    evidence_file=str(path), **kwargs)

    def test_explicit_finalize_stops_once_and_retains_container(self):
        old, entry, path, _ = self.prepared_retirement()
        self.finalize(entry, path)
        self.assertIn(old, self.ops.containers)
        self.assertFalse(self.ops.containers[old]["State"]["Running"])
        self.assertEqual("retired", self.pending_for(old)["phase"])
        stop = [cmd for cmd in self.ops.commands if cmd[:2] == ["docker", "kill"] and cmd[-1] == old]
        self.assertEqual(1, len(stop))
        self.assertIn("--signal=TERM", stop[0])
        before = len(self.ops.commands)
        self.finalize(entry, path)
        self.assertEqual([], self.ops.commands[before:])

    def test_same_second_process_start_and_removal_keep_subsecond_order(self):
        real_datetime = dt.datetime
        removed_at = real_datetime(2020, 1, 1, 0, 0, 0, 500000, tzinfo=dt.timezone.utc)

        class FixedDateTime(real_datetime):
            @classmethod
            def now(cls, tz=None):
                return removed_at if tz is not None else removed_at.replace(tzinfo=None)

        old = self.state()["current"]["containers"]["serving"]
        self.ops.containers[old]["State"]["StartedAt"] = "2020-01-01T00:00:00.0894673Z"
        with mock.patch.object(self.module.dt, "datetime", FixedDateTime):
            self.runner().deploy("example/new@sha256:2")
        self.workers = [self.workers[-1]]
        entry = self.pending_for(old)
        fence = self.state()["serving_retirement_fences"][str(entry["port"])]
        self.assertEqual("2020-01-01T00:00:00.500000+00:00", fence["at"])
        self.assertEqual(fence["at"], self.state()["serving_alias_exposures"][0]["recorded_at"])
        path, _ = self.evidence_for(entry)
        self.finalize(entry, path)
        self.assertEqual("retired", self.pending_for(old)["phase"])

    def test_subsecond_removal_before_process_start_is_still_rejected(self):
        old = self.state()["current"]["containers"]["serving"]
        self.ops.containers[old]["State"]["StartedAt"] = "2020-01-01T00:00:00.500000Z"
        with mock.patch.object(self.module, "_now", return_value="2020-01-01T00:00:00.089467+00:00"):
            old, entry, path, _ = self.prepared_retirement()
        with self.assertRaisesRegex(deploy.DeployError, "predates the serving process"):
            self.finalize(entry, path)
        self.assert_preserved(old)

    def test_alias_only_candidate_can_retire_after_internal_work_finishes(self):
        candidate = self.fail_before_first_reload()
        entry = self.pending_for(candidate)
        path, _ = self.evidence_for(entry)
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path)
        self.assert_preserved(candidate)
        self.ops.containers[candidate]["active_http"] = 0
        self.finalize(entry, path)
        self.assertEqual("retired", self.pending_for(candidate)["phase"])
        self.assertEqual(0, self.reload_count)

    def test_nginx_exposed_alias_candidate_still_requires_removal_fence(self):
        self.runner().deploy("example/new@sha256:2")
        old = self.state()["current"]["containers"]["serving"]
        self.workers = [self.workers[-1]]
        self.runner().deploy("example/newer@sha256:3")
        self.workers = [self.workers[-1]]
        entry = self.pending_for(old)
        state = self.state()
        del state["serving_retirement_fences"][str(entry["port"])]
        deploy.save_state(self.cfg, state)
        path, _ = self.evidence_for(entry)
        with self.assertRaisesRegex(deploy.DeployError, "no confirmed route-removal"):
            self.finalize(entry, path)
        self.assert_preserved(old)

    def test_automatic_restart_before_disabling_restart_cannot_receive_old_term(self):
        old, entry, path, _ = self.prepared_retirement()
        original = self.ops.run

        def restarted(args, **kwargs):
            if args[:3] == ["docker", "update", "--restart=no"]:
                self.ops.containers[old]["State"]["StartedAt"] = "2021-01-01T00:00:00+00:00"
            return original(args, **kwargs)

        with mock.patch.object(self.ops, "run", side_effect=restarted):
            with self.assertRaisesRegex(deploy.DeployError, "before TERM"):
                self.finalize(entry, path)
        self.assert_preserved(old)
        self.assertNotIn("term_attempted_at", self.pending_for(old))

    def test_finalize_rejects_same_worker_identity_even_if_no_longer_marked_exiting(self):
        old, entry, path, _ = self.prepared_retirement()
        self.workers.append({"pid": 101, "start": 1001, "exiting": False})
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path)
        self.assert_preserved(old)

    def test_pid_reuse_with_a_new_start_is_not_mistaken_for_old_worker(self):
        old, entry, path, _ = self.prepared_retirement()
        self.workers.append({"pid": 101, "start": 9999, "exiting": False})
        self.finalize(entry, path)
        self.assertFalse(self.ops.containers[old]["State"]["Running"])
        self.assertEqual("retired", self.pending_for(old)["phase"])

    def test_finalize_rejects_changed_container_process_or_image_identity(self):
        old, entry, path, _ = self.prepared_retirement()
        for mutation in ("container", "process", "image"):
            with self.subTest(mutation=mutation):
                original = copy.deepcopy(self.ops.containers[old])
                if mutation == "container":
                    self.ops.containers[old]["Id"] = "replacement-container"
                elif mutation == "process":
                    self.ops.containers[old]["State"]["StartedAt"] = "replacement-process"
                else:
                    self.ops.containers[old]["Image"] = "sha256:replacement"
                with self.assertRaises(deploy.DeployError):
                    self.finalize(entry, path)
                self.assert_preserved(old)
                self.ops.containers[old] = original

    def test_finalize_rejects_changed_master_or_boot(self):
        old, entry, path, _ = self.prepared_retirement()
        self.master["start"] += 1
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path)
        self.assert_preserved(old)

    def test_finalize_rejects_tcp_reference_even_after_old_workers_exit(self):
        old, entry, path, _ = self.prepared_retirement()
        self.tcp = [{"port": entry["port"], "state": "ESTAB"}]
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path)
        self.assert_preserved(old)

    def test_remote_collision_cannot_mask_a_real_reference_or_bypass_retirement_checks(self):
        old, entry, path, evidence = self.prepared_retirement()
        port = entry["port"]
        inbound = [socket_row("0.0.0.0", 443, "0.0.0.0", 0, "0A"),
                   socket_row("192.0.2.1", 443, "198.51.100.7", port)]
        actual = socket_row("::1", 60000, "::1", port)
        for refs in (probe_tcp([port], tcp=inbound, tcp6=[actual]), probe_tcp([port], tcp=inbound, addresses=[])):
            self.tcp = refs
            with self.assertRaisesRegex(deploy.DeployError, "TCP references remain"):
                self.finalize(entry, path)
            self.assert_preserved(old)

        self.tcp = probe_tcp([port], tcp=inbound)
        stale = dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=6)
        path.write_text(json.dumps(evidence | {"checked_at": stale.isoformat()}))
        with self.assertRaisesRegex(deploy.DeployError, "stale"):
            self.finalize(entry, path)
        self.assert_preserved(old)
        path.write_text(json.dumps(evidence))
        self.finalize(entry, path)
        self.assertEqual("retired", self.pending_for(old)["phase"])

    def test_finalize_requires_current_internal_client_evidence(self):
        old, entry, path, evidence = self.prepared_retirement()
        for update in ({"internal_clients_verified": False},
                       {"internal_clients_note": ""},
                       {"checked_at": (dt.datetime.now(dt.timezone.utc) - dt.timedelta(minutes=6)).isoformat()},
                       {"upstream_sha256": "unrelated-route"}):
            with self.subTest(update=update):
                path.write_text(json.dumps(evidence | update))
                with self.assertRaises(deploy.DeployError):
                    self.finalize(entry, path)
                self.assert_preserved(old)

    def test_finalize_refuses_active_application_work(self):
        old, entry, path, _ = self.prepared_retirement()
        self.ops.containers[old]["active_http"] = 1
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path)
        self.assert_preserved(old)

    def test_finalize_timeout_preserves_pending_without_force_stop(self):
        old, entry, path, _ = self.prepared_retirement()
        self.ops.drain_seconds[old] = 20
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path, timeout=2)
        pending = self.pending_for(old)
        self.assertEqual("stopping", pending["phase"])
        self.assertTrue(pending.get("term_attempted_at"))
        self.assertTrue(self.ops.containers[old]["State"]["Running"])
        self.assertFalse(any(cmd[:2] == ["docker", "rm"] and cmd[-1] == old
                             for cmd in self.ops.commands))
        self.ops.sleep(25)
        self.finalize(entry, path, timeout=2)
        self.assertEqual("retired", self.pending_for(old)["phase"])
        stop = [cmd for cmd in self.ops.commands if cmd[:2] == ["docker", "kill"] and cmd[-1] == old]
        self.assertEqual(1, len(stop))

    def test_manual_rollback_reactivates_the_same_retained_process(self):
        old, entry, _, _ = self.prepared_retirement()
        candidate = self.state()["current"]["containers"]["serving"]
        self.runner().rollback()
        self.assertEqual(old, self.state()["current"]["containers"]["serving"])
        self.assertEqual(entry["started_at"], self.ops.containers[old]["State"]["StartedAt"])
        self.assertEqual("active", self.pending_for(old)["phase"])
        self.assertEqual("pending", self.pending_for(candidate)["phase"])
        self.assert_preserved(old)
        self.assert_preserved(candidate)

    def retired_fixed_slot(self):
        self.runner().deploy("example/new@sha256:2")
        old = self.state()["current"]["containers"]["serving"]
        self.workers = [self.workers[-1]]
        self.runner().deploy("example/newer@sha256:3")
        self.workers = [self.workers[-1]]
        entry = self.pending_for(old)
        path, _ = self.evidence_for(entry)
        self.finalize(entry, path)
        return old, self.pending_for(old)

    def fail_during_migration(self, runner, on_failure=None):
        one_off = runner.one_off

        def failed_migration(image, role, args, **kwargs):
            if args[0] == "-migrate-only":
                if on_failure:
                    on_failure()
                raise deploy.CommandTimedOut("synthetic migration interruption")
            return one_off(image, role, args, **kwargs)

        with mock.patch.object(runner, "one_off", side_effect=failed_migration):
            with self.assertRaisesRegex(deploy.CommandTimedOut, "migration interruption"):
                runner.deploy("example/candidate@sha256:4")

    def test_interrupted_migration_keeps_same_generation_retired_and_slot_reusable(self):
        old, finished = self.retired_fixed_slot()
        current = self.state()["current"]
        before = len(self.ops.commands)
        reloads = self.reload_count

        self.fail_during_migration(self.runner())

        self.assertEqual(finished, self.pending_for(old))
        self.assertEqual([], self.state().get("serving_retirement_history", []))
        self.assertFalse(self.ops.containers[old]["State"]["Running"])
        self.assertEqual(current, self.state()["current"])
        self.assertEqual("preparing", self.state()["in_progress"]["phase"])
        self.assertEqual(reloads, self.reload_count)
        self.assertFalse(any(old in cmd and cmd[:2] in (["docker", "create"], ["docker", "rm"],
                                                         ["docker", "start"], ["docker", "kill"])
                             for cmd in self.ops.commands[before:]))
        self.runner().resume()
        self.assertEqual(old, self.state()["current"]["containers"]["serving"])

    def test_interrupted_preparation_cannot_reuse_slot_when_reload_is_unconfirmed(self):
        old, finished = self.retired_fixed_slot()

        def lose_reload_receipt():
            state = self.state()
            state["serving_last_reload"]["reload_confirmed"] = False
            deploy.save_state(self.cfg, state)

        self.fail_during_migration(self.runner(), lose_reload_receipt)

        self.assertIn(old, self.ops.containers)
        self.assertEqual(finished, self.pending_for(old))
        self.assertEqual([], self.state().get("serving_retirement_history", []))
        for action in ("resume", "abort"):
            with self.assertRaisesRegex(deploy.DeployError, "managed route reload is not confirmed"):
                getattr(self.runner(), action)()
        self.assertEqual("preparing", self.state()["in_progress"]["phase"])
        self.assertIn(old, self.ops.containers)

    def test_failed_rollback_before_start_keeps_the_retirement_receipt(self):
        old, finished = self.retired_fixed_slot()
        original = self.ops.run
        reloads = self.reload_count

        def failed_start(args, **kwargs):
            if args == ["docker", "start", old]:
                raise deploy.DeployError("synthetic start refusal")
            return original(args, **kwargs)

        with mock.patch.object(self.ops, "run", side_effect=failed_start):
            with self.assertRaisesRegex(deploy.DeployError, "start refusal"):
                self.runner().rollback()

        self.assertEqual(finished, self.pending_for(old))
        self.assertFalse(self.ops.containers[old]["State"]["Running"])
        self.assertEqual(reloads, self.reload_count)
        intent = next(entry for entry in self.state()["serving_alias_exposures"] if entry["name"] == old)
        self.assertEqual(finished["started_at"], intent["previous_started_at"])
        self.assertIsNone(intent["started_at"])
        self.assertEqual("failed", self.state()["in_progress"]["phase"])

    def test_failed_rollback_records_restarted_retired_process_before_any_reload(self):
        old, finished = self.retired_fixed_slot()
        runner = self.runner()
        reloads = self.reload_count

        def restored_handoff(*args, **kwargs):
            self.ops.containers[old]["active_http"] = 1
            raise deploy.BackgroundRestored("synthetic current background restored")

        with mock.patch.object(runner, "handoff_background", side_effect=restored_handoff):
            with self.assertRaises(deploy.BackgroundRestored):
                runner.rollback()
        entry = self.pending_for(old)
        self.assertEqual("pending", entry["phase"])
        self.assertNotEqual(finished["started_at"], entry["started_at"])
        self.assertTrue(self.ops.containers[old]["State"]["Running"])
        self.assertEqual(reloads, self.reload_count)
        self.assertIsNone(self.state()["in_progress"])
        path, _ = self.evidence_for(entry)
        with self.assertRaisesRegex(deploy.DeployError, "active or unverified work"):
            self.finalize(entry, path)
        self.ops.containers[old]["active_http"] = 0
        self.finalize(entry, path)
        self.assertEqual("retired", self.pending_for(old)["phase"])

    def test_manual_rollback_refuses_a_process_whose_term_was_already_attempted(self):
        old, entry, path, _ = self.prepared_retirement()
        self.ops.drain_seconds[old] = 20
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path, timeout=2)
        before = len(self.ops.commands)
        with self.assertRaises(deploy.DeployError):
            self.runner().rollback()
        self.assertFalse(any(cmd[:2] == ["docker", "start"]
                             for cmd in self.ops.commands[before:]))
        self.assertEqual("stopping", self.pending_for(old)["phase"])

    def test_manual_rollback_refuses_a_stopped_process_not_explicitly_finalized(self):
        old, _, _, _ = self.prepared_retirement()
        self.ops.containers[old]["State"].update(Running=False, Status="exited")
        before = len(self.ops.commands)
        with self.assertRaises(deploy.DeployError):
            self.runner().rollback()
        self.assertFalse(any(cmd[:2] == ["docker", "start"]
                             for cmd in self.ops.commands[before:]))

    def test_finalization_cli_requires_the_shared_release_lock(self):
        with (mock.patch.object(deploy.Config, "load", return_value=self.cfg),
              mock.patch.object(deploy, "Ops", return_value=self.ops),
              mock.patch.object(self.module, "finalize") as finalize,
              deploy.release_lock(self.cfg.lock_file)):
            code = deploy.main(["--config", "example.json", "retire-pending",
                                "--container-id", "fixture-id", "--evidence-file", "fixture-evidence.json"])
        self.assertEqual(1, code)
        finalize.assert_not_called()

    def test_unknown_reload_generation_keeps_exposed_serving_without_term(self):
        real_run = self.run_original
        def no_worker_generation(args, **kwargs):
            return real_run(args, **kwargs)
        with mock.patch.object(self.ops, "run", side_effect=no_worker_generation):
            with self.assertRaises(deploy.DeployError):
                self.runner().deploy("example/new@sha256:2")
        candidate = self.cfg.slot_view("a")["containers"]["serving"]
        self.assert_preserved(candidate)
        self.pending_for(candidate)

    def test_finalize_resume_while_stopping_does_not_repeat_term(self):
        old, entry, path, _ = self.prepared_retirement()
        self.ops.drain_seconds[old] = 20
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path, timeout=2)
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path, timeout=2)
        self.assertEqual("stopping", self.pending_for(old)["phase"])
        stop = [cmd for cmd in self.ops.commands if cmd[:2] == ["docker", "kill"] and cmd[-1] == old]
        self.assertEqual(1, len(stop))

    def stopping_serving(self):
        old, entry, path, _ = self.prepared_retirement()
        self.ops.drain_seconds[old] = 20
        with self.assertRaisesRegex(deploy.DeployError, "still draining"):
            self.finalize(entry, path, timeout=2)
        self.assertEqual("stopping", self.pending_for(old)["phase"])
        return old, self.pending_for(old), path

    def retirement_cli(self, entry, *, dry_run, evidence_file=None):
        args = ["--config", "fixture-config.json"]
        if dry_run:
            args.append("--dry-run")
        args.extend(["retire-pending", "--container-id", entry["container_id"]])
        if evidence_file is not None:
            args.extend(["--evidence-file", str(evidence_file)])
        with (mock.patch.object(self.ops, "dry_run", dry_run),
              mock.patch.object(deploy.Config, "load", return_value=self.cfg),
              mock.patch.object(deploy, "Ops", return_value=self.ops),
              mock.patch("sys.stderr", new_callable=io.StringIO) as stderr):
            code = deploy.main(args)
        return code, stderr.getvalue()

    def test_dry_run_observes_running_then_exited_without_requiring_the_original_evidence_file(self):
        old, entry, path = self.stopping_serving()
        before = Path(self.cfg.state_file).read_bytes()
        command_start = len(self.ops.commands)
        http_start = len(self.http_calls)

        self.tcp = [{"port": entry["port"], "state": "ESTAB"}]
        for evidence_file in (path, None):
            code, error = self.retirement_cli(entry, dry_run=True, evidence_file=evidence_file)
            self.assertEqual(0, code, error)
            self.assertIn("recorded serving generation is still running", self.ops.logs[-1])
            if evidence_file:
                path.unlink()
        self.ops.sleep(25)
        self.tcp.clear()
        code, error = self.retirement_cli(entry, dry_run=True)

        self.assertEqual(0, code, error)
        self.assertIn("recorded serving generation has exited", self.ops.logs[-1])
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assertEqual([], self.http_calls[http_start:])
        self.assertTrue(all(cmd == [self.cfg.nginx_bin, "-T"] for cmd in self.ops.commands[command_start:]))
        self.assertIn(old, self.ops.containers)
        self.assertEqual(entry, self.pending_for(old))

    def test_dry_run_distinguishes_changed_missing_and_unobserved_processes(self):
        old, entry, _ = self.stopping_serving()
        before = Path(self.cfg.state_file).read_bytes()

        with mock.patch.object(self.ops, "inspect", return_value=None):
            code, error = self.retirement_cli(entry, dry_run=True)
        self.assertEqual(1, code)
        self.assertIn("cannot observe serving process", error)

        self.ops.containers[old]["State"]["StartedAt"] = "2021-01-01T00:00:00+00:00"
        code, error = self.retirement_cli(entry, dry_run=True)
        self.assertEqual(1, code)
        self.assertIn("serving identity changed", error)

        self.ops.containers.pop(old)
        code, error = self.retirement_cli(entry, dry_run=True)
        self.assertEqual(1, code)
        self.assertIn("serving container is missing", error)
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())

    def test_first_stop_and_resume_reject_missing_verification(self):
        old, entry, _, _ = self.prepared_retirement()
        before = Path(self.cfg.state_file).read_bytes()
        code, error = self.retirement_cli(entry, dry_run=False)
        self.assertEqual(1, code)
        self.assertIn("--evidence-file is required", error)
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.assert_preserved(old)

        path, _ = self.evidence_for(entry)
        self.ops.drain_seconds[old] = 20
        with self.assertRaisesRegex(deploy.DeployError, "still draining"):
            self.finalize(entry, path, timeout=2)
        state = self.state()
        state["serving_retirements"][0].pop("verification")
        deploy.save_state(self.cfg, state)
        before = Path(self.cfg.state_file).read_bytes()
        for dry_run in (True, False):
            with self.subTest(dry_run=dry_run):
                code, error = self.retirement_cli(entry, dry_run=dry_run)
                self.assertEqual(1, code)
                self.assertIn("recorded retirement verification is missing", error)
                self.assertEqual(before, Path(self.cfg.state_file).read_bytes())

    def test_resume_rechecks_live_route_and_process_after_successful_dry_run(self):
        old, entry, _ = self.stopping_serving()
        self.ops.sleep(25)
        code, error = self.retirement_cli(entry, dry_run=True)
        self.assertEqual(0, code, error)
        current_route = self.ops.files[self.cfg.upstream_file]

        state = self.state()
        deploy.save_state(self.cfg, {**state, "in_progress": {"step": "fixture switch"}})
        code, error = self.retirement_cli(entry, dry_run=True)
        self.assertEqual(1, code)
        self.assertIn("active release", error)
        deploy.save_state(self.cfg, state)

        before = Path(self.cfg.state_file).read_bytes()
        self.ops.files[self.cfg.upstream_file] = deploy.replace_serving(current_route, [entry["port"]])
        for dry_run in (True, False):
            with self.subTest(dry_run=dry_run):
                code, error = self.retirement_cli(entry, dry_run=dry_run)
                self.assertEqual(1, code)
                self.assertIn("still referenced by the managed route", error)
                self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.ops.files[self.cfg.upstream_file] = current_route

        process = self.ops.containers[old]["State"]
        process["StartedAt"] = "2021-01-01T00:00:00+00:00"
        code, error = self.retirement_cli(entry, dry_run=False)
        self.assertEqual(1, code)
        self.assertIn("serving identity changed", error)
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        process["StartedAt"] = entry["started_at"]

        self.tcp = [{"port": entry["port"], "state": "ESTAB"}]
        code, error = self.retirement_cli(entry, dry_run=False)
        self.assertEqual(1, code)
        self.assertIn("TCP references remain", error)
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        self.tcp.clear()

        code, error = self.retirement_cli(entry, dry_run=False)
        self.assertEqual(0, code, error)
        self.assertEqual("retired", self.pending_for(old)["phase"])
        stops = [cmd for cmd in self.ops.commands if cmd[:2] == ["docker", "kill"] and cmd[-1] == old]
        self.assertEqual(1, len(stops))

    def test_failed_probe_cannot_be_interpreted_as_no_workers_or_no_tcp(self):
        with mock.patch.object(self.module, "observe", return_value={"verified": False, "workers": [], "tcp": []}):
            with self.assertRaises(deploy.DeployError):
                self.runner().deploy("example/new@sha256:2")
        self.assertEqual(0, self.reload_count)
        self.assert_preserved("old-serving")

    def test_disabled_mode_still_blocks_known_pending_slot_reuse(self):
        self.runner().deploy("example/new@sha256:2")
        self.workers = [self.workers[-1]]
        self.runner().deploy("example/newer@sha256:3")
        self.cfg.defer_serving_retirement = False
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/newest@sha256:4")

    def test_restarted_retired_container_gets_new_pending_identity_and_fence(self):
        old, entry, path, _ = self.prepared_retirement()
        self.finalize(entry, path)
        finished = copy.deepcopy(self.pending_for(old))
        self.runner().rollback()
        restarted_at = self.ops.containers[old]["State"]["StartedAt"]
        self.assertNotEqual(finished["started_at"], restarted_at)
        self.workers = [self.workers[-1]]
        self.runner().rollback()
        new_entry = self.pending_for(old)
        self.assertEqual("pending", new_entry["phase"])
        self.assertEqual(restarted_at, new_entry["started_at"])
        self.assertNotIn("term_attempted_at", new_entry)
        self.assertIn(finished, self.state()["serving_retirement_history"])
        fence = self.state()["serving_retirement_fences"][str(new_entry["port"])]
        self.assertGreaterEqual(dt.datetime.fromisoformat(fence["at"]),
                                dt.datetime.fromisoformat(new_entry["started_at"]))

    def test_finalization_failure_before_term_can_retry_with_fresh_evidence(self):
        old, entry, path, evidence = self.prepared_retirement()
        self.tcp = [{"port": entry["port"], "state": "ESTAB"}]
        with self.assertRaises(deploy.DeployError):
            self.finalize(entry, path)
        self.assertEqual("pending", self.pending_for(old)["phase"])
        self.assertNotIn("term_attempted_at", self.pending_for(old))
        self.tcp = []
        path.write_text(json.dumps(evidence | {"checked_at": dt.datetime.now(dt.timezone.utc).isoformat()}))
        self.finalize(entry, path)
        self.assertEqual("retired", self.pending_for(old)["phase"])


if __name__ == "__main__":
    unittest.main()
