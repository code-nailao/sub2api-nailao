"""Integration coverage for two-role releases and explicit legacy migration."""

import copy
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import deploy  # noqa: E402
import legacy_standby  # noqa: E402
from test_deploy import FakeOps, LEGACY, make_config  # noqa: E402


class SingleServingTopologyTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tmp = Path(temporary.name)
        self.cfg = make_config(self.tmp)
        self.ops = FakeOps(self.tmp)
        self.ops.upstream_file = self.cfg.upstream_file
        self.current = copy.deepcopy(LEGACY)
        for field in ("containers", "ports", "runtime_token_files"):
            self.current[field].pop("standby", None)
        for role, name in self.current["containers"].items():
            self.ops.add(name, self.current["ports"][role])
            self.ops.containers[name]["role"] = role
        upstream = deploy.render_upstreams(self.current["ports"]["serving"],
                                           self.current["ports"]["background"])
        self.ops.files[self.cfg.upstream_file] = upstream
        self.ops.loaded_upstreams = upstream
        deploy.save_state(self.cfg, {"current": self.current, "previous": None,
                                     "in_progress": None, "slots": {self.current["slot"]: self.current}})

    def state(self):
        return deploy.load_state(self.cfg)

    def runner(self):
        return deploy.Deployer(self.cfg, self.ops)

    def permanent_creates(self):
        return [command[command.index("--name") + 1] for command in self.ops.commands
                if command[:2] == ["docker", "create"]
                and "oneoff" not in command[command.index("--name") + 1]]

    def cli(self, *args):
        with (mock.patch.object(deploy.Config, "load", return_value=self.cfg),
              mock.patch.object(deploy, "Ops", return_value=self.ops),
              mock.patch("sys.stdout", new_callable=io.StringIO) as output,
              mock.patch("sys.stderr", new_callable=io.StringIO) as errors):
            result = deploy.main(["--config", "example-config.json", *args])
        return result, output.getvalue(), errors.getvalue()

    def add_old_standby(self):
        state = self.state()
        current = state["current"]
        current["containers"]["standby"] = "old-spare"
        current["ports"]["standby"] = 9428
        current["runtime_token_files"]["standby"] = "/legacy/s/runtime.token"
        state["slots"][current["slot"]] = copy.deepcopy(current)
        self.ops.add("old-spare", 9428)
        self.ops.containers["old-spare"]["role"] = "serving"
        deploy.save_state(self.cfg, state)
        return state

    def test_release_creates_only_serving_and_background_and_keeps_single_route(self):
        self.runner().deploy("example/new@sha256:2")
        current = self.state()["current"]
        self.assertEqual({"serving", "background"}, set(current["containers"]))
        self.assertEqual(set(current["containers"].values()), set(self.permanent_creates()))
        self.assertEqual(2, len(self.permanent_creates()))
        self.assertFalse(any("standby" in name for name in self.ops.containers))
        for _, view in legacy_standby.views(self.state()):
            self.assertEqual({"serving", "background"}, set(view["containers"]))
        text = self.ops.loaded_upstreams
        self.assertEqual(([current["ports"]["serving"]], current["ports"]["background"]),
                         deploy.loaded_upstream_ports(text))
        self.assertNotIn("backup", text)
        self.assertIn("max_fails=0", text)

    def test_manual_rollback_reuses_only_the_previous_two_roles(self):
        self.runner().deploy("example/new@sha256:2")
        self.ops.commands.clear()
        self.runner().rollback()
        self.assertEqual(self.current["slot"], self.state()["current"]["slot"])
        self.assertEqual([], self.permanent_creates())
        starts = [command[-1] for command in self.ops.commands if command[:2] == ["docker", "start"]]
        self.assertEqual(set(self.current["containers"].values()), set(starts))
        self.assertEqual(2, len(starts))
        self.assertEqual(([self.current["ports"]["serving"]], self.current["ports"]["background"]),
                         deploy.loaded_upstream_ports(self.ops.loaded_upstreams))

    def test_guard_rollback_keeps_previous_serving_without_creating_a_standby(self):
        self.ops.public_status_after_reload = 503
        with self.assertRaises(deploy.DeployError):
            self.runner().deploy("example/new@sha256:2")
        self.assertEqual(self.current["slot"], self.state()["current"]["slot"])
        self.assertTrue(self.ops.containers[self.current["containers"]["serving"]]["State"]["Running"])
        self.assertTrue(self.ops.containers[self.current["containers"]["background"]]["State"]["Running"])
        self.assertEqual(2, len(self.permanent_creates()))
        self.assertNotIn("backup", self.ops.loaded_upstreams)
        self.assertFalse(any("standby" in " ".join(command) for command in self.ops.commands))

    def test_unmigrated_state_refuses_all_release_mutations_without_side_effects(self):
        self.add_old_standby()
        before = Path(self.cfg.state_file).read_bytes()
        containers = copy.deepcopy(self.ops.containers)
        for action in ("deploy", "rollback", "resume", "abort"):
            with self.subTest(action=action):
                arguments = ["example/new@sha256:2"] if action == "deploy" else []
                with self.assertRaisesRegex(deploy.DeployError, "migrate-state"):
                    getattr(self.runner(), action)(*arguments)
                self.assertEqual([], self.ops.commands)
                self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
                self.assertEqual(containers, self.ops.containers)

    def test_old_held_state_remains_fully_visible_and_read_only(self):
        state = self.add_old_standby()
        target = copy.deepcopy(state["current"])
        target["slot"] = "a"
        target["containers"] = {"serving": "held-serving", "standby": "held-spare", "background": "held-bg"}
        target["ports"] = {"serving": 9401, "standby": 9402, "background": 9403}
        identities = {}
        for role in ("serving", "standby"):
            name = target["containers"][role]
            self.ops.add(name, target["ports"][role])
            self.ops.containers[name].update(role="serving", Image="sha256:held")
            identities[role] = self.ops.containers[name]["Id"]
        state["in_progress"] = {"phase": "held", "held_at": deploy.now(), "target": target,
                                "current": state["current"], "containers": identities,
                                "image_id": "sha256:held"}
        deploy.save_state(self.cfg, state)
        before = Path(self.cfg.state_file).read_bytes()
        report = deploy.status(self.cfg, self.ops)
        self.assertTrue(report["migration_required"])
        self.assertEqual({"serving", "standby"}, set(report["in_progress"]["live_containers"]))
        self.assertEqual(identities["standby"], report["in_progress"]["containers"]["standby"]["id"])
        deploy.watch_once(self.cfg, self.ops, {})
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())
        for action in ("resume", "abort"):
            with self.assertRaisesRegex(deploy.DeployError, "migrate-state"):
                getattr(self.runner(), action)()
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())

    def test_pending_legacy_retirement_does_not_roll_back_or_block_new_release(self):
        state = self.state()
        inventory = [{"container_id": "recorded-legacy-id", "name": "recorded-legacy",
                      "phase": "draining", "last_error": "waiting for a long request"}]
        state["legacy_standby"] = inventory
        deploy.save_state(self.cfg, state)
        self.runner().deploy("example/new@sha256:2")
        self.assertEqual("a", self.state()["current"]["slot"])
        self.assertIsNone(self.state()["in_progress"])
        self.assertEqual(inventory, self.state()["legacy_standby"])
        before = Path(self.cfg.state_file).read_bytes()
        report = deploy.status(self.cfg, self.ops)
        self.assertFalse(report["migration_required"])
        self.assertEqual(inventory, report["legacy_standby"])
        alerts = deploy.watch_once(self.cfg, self.ops, {})
        self.assertIn(["legacy_retirement_incomplete"], [alert["alert"] for alert in alerts])
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())

    def test_new_commands_refuse_a_concurrent_release_before_invoking_handlers(self):
        with (mock.patch.object(legacy_standby, "migrate_state") as migrate,
              mock.patch.object(legacy_standby, "retire_legacy") as retire,
              deploy.release_lock(self.cfg.lock_file)):
            for arguments in (("migrate-state",), ("retire-legacy", "--container-id", "example-id")):
                with self.subTest(arguments=arguments):
                    result, _, errors = self.cli(*arguments)
                    self.assertEqual(1, result)
                    self.assertIn("another release", errors)
            migrate.assert_not_called()
            retire.assert_not_called()

    def test_status_during_release_is_read_only_and_does_not_need_the_exclusive_lock(self):
        self.add_old_standby()
        before = Path(self.cfg.state_file).read_bytes()
        with deploy.release_lock(self.cfg.lock_file):
            result, output, errors = self.cli("status")
        self.assertEqual((0, ""), (result, errors))
        self.assertTrue(json.loads(output)["migration_required"])
        self.assertEqual(before, Path(self.cfg.state_file).read_bytes())

    def test_migration_and_explicit_removal_handlers_run_under_the_release_lock(self):
        calls = []

        def handler(runner, *args, **kwargs):
            self.assertIs(self.cfg, runner.cfg)
            with self.assertRaises(deploy.DeployError), deploy.release_lock(self.cfg.lock_file):
                self.fail("the CLI released its lock before invoking the mutation")
            calls.append((args, kwargs))

        with (mock.patch.object(legacy_standby, "migrate_state", side_effect=handler),
              mock.patch.object(legacy_standby, "retire_legacy", side_effect=handler)):
            self.assertEqual(0, self.cli("migrate-state")[0])
            self.assertEqual(0, self.cli("retire-legacy", "--container-id", "example-id", "--remove",
                                         "--evidence-file", "private-evidence.json", "--timeout", "20")[0])
        self.assertEqual([((), {}), (("example-id",), {
            "evidence_file": "private-evidence.json", "remove": True, "timeout": 20})], calls)

    def test_old_config_ports_are_tolerated_but_never_create_a_standby_target(self):
        self.cfg.slots["a"]["standby"] = 9402
        self.cfg.slots["b"]["standby"] = 9412
        self.cfg.validate()
        for slot in ("a", "b"):
            view = self.cfg.slot_view(slot)
            self.assertEqual({"serving", "background"}, set(view["containers"]))
            self.assertEqual({"serving", "background"}, set(view["ports"]))

    def test_new_cli_help_exposes_explicit_migration_and_opt_in_removal(self):
        for arguments, expected in ((("--help",), ("migrate-state", "retire-legacy")),
                                    (("retire-legacy", "--help"), ("--container-id", "--remove", "--evidence-file"))):
            with self.subTest(arguments=arguments), mock.patch("sys.stdout", new_callable=io.StringIO) as output:
                with self.assertRaises(SystemExit) as exited:
                    deploy.main(list(arguments))
                self.assertEqual(0, exited.exception.code)
                for value in expected:
                    self.assertIn(value, output.getvalue())

    def test_adopt_cli_does_not_require_a_standby(self):
        work = str(self.tmp / "adopt")
        with mock.patch.object(deploy, "adopt") as adopt:
            result, _, errors = self.cli("adopt", "--serving", "example-serving", "--background", "example-bg",
                                         "--work-dir", work, "--public-health-url", "https://example.com/health")
        self.assertEqual((0, ""), (result, errors))
        adopt.assert_called_once_with("example-config.json", self.ops, "example-serving", None,
                                      "example-bg", work, "https://example.com/health")


if __name__ == "__main__":
    unittest.main()
