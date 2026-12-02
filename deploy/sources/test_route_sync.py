"""Route reconciliation uses synthetic local state and never runs Docker/Nginx."""

import copy
import hashlib
import io
import subprocess
import sys
import tempfile
import unittest
from contextlib import contextmanager
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import deploy  # noqa: E402
from test_deploy import FakeOps, LEGACY, make_config  # noqa: E402


def legacy_upstreams(view):
    """Keep an old dual route fixture independent of the new renderer."""
    ports = view["ports"]
    return (
        "# Fixture header: preserve this comment.\n"
        "upstream sources_main_serving {\n"
        "    zone sources_main_serving 64k;\n"
        f"    server 127.0.0.1:{ports['serving']} max_fails=1 fail_timeout=5s;\n"
        f"    server 127.0.0.1:{ports['standby']} backup max_fails=1 fail_timeout=5s;\n"
        "}\n\n"
        "# Fixture admin comment: preserve this byte for byte.\n"
        "upstream sources_main_admin {\n"
        "    zone sources_main_admin 64k;\n"
        f"    server 127.0.0.1:{ports['background']};\n"
        "    keepalive 16;\n"
        "}\n# Fixture footer.\n"
    )


class RouteSyncTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.addCleanup(self.directory.cleanup)
        self.tmp = Path(self.directory.name)
        self.cfg = make_config(self.tmp)
        self.ops = FakeOps(self.tmp)
        self.ops.upstream_file = self.cfg.upstream_file
        self.current = copy.deepcopy(LEGACY)
        # Route reconciliation must remain usable before explicit state migration.
        # Keep this old topology independent of the normal two-role fixture.
        self.current["containers"]["standby"] = "old-spare"
        self.current["ports"]["standby"] = 9428
        self.current["runtime_token_files"]["standby"] = "/legacy/s/runtime.token"
        for role, name in self.current["containers"].items():
            self.ops.add(name, self.current["ports"][role])
            self.ops.containers[name]["role"] = "background" if role == "background" else "serving"
            self.ops.containers[name]["HostConfig"]["PortBindings"]["8080/tcp"][0]["HostIp"] = "127.0.0.1"
        self.before = legacy_upstreams(self.current)
        self.set_route(self.before)
        self.initial_state = {
            "current": self.current,
            "previous": None,
            "in_progress": None,
            "slots": {self.current["slot"]: self.current},
            "fixture_metadata": {"keep": True},
        }
        deploy.save_state(self.cfg, self.initial_state)

    def set_route(self, text):
        self.ops.files[self.cfg.upstream_file] = text
        self.ops.loaded_upstreams = text

    def state(self):
        return deploy.load_state(self.cfg)

    def reloads(self):
        return [command for command in self.ops.commands
                if command == [self.cfg.nginx_bin, "-s", "reload"]]

    def nginx_tests(self):
        return [command for command in self.ops.commands
                if command == [self.cfg.nginx_bin, "-t"]]

    def assert_no_docker_mutations(self):
        forbidden = {"create", "start", "stop", "kill", "rm", "update", "restart", "network"}
        self.assertFalse([command for command in self.ops.commands
                          if command[0] == "docker" and command[1] in forbidden])

    def assert_route_unchanged(self, expected=None):
        expected = self.before if expected is None else expected
        self.assertEqual(expected, self.ops.files.get(self.cfg.upstream_file))
        self.assertEqual(expected, self.ops.loaded_upstreams)
        self.assertEqual([], self.reloads())
        self.assert_no_docker_mutations()

    def assert_single_serving(self):
        text = self.ops.files[self.cfg.upstream_file]
        self.assertEqual(([self.current["ports"]["serving"]], self.current["ports"]["background"]),
                         deploy.loaded_upstream_ports(text))
        serving = deploy.SERVING_BLOCK.search(text).group(0)
        self.assertEqual(1, serving.count("server "))
        self.assertIn("max_fails=0;", serving)
        self.assertNotIn("backup", serving)
        self.assertNotIn("fail_timeout", serving)
        self.assertEqual(self.before.split("# Fixture admin comment:", 1)[1],
                         text.split("# Fixture admin comment:", 1)[1])

    def test_preview_is_read_only(self):
        state_bytes = Path(self.cfg.state_file).read_bytes()
        files = copy.deepcopy(self.ops.files)
        with mock.patch.object(self.ops, "write_file_atomic", wraps=self.ops.write_file_atomic) as write:
            report = deploy.Deployer(self.cfg, self.ops).route()
        self.assertIsInstance(report, dict)
        self.assertEqual(hashlib.sha256(self.before.encode()).hexdigest(), report["before_sha256"])
        self.assertEqual(hashlib.sha256(report["upstream"].encode()).hexdigest(), report["after_sha256"])
        write.assert_not_called()
        self.assertEqual(state_bytes, Path(self.cfg.state_file).read_bytes())
        self.assertEqual(files, self.ops.files)
        self.assertFalse(Path(self.cfg.history_file).exists())
        self.assertFalse(Path(self.cfg.lock_file).exists())
        self.assert_route_unchanged()
        self.assertEqual([], self.nginx_tests())

    def test_sync_changes_only_serving_and_preserves_release_state(self):
        report = deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertIsInstance(report, dict)
        self.assert_single_serving()
        self.assertEqual(self.ops.files[self.cfg.upstream_file], self.ops.loaded_upstreams)
        self.assertEqual(1, len(self.nginx_tests()))
        self.assertEqual(1, len(self.reloads()))
        state = self.state()
        for field in ("current", "previous", "slots", "fixture_metadata"):
            self.assertEqual(self.initial_state[field], state[field], field)
        self.assertIsNone(state["in_progress"])
        self.assert_no_docker_mutations()

    def test_already_single_route_is_verified_without_reloading(self):
        deploy.Deployer(self.cfg, self.ops).route(sync=True)
        first = self.ops.files[self.cfg.upstream_file]
        self.ops.commands.clear()
        deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertEqual(first, self.ops.files[self.cfg.upstream_file])
        self.assertEqual([], self.nginx_tests())
        self.assertEqual([], self.reloads())
        self.assertIsNone(self.state()["in_progress"])
        self.assert_no_docker_mutations()

    def test_sync_does_not_need_standby_to_be_healthy(self):
        self.ops.containers.pop(self.current["containers"]["standby"])
        deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_single_serving()
        self.assertIsNone(self.state()["in_progress"])

    def test_dry_run_sync_does_not_write_state_or_routes(self):
        self.ops.dry_run = True
        state_bytes = Path(self.cfg.state_file).read_bytes()
        files = copy.deepcopy(self.ops.files)
        deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertEqual(state_bytes, Path(self.cfg.state_file).read_bytes())
        self.assertEqual(files, self.ops.files)
        self.assertFalse(Path(self.cfg.history_file).exists())
        self.assert_route_unchanged()

    def test_all_in_progress_values_refuse_sync_without_overwriting_them(self):
        values = [{}, {"phase": "deploying"}, {"phase": "held"}, {"phase": "aborting"},
                  {"phase": "interrupted"}, {"phase": "route-sync", "id": "other-operation"},
                  {"failed": "fixture failure"}]
        for progress in values:
            with self.subTest(progress=progress):
                state = copy.deepcopy(self.initial_state)
                state["in_progress"] = progress
                deploy.save_state(self.cfg, state)
                state_bytes = Path(self.cfg.state_file).read_bytes()
                with self.assertRaises(deploy.DeployError):
                    deploy.Deployer(self.cfg, self.ops).route(sync=True)
                self.assertEqual(state_bytes, Path(self.cfg.state_file).read_bytes())
                self.assert_route_unchanged()

    def test_missing_current_refuses_without_writing(self):
        state = self.state()
        state["current"] = None
        deploy.save_state(self.cfg, state)
        with self.assertRaises(deploy.DeployError):
            deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_route_unchanged()

    def test_missing_upstream_file_refuses_without_creating_it(self):
        self.ops.files.pop(self.cfg.upstream_file)
        with self.assertRaises(deploy.DeployError):
            deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertNotIn(self.cfg.upstream_file, self.ops.files)
        self.assertEqual(self.before, self.ops.loaded_upstreams)
        self.assertEqual([], self.reloads())

    def test_ambiguous_or_inconsistent_routes_refuse_without_writing(self):
        serving = self.current["ports"]["serving"]
        standby = self.current["ports"]["standby"]
        background = self.current["ports"]["background"]
        first_block = deploy.SERVING_BLOCK.search(self.before).group(0)
        cases = {
            "duplicate serving": self.before + "\n" + first_block + "\n",
            "duplicate admin": self.before + self.before[self.before.index("upstream sources_main_admin"):],
            "missing serving": self.before.replace(first_block, ""),
            "missing admin": first_block + "\n",
            "foreign serving": self.before.replace(f":{serving} ", ":9591 "),
            "reversed serving": self.before.replace(f":{serving} ", ":SWAP ")
                .replace(f":{standby} ", f":{serving} ").replace(":SWAP ", f":{standby} "),
            "foreign admin": self.before.replace(f":{background};", ":9593;"),
            "extra serving": self.before.replace("    zone sources_main_serving 64k;",
                                                  "    zone sources_main_serving 64k;\n"
                                                  "    server 127.0.0.1:9595;"),
            "unknown serving option": self.before.replace("    zone sources_main_serving 64k;",
                                                            "    zone sources_main_serving 64k;\n"
                                                            "    keepalive 8;"),
        }
        for name, text in cases.items():
            with self.subTest(name=name):
                deploy.save_state(self.cfg, copy.deepcopy(self.initial_state))
                self.set_route(text)
                with self.assertRaises(deploy.DeployError):
                    deploy.Deployer(self.cfg, self.ops).route(sync=True)
                self.assert_route_unchanged(text)

    def test_unhealthy_serving_refuses_route_change(self):
        self.ops.unready_ports.add(self.current["ports"]["serving"])
        with self.assertRaises(deploy.DeployError):
            deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_route_unchanged()

    def test_wrong_runtime_role_refuses_route_change(self):
        self.ops.containers[self.current["containers"]["serving"]]["role"] = "background"
        with self.assertRaises(deploy.DeployError):
            deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_route_unchanged()

    def test_unhealthy_admin_is_not_moved_to_another_slot(self):
        self.ops.unready_ports.add(self.current["ports"]["background"])
        with self.assertRaises(deploy.DeployError):
            deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_route_unchanged()

    def test_container_identity_and_health_failures_refuse_route_change(self):
        name = self.current["containers"]["serving"]
        original = copy.deepcopy(self.ops.containers[name])
        changes = {
            "wrong name": lambda c: c.update(Name="/unrelated-serving"),
            "missing identity": lambda c: c.pop("Id"),
            "stopped": lambda c: c["State"].update(Running=False),
            "restarting": lambda c: c["State"].update(Restarting=True),
            "oom": lambda c: c["State"].update(OOMKilled=True),
            "wrong port": lambda c: c["HostConfig"]["PortBindings"]["8080/tcp"][0]
                .update(HostPort="9591"),
            "non-loopback": lambda c: c["HostConfig"]["PortBindings"]["8080/tcp"][0]
                .update(HostIp="192.0.2.10"),
            "wildcard": lambda c: c["HostConfig"]["PortBindings"]["8080/tcp"][0]
                .update(HostIp="0.0.0.0"),
            "missing bind address": lambda c: c["HostConfig"]["PortBindings"]["8080/tcp"][0]
                .pop("HostIp"),
        }
        for label, mutate in changes.items():
            with self.subTest(label=label):
                deploy.save_state(self.cfg, copy.deepcopy(self.initial_state))
                self.ops.containers[name] = copy.deepcopy(original)
                mutate(self.ops.containers[name])
                with self.assertRaises(deploy.DeployError):
                    deploy.Deployer(self.cfg, self.ops).route(sync=True)
                self.assert_route_unchanged()

    def test_container_restarting_during_probe_refuses_route_change(self):
        http_json = self.ops.http_json
        name = self.current["containers"]["serving"]
        health_url = f"http://127.0.0.1:{self.current['ports']['serving']}/health"
        changed = []

        def restart_after_health(url, **kwargs):
            response = http_json(url, **kwargs)
            if url == health_url and not changed:
                changed.append(True)
                self.ops.containers[name]["RestartCount"] += 1
                self.ops.containers[name]["State"]["StartedAt"] = "fixture-restarted"
            return response

        with mock.patch.object(self.ops, "http_json", restart_after_health):
            with self.assertRaises(deploy.DeployError):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertTrue(changed, "the failure must happen after a successful application probe")
        self.assert_route_unchanged()

    def test_container_image_mismatch_refuses_route_change(self):
        container = self.ops.containers[self.current["containers"]["serving"]]
        container["Config"]["Image"] = "unrelated-fixture-image"
        container["Image"] = "sha256:" + "a" * 64
        run = self.ops.run
        checks = []

        def inspect_different_image(args, **kwargs):
            if args[:3] == ["docker", "image", "inspect"]:
                checks.append(args)
                return subprocess.CompletedProcess(args, 0, "sha256:" + "b" * 64 + "\n", "")
            return run(args, **kwargs)

        with mock.patch.object(self.ops, "run", inspect_different_image):
            with self.assertRaises(deploy.DeployError):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertTrue(checks)
        self.assert_route_unchanged()

    def test_image_alias_is_accepted_only_when_local_image_id_matches(self):
        container = self.ops.containers[self.current["containers"]["serving"]]
        container["Config"]["Image"] = "fixture-image-alias"
        container["Image"] = "sha256:" + "a" * 64
        run = self.ops.run
        checks = []

        def inspect_same_image(args, **kwargs):
            if args[:3] == ["docker", "image", "inspect"]:
                checks.append(args)
                return subprocess.CompletedProcess(args, 0, container["Image"] + "\n", "")
            return run(args, **kwargs)

        with mock.patch.object(self.ops, "run", inspect_same_image):
            deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertTrue(checks)
        self.assert_single_serving()

    def test_expired_probe_never_writes_the_route(self):
        runner = deploy.Deployer(self.cfg, self.ops)
        snapshot_now = runner.snapshot_now
        captured = []

        def expired_snapshot(*args, **kwargs):
            snapshot = snapshot_now(*args, **kwargs)
            captured.append(snapshot)
            self.ops.clock += deploy.SNAPSHOT_TTL_SECONDS + 1
            return snapshot

        with mock.patch.object(runner, "snapshot_now", expired_snapshot):
            with self.assertRaises(deploy.DeployError):
                runner.route(sync=True)
        self.assertTrue(captured)
        self.assert_route_unchanged()

    def test_slow_upstream_read_rechecks_ttl_before_atomic_write(self):
        for delayed_read in (2, 3):
            with self.subTest(delayed_read=delayed_read):
                deploy.save_state(self.cfg, copy.deepcopy(self.initial_state))
                reads = []
                read_text = self.ops.read_text

                def slow_read(path):
                    text = read_text(path)
                    if path == self.cfg.upstream_file:
                        reads.append(text)
                        if len(reads) == delayed_read:
                            self.ops.clock += deploy.SNAPSHOT_TTL_SECONDS + 1
                    return text

                with mock.patch.object(self.ops, "read_text", slow_read), \
                        mock.patch.object(self.ops, "write_file_atomic", wraps=self.ops.write_file_atomic) as write:
                    with self.assertRaisesRegex(deploy.DeployError, "TTL"):
                        deploy.Deployer(self.cfg, self.ops).route(sync=True)
                self.assertGreaterEqual(len(reads), delayed_read)
                write.assert_not_called()
                self.assert_route_unchanged()

    def test_changed_previous_file_is_not_overwritten_at_atomic_write_boundary(self):
        reads = []
        changed = self.before + "# Concurrent configuration edit.\n"
        read_text = self.ops.read_text

        def replace_before_write(path):
            text = read_text(path)
            if path == self.cfg.upstream_file:
                reads.append(text)
                if len(reads) == 3:
                    self.ops.files[path] = changed
                    return changed
            return text

        with mock.patch.object(self.ops, "read_text", replace_before_write), \
                mock.patch.object(self.ops, "write_file_atomic", wraps=self.ops.write_file_atomic) as write:
            with self.assertRaises(deploy.DeployError):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertGreaterEqual(len(reads), 3)
        write.assert_not_called()
        self.assertEqual(changed, self.ops.files[self.cfg.upstream_file])
        self.assertEqual(self.before, self.ops.loaded_upstreams)
        self.assertEqual([], self.reloads())

    def test_nginx_test_failure_restores_exact_file_without_reload(self):
        self.ops.nginx_test_rc = 1
        writes = []
        write_file = self.ops.write_file_atomic

        def record_write(path, text, **kwargs):
            if path == self.cfg.upstream_file:
                writes.append(text)
            return write_file(path, text, **kwargs)

        with mock.patch.object(self.ops, "write_file_atomic", record_write):
            with self.assertRaisesRegex(deploy.DeployError, "nginx -t"):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assertGreaterEqual(len(writes), 2, "exercise write-and-restore, not a preflight failure")
        self.assertNotEqual(self.before, writes[0])
        self.assertEqual(self.before, writes[-1])
        self.assert_route_unchanged()

    def test_nginx_test_timeout_restores_file_without_reload(self):
        run = self.ops.run

        def test_timeout(args, **kwargs):
            if args == [self.cfg.nginx_bin, "-t"]:
                raise subprocess.TimeoutExpired(args, kwargs.get("timeout", 1))
            return run(args, **kwargs)

        with mock.patch.object(self.ops, "run", test_timeout):
            with self.assertRaisesRegex(deploy.DeployError, "nginx -t"):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_route_unchanged()

    def test_nginx_test_command_error_restores_file_without_reload(self):
        run = self.ops.run

        def command_error(args, **kwargs):
            if args == [self.cfg.nginx_bin, "-t"]:
                raise deploy.DeployError("fixture nginx command failure")
            return run(args, **kwargs)

        with mock.patch.object(self.ops, "run", command_error):
            with self.assertRaisesRegex(deploy.DeployError, "nginx -t"):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_route_unchanged()

    def test_reload_command_error_keeps_unknown_new_route(self):
        run = self.ops.run

        def command_error(args, **kwargs):
            result = run(args, **kwargs)
            if args == [self.cfg.nginx_bin, "-s", "reload"]:
                raise deploy.DeployError("fixture reload command failure")
            return result

        with mock.patch.object(self.ops, "run", command_error):
            with self.assertRaisesRegex(deploy.DeployError, "reload"):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_single_serving()
        self.assertEqual(self.ops.files[self.cfg.upstream_file], self.ops.loaded_upstreams)
        self.assertEqual(1, len(self.reloads()))
        self.assertEqual("route-sync", self.state()["in_progress"]["phase"])
        self.assertEqual("unverified", self.state()["in_progress"]["reload_outcome"])
        self.assert_no_docker_mutations()

    def test_interrupt_during_nginx_test_restores_file_without_reload(self):
        run = self.ops.run

        def test_interrupted(args, **kwargs):
            if args == [self.cfg.nginx_bin, "-t"]:
                raise KeyboardInterrupt()
            return run(args, **kwargs)

        with mock.patch.object(self.ops, "run", test_interrupted):
            with self.assertRaisesRegex(deploy.DeployError, "nginx -t"):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_route_unchanged()
        self.assertEqual("route-sync", self.state()["in_progress"]["phase"])

    def test_interrupt_after_reload_leaves_unknown_route_for_manual_recovery(self):
        run = self.ops.run

        def reload_interrupted(args, **kwargs):
            result = run(args, **kwargs)
            if args == [self.cfg.nginx_bin, "-s", "reload"]:
                raise KeyboardInterrupt()
            return result

        with mock.patch.object(self.ops, "run", reload_interrupted):
            with self.assertRaisesRegex(deploy.DeployError, "reload"):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_single_serving()
        self.assertEqual(self.ops.files[self.cfg.upstream_file], self.ops.loaded_upstreams)
        self.assertEqual(1, len(self.reloads()))
        self.assertEqual("unverified", self.state()["in_progress"]["reload_outcome"])
        self.assert_no_docker_mutations()

    def test_reload_timeout_retains_possible_loaded_route_and_blocks_release_recovery(self):
        run = self.ops.run

        def reload_then_timeout(args, **kwargs):
            result = run(args, **kwargs)
            if args == [self.cfg.nginx_bin, "-s", "reload"]:
                raise subprocess.TimeoutExpired(args, kwargs.get("timeout", 1))
            return result

        with mock.patch.object(self.ops, "run", reload_then_timeout):
            with self.assertRaisesRegex(deploy.DeployError, "reload"):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_single_serving()
        self.assertEqual(self.ops.files[self.cfg.upstream_file], self.ops.loaded_upstreams)
        self.assertEqual(1, len(self.reloads()))
        failed = self.state()["in_progress"]
        self.assertEqual("route-sync", failed["phase"])
        self.assertEqual("route-sync", failed["operation"])
        self.assertIn("id", failed)
        commands = list(self.ops.commands)
        for action in ("resume", "abort", "rollback"):
            with self.subTest(action=action):
                with self.assertRaises(deploy.DeployError):
                    getattr(deploy.Deployer(self.cfg, self.ops), action)()
                self.assertEqual(failed, self.state()["in_progress"])
                self.assertEqual(commands, self.ops.commands)
        self.assert_no_docker_mutations()

    def test_failed_postwrite_probe_does_not_correct_route_or_reload_again(self):
        run = self.ops.run

        def fail_after_reload(args, **kwargs):
            result = run(args, **kwargs)
            if args == [self.cfg.nginx_bin, "-s", "reload"]:
                self.ops.unready_ports.add(self.current["ports"]["serving"])
            return result

        with mock.patch.object(self.ops, "run", fail_after_reload):
            with self.assertRaises(deploy.DeployError):
                deploy.Deployer(self.cfg, self.ops).route(sync=True)
        self.assert_single_serving()
        self.assertEqual(1, len(self.reloads()))
        self.assertIsNotNone(self.state()["in_progress"])
        self.assertEqual(self.current, self.state()["current"])
        self.assert_no_docker_mutations()

    def test_another_operation_progress_is_never_cleared(self):
        runner = deploy.Deployer(self.cfg, self.ops)
        verify = runner.verify_loaded_route
        other_progress = {"phase": "route-sync", "operation": "route-sync", "id": "other-operation"}

        def replace_progress_after_verification(*args, **kwargs):
            result = verify(*args, **kwargs)
            state = self.state()
            state["in_progress"] = other_progress
            deploy.save_state(self.cfg, state)
            return result

        with mock.patch.object(runner, "verify_loaded_route", replace_progress_after_verification):
            with self.assertRaisesRegex(deploy.DeployError, "state changed"):
                runner.route(sync=True)
        self.assertEqual(other_progress, self.state()["in_progress"])
        self.assert_single_serving()
        self.assertEqual(1, len(self.reloads()))
        self.assertFalse(Path(self.cfg.history_file).exists())

    def test_cli_lock_conflict_refuses_sync_without_writing(self):
        with deploy.release_lock(self.cfg.lock_file):
            with mock.patch.object(deploy.Config, "load", return_value=self.cfg), \
                    mock.patch.object(deploy, "Ops", return_value=self.ops), \
                    mock.patch("sys.stderr", new=io.StringIO()) as errors:
                result = deploy.main(["--config", "fixture.json", "route", "--sync"])
        self.assertEqual(1, result)
        self.assertIn("another release", errors.getvalue())
        self.assert_route_unchanged()

    def test_cli_preview_never_acquires_mutating_release_lock(self):
        with deploy.release_lock(self.cfg.lock_file):
            with mock.patch.object(deploy.Config, "load", return_value=self.cfg), \
                    mock.patch.object(deploy, "Ops", return_value=self.ops), \
                    mock.patch("sys.stdout", new=io.StringIO()):
                result = deploy.main(["--config", "fixture.json", "route"])
        self.assertEqual(0, result)
        self.assert_route_unchanged()

    def test_cli_rereads_in_progress_after_acquiring_lock(self):
        @contextmanager
        def concurrent_release_finished_with_unresolved_state(_path):
            changed = copy.deepcopy(self.initial_state)
            changed["in_progress"] = {"phase": "interrupted", "fixture": "acquired-before-read"}
            deploy.save_state(self.cfg, changed)
            yield

        with mock.patch.object(deploy.Config, "load", return_value=self.cfg), \
                mock.patch.object(deploy, "Ops", return_value=self.ops), \
                mock.patch.object(deploy, "release_lock", concurrent_release_finished_with_unresolved_state), \
                mock.patch("sys.stderr", new=io.StringIO()):
            result = deploy.main(["--config", "fixture.json", "route", "--sync"])
        self.assertEqual(1, result)
        self.assertEqual("acquired-before-read", self.state()["in_progress"]["fixture"])
        self.assert_route_unchanged()


if __name__ == "__main__":
    unittest.main()
