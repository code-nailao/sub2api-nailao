"""Exercise Main preparation recovery using a persistent state file and synthetic Docker."""

import copy
import subprocess
import unittest
from unittest import mock

import deploy
import preparation
import test_deploy


class HardInterrupt(BaseException):
    """Exit the driver before its command receipt or error handler runs."""


class PreparationRecoveryTest(unittest.TestCase):
    def setUp(self):
        self.fixture = test_deploy.HoldTest()
        self.fixture.setUp()
        self.addCleanup(self.fixture.doCleanups)
        self.cfg, self.ops = self.fixture.cfg, self.fixture.ops
        self.state, self.cli = self.fixture.state, self.fixture.cli

    def interrupt(self, step, command, stage, *, after=True, hold=False, resume=False):
        run = self.ops.run

        def cut(args, **kwargs):
            progress = self.state().get("in_progress") or {}
            if progress.get("phase") == "preparing" and progress.get("step") == step and args[:2] == command:
                operation = progress["operations"][step]
                self.assertEqual(stage, operation["stage"])
                if args[1] == "create":
                    self.assertEqual(operation["container"], args[args.index("--name") + 1])
                    self.assertIn(f"{preparation.OP_LABEL}={operation['nonce']}", args)
                    self.assertIn(progress["image_id"], args)
                else:
                    self.assertEqual(operation["container_id"], args[-1])
                if after:
                    run(args, **kwargs)
                raise HardInterrupt
            return run(args, **kwargs)

        with (mock.patch.object(self.ops, "run", side_effect=cut), self.assertRaises(HardInterrupt)):
            if resume:
                self.cli("resume")
            else:
                flags = ["--hold-before-switch"] if hold else []
                self.cli("main", self.ops.image, *flags)
        progress = self.state()["in_progress"]
        self.assertEqual("preparing", progress["phase"])
        self.assertEqual(test_deploy.LEGACY, self.state()["current"])
        self.assertEqual(self.fixture.upstream, self.ops.files[self.cfg.upstream_file])
        self.assertTrue(self.ops.containers["old-bg"]["State"]["Running"])
        self.assertFalse(self.ops.switched)
        self.assertEqual([], [cmd for cmd in self.ops.mutations if cmd[:2] == ["docker", "kill"]])
        return progress["operations"][step]

    def assert_refuses(self, action, message):
        state = self.state()
        mutations = self.ops.mutations.copy()
        status, error = self.cli(action)
        self.assertEqual(1, status, error)
        self.assertIn(message, error)
        self.assertEqual(state, self.state())
        self.assertEqual(mutations, self.ops.mutations)

    def test_create_accepted_without_receipt_reuses_matching_container_and_image(self):
        old_image = self.ops.tag_image_id
        op = self.interrupt("list migrations", ["docker", "create"], "creating", hold=True)
        self.assertEqual("created", self.ops.containers[op["container"]]["State"]["Status"])
        self.ops.tag_image_id = "sha256:" + "b" * 64
        self.assertEqual((0, ""), self.cli("resume"))
        progress = self.state()["in_progress"]
        self.assertEqual("held", progress["phase"])
        self.assertEqual(old_image, progress["image_id"])
        self.assertNotIn(op["container"], self.ops.containers)
        self.assertEqual(1, self.ops.oneoffs.count(["-list-pending-migrations"]))
        self.assertEqual(1, sum(cmd[:2] == ["docker", "create"] and op["container"] in cmd
                                for cmd in self.ops.mutations))
        self.assertTrue(self.ops.containers["old-bg"]["State"]["Running"])

    def test_unconfirmed_creation_keeps_intent_even_after_repeated_review(self):
        op = self.interrupt("list migrations", ["docker", "create"], "creating", after=False)
        self.assertNotIn(op["container"], self.ops.containers)
        for _ in range(2):
            self.assert_refuses("resume", "outcome is unknown")
            self.assert_refuses("abort", "no confirmed stopped one-off")
        report = deploy.status(self.cfg, self.ops)
        self.assertEqual("preparing", report["in_progress"]["phase"])
        self.assertIn("Preparation interrupted", report["in_progress"]["warning"])
        self.assertTrue(any(alert["alert"] == ["release_incomplete"] and alert["phase"] == "preparing"
                            for alert in deploy.watch_once(self.cfg, self.ops, {})))

    def test_exit_without_attach_receipt_verifies_migration_and_never_replays_it(self):
        op = self.interrupt("apply migrations", ["docker", "start"], "starting")
        self.assertTrue(self.ops.migrated)
        self.assertEqual("exited", self.ops.containers[op["container"]]["State"]["Status"])
        interrupted = deploy.status(self.cfg, self.ops)["stage_timing"]
        self.assertEqual("interrupted", interrupted["status"])
        migration_stage = interrupted["stages"][-1]
        self.assertEqual("migrate", migration_stage["stage"])
        self.assertEqual("interrupted", migration_stage["status"])
        self.assertIsNone(migration_stage["seconds"])
        self.assertEqual((0, ""), self.cli("resume"))
        self.assertEqual(1, self.ops.oneoffs.count(["-migrate-only", "001_add.sql"]))
        self.assertEqual(1, self.ops.oneoffs.count(["-check-migration-admission", "001_add.sql"]))
        self.assertEqual(2, self.ops.oneoffs.count(["-check-startup"]))
        self.assertIsNone(self.state()["in_progress"])
        timing = deploy.status(self.cfg, self.ops)["stage_timing"]
        stages = {stage["stage"]: stage for stage in timing["stages"]}
        self.assertEqual("resume", timing["action"])
        for name in ("verify interrupted preparation", "verify prior migration", "verify recovered assets"):
            self.assertEqual("completed", stages[name]["status"])
            self.assertIsNotNone(stages[name]["seconds"])
        for name in ("migration admission", "migrate"):
            self.assertEqual("skipped", stages[name]["status"])
            self.assertIsNone(stages[name]["seconds"])

    def test_resumed_migrator_requires_fresh_admission_before_start(self):
        op = self.interrupt("apply migrations", ["docker", "create"], "creating")
        admission = ["-check-migration-admission", "001_add.sql"]
        self.assertEqual(1, self.ops.oneoffs.count(admission))
        self.ops.migration_admission_receipt = f"{deploy.MIGRATION_ADMISSION_PREFIX} blocked old snapshot\n"

        code, error = self.cli("resume")
        self.assertEqual(1, code)
        self.assertIn("blocked: a long transaction", error)
        self.assertEqual(2, self.ops.oneoffs.count(admission))
        self.assertEqual("created", self.ops.containers[op["container"]]["State"]["Status"])
        self.assertNotIn(["-migrate-only", "001_add.sql"], self.ops.oneoffs)
        self.assertFalse(self.ops.switched)
        timing = deploy.status(self.cfg, self.ops)["stage_timing"]
        stages = {stage["stage"]: stage["status"] for stage in timing["stages"]}
        self.assertEqual("failed", timing["status"])
        self.assertEqual("failed", stages["migration admission"])
        self.assertNotIn("migrate", stages)

        self.ops.migration_admission_receipt = f"{deploy.MIGRATION_ADMISSION_PREFIX} ready\n"
        self.assertEqual((0, ""), self.cli("resume"))
        self.assertEqual(3, self.ops.oneoffs.count(admission))
        self.assertEqual(1, self.ops.oneoffs.count(["-migrate-only", "001_add.sql"]))

    def test_admission_exit_before_client_receipt_does_not_reuse_stale_ready(self):
        op = self.interrupt("migration admission", ["docker", "start"], "starting")
        self.assertEqual("exited", self.ops.containers[op["container"]]["State"]["Status"])
        self.ops.migration_admission_receipt = f"{deploy.MIGRATION_ADMISSION_PREFIX} blocked relation locks\n"
        code, error = self.cli("resume")
        self.assertEqual(1, code)
        self.assertIn("blocked: competing relation locks", error)
        self.assertEqual(2, self.ops.oneoffs.count(["-check-migration-admission", "001_add.sql"]))
        self.assertNotIn(op["container"], self.ops.containers)
        self.assertNotIn(["-migrate-only", "001_add.sql"], self.ops.oneoffs)

    def test_ledger_rejection_keeps_preparation_before_slot_use(self):
        self.interrupt("apply migrations", ["docker", "start"], "starting")
        self.ops.check_fails = True
        status, error = self.cli("resume")
        self.assertEqual(1, status)
        self.assertIn("check serving: one-off exited", error)
        progress = self.state()["in_progress"]
        self.assertEqual("done", progress["operations"]["apply migrations"]["stage"])
        self.assertEqual("starting", progress["operations"]["check serving"]["stage"])
        self.assertEqual(1, self.ops.oneoffs.count(["-migrate-only", "001_add.sql"]))
        self.assertEqual(test_deploy.LEGACY, self.state()["current"])
        self.assertFalse(self.ops.switched)

    def test_command_still_running_or_never_confirmed_started_is_not_replayed(self):
        op = self.interrupt("apply migrations", ["docker", "start"], "starting", after=False)
        self.assert_refuses("resume", "execution outcome is unknown")
        self.assert_refuses("abort", "execution outcome is unknown")
        self.ops.containers[op["container"]]["State"].update(Running=True, Status="running", StartedAt="fixture-start")
        self.assert_refuses("resume", "execution outcome is unknown")
        self.assert_refuses("abort", "no confirmed stopped one-off")
        self.assertNotIn(["-migrate-only", "001_add.sql"], self.ops.oneoffs)

    def test_partial_migration_failure_is_retained_for_ledger_review(self):
        op = self.interrupt("apply migrations", ["docker", "start"], "starting")
        self.ops.containers[op["container"]]["State"]["ExitCode"] = 1
        self.assert_refuses("resume", "did not complete successfully")
        self.assert_refuses("abort", "needs ledger review")
        self.assertIn(op["container"], self.ops.containers)

    def test_migration_receipt_survives_removal_before_client_returns(self):
        op = self.interrupt("apply migrations", ["docker", "rm"], "cleanup")
        self.assertNotIn(op["container"], self.ops.containers)
        self.assertEqual((0, ""), self.cli("resume"))
        self.assertEqual(1, self.ops.oneoffs.count(["-migrate-only", "001_add.sql"]))
        self.assertIsNone(self.state()["in_progress"])

    def test_revalidates_public_assets_and_ledgers_from_prior_process(self):
        op = self.interrupt("export assets", ["docker", "rm"], "cleanup")
        self.assertEqual(3, op["assets"]["asset_count"])
        self.assertNotIn(op["container"], self.ops.containers)
        with mock.patch.object(self.ops, "publish_assets", return_value="f" * 64):
            status, error = self.cli("resume")
        self.assertEqual(1, status)
        self.assertIn("public assets changed", error)
        self.assertTrue(self.ops.containers["old-bg"]["State"]["Running"])
        timing = deploy.status(self.cfg, self.ops)["stage_timing"]
        self.assertEqual("failed", timing["status"])
        self.assertEqual(("verify recovered assets", "failed"),
                         (timing["stages"][-1]["stage"], timing["stages"][-1]["status"]))
        self.assertEqual(1, self.ops.oneoffs.count(["-export-web-assets", "/export"]))
        self.assertEqual((0, ""), self.cli("resume"))
        self.assertEqual(1, self.ops.oneoffs.count(["-export-web-assets", "/export"]))
        self.assertEqual(1, self.ops.oneoffs.count(["-migrate-only", "001_add.sql"]))
        self.assertGreaterEqual(self.ops.oneoffs.count(["-check-startup"]), 4)

    def test_export_without_digest_blocks_resume_and_can_be_discarded_after_exit(self):
        op = self.interrupt("export assets", ["docker", "start"], "starting")
        self.assert_refuses("resume", "without a saved asset receipt")
        self.assertEqual((0, ""), self.cli("abort"))
        self.assertIsNone(self.state()["in_progress"])
        self.assertNotIn(op["container"], self.ops.containers)
        self.assertEqual(1, self.ops.oneoffs.count(["-export-web-assets", "/export"]))
        self.assertTrue(self.ops.containers["old-serving"]["State"]["Running"])

    def test_revalidates_route_current_generation_target_slot_and_lock(self):
        op = self.interrupt("list migrations", ["docker", "create"], "creating")
        for field, value, error in (
            ("route", self.fixture.upstream + "\n# different\n", "upstream file changed"),
            ("old", "another-process", "current container generation changed"),
            ("target", "new-candidate", "target slot changed"),
            ("ready", False, "background lock could not be confirmed"),
            ("identity", "f" * 64, "one-off container identity changed"),
        ):
            with self.subTest(field=field):
                files, containers = self.ops.files.copy(), copy.deepcopy(self.ops.containers)
                if field == "route":
                    self.ops.files[self.cfg.upstream_file] = value
                elif field == "old":
                    self.ops.containers["old-bg"]["State"]["StartedAt"] = value
                elif field == "target":
                    self.ops.add(self.cfg.container("a", "serving"), self.cfg.slots["a"]["serving"], running=False)
                elif field == "ready":
                    self.ops.unready_ports.add(test_deploy.LEGACY["ports"]["background"])
                else:
                    self.ops.containers[op["container"]]["Config"]["Labels"][preparation.OP_LABEL] = value
                self.assert_refuses("resume", error)
                self.assert_refuses("abort", error)
                self.ops.files, self.ops.containers = files, containers
                self.ops.unready_ports.clear()
        with deploy.release_lock(self.cfg.lock_file):
            for action in ("resume", "abort"):
                self.assert_refuses(action, "another release holds")

    def test_name_disappearance_does_not_confirm_one_off_removal(self):
        op = self.interrupt("apply migrations", ["docker", "rm"], "cleanup", after=False)
        info = self.ops.containers.pop(op["container"])
        info["Name"] = "/renamed-fixture"
        self.ops.containers["renamed-fixture"] = info
        self.assertEqual(op["container_id"], info["Id"])
        self.assert_refuses("resume", "exact container ID still exists")
        self.assert_refuses("abort", "exact container ID still exists")
        self.assertIn("renamed-fixture", self.ops.containers)
        self.assertEqual(1, self.ops.oneoffs.count(["-migrate-only", "001_add.sql"]))

    def test_resumed_serving_create_receipt_cannot_start_a_same_name_replacement(self):
        self.interrupt("export assets", ["docker", "rm"], "cleanup")
        create = deploy.Deployer.create
        candidate = self.cfg.slot_view("a")

        def replace(runner, target, role, **kwargs):
            receipt = create(runner, target, role, **kwargs)
            if role == "serving":
                self.ops.add(candidate["containers"][role], candidate["ports"][role], running=False)
            return receipt

        self.ops.mutations.clear()
        with mock.patch.object(deploy.Deployer, "create", new=replace):
            code, error = self.cli("resume")
        self.assertEqual(1, code)
        self.assertIn("resumed serving identity changed", error)
        name = candidate["containers"]["serving"]
        replacement = self.ops.containers[name]
        self.assertFalse(replacement["State"]["Running"])
        self.assertFalse(any(cmd[:2] in (["docker", "start"], ["docker", "rm"])
                             and cmd[-1] in (name, replacement["Id"]) for cmd in self.ops.mutations))
        self.assertEqual("failed", self.state()["in_progress"]["phase"])

    def test_resumed_serving_replacement_while_waiting_is_kept_for_review(self):
        self.interrupt("export assets", ["docker", "rm"], "cleanup")
        candidate = self.cfg.slot_view("a")
        name = candidate["containers"]["serving"]
        attempted = []

        def replaced(runner, port, token, role, timeout, *, container, **options):
            self.assertEqual("serving", role)
            self.assertEqual(self.ops.containers[name]["Id"], container)
            self.assertIn(["docker", "start", container], self.ops.mutations)
            attempted.append(container)
            self.ops.add(name, candidate["ports"]["serving"], running=False)
            raise deploy.DeployError("fixture readiness failure")

        self.ops.mutations.clear()
        with mock.patch.object(deploy.Deployer, "wait_ready", new=replaced):
            code, error = self.cli("resume")
        self.assertEqual(1, code)
        self.assertTrue(attempted)
        self.assertIn("resumed serving identity changed", error)
        replacement = self.ops.containers[name]
        self.assertFalse(replacement["State"]["Running"])
        self.assertFalse(any(cmd[:2] == ["docker", "rm"] and cmd[-1] in (name, replacement["Id"])
                             for cmd in self.ops.mutations))
        self.assertEqual("failed", self.state()["in_progress"]["phase"])

    def fail_after_resumed_serving_started(self, *, removed):
        self.interrupt("export assets", ["docker", "rm"], "cleanup")
        name = self.cfg.slot_view("a")["containers"]["serving"]
        run = self.ops.run
        failed_cleanup = []

        def fail_readiness(*args, **kwargs):
            raise deploy.DeployError("fixture readiness failure")

        def failed_remove(args, **kwargs):
            info = self.ops.containers.get(name)
            if info and args == ["docker", "rm", "-f", info["Id"]]:
                failed_cleanup.append(info["Id"])
                if removed:
                    run(args, **kwargs)
                return subprocess.CompletedProcess(args, 1, "", "")
            return run(args, **kwargs)

        with (mock.patch.object(deploy.Deployer, "wait_ready", new=fail_readiness),
              mock.patch.object(self.ops, "run", side_effect=failed_remove)):
            result, error = self.cli("resume")
        self.assertEqual(1, result)
        self.assertIn("fixture readiness failure", error)
        self.assertEqual(1, len(failed_cleanup))
        self.assertEqual(test_deploy.LEGACY, self.state()["current"])
        return name, error

    def test_failed_resumed_serving_removal_preserves_failure_record(self):
        name, error = self.fail_after_resumed_serving_started(removed=False)
        self.assertIn("could not confirm removal of resumed serving", error)
        self.assertTrue(self.ops.containers[name]["State"]["Running"])
        self.assertEqual("failed", self.state()["in_progress"]["phase"])

    def test_resumed_cleanup_accepts_lost_reply_only_after_exact_id_is_absent(self):
        name, _ = self.fail_after_resumed_serving_started(removed=True)
        self.assertNotIn(name, self.ops.containers)
        self.assertIsNone(self.state()["in_progress"])

    def startup_check_is_refreshed_after_interruption(self, command, stage):
        self.interrupt("check background", command, stage)
        refresh = preparation.Preparation.refresh_check
        roles = []

        def fail_background(instance, image, role):
            roles.append(role)
            if role == "background":
                raise deploy.DeployError("fresh background dependencies unavailable")
            return refresh(instance, image, role)

        with mock.patch.object(preparation.Preparation, "refresh_check", new=fail_background):
            code, error = self.cli("resume")
        self.assertEqual(1, code)
        self.assertIn("fresh background dependencies unavailable", error)
        self.assertEqual(["serving", "background"], roles)
        self.assertEqual("preparing", self.state()["in_progress"]["phase"])
        self.assertFalse(self.ops.switched)

    def test_rechecks_background_dependencies_after_exit_without_attach_receipt(self):
        self.startup_check_is_refreshed_after_interruption(["docker", "start"], "starting")

    def test_rechecks_background_dependencies_after_exit_before_cleanup_receipt(self):
        self.startup_check_is_refreshed_after_interruption(["docker", "rm"], "cleanup")

    def interrupt_recheck(self, role, operation):
        self.interrupt("export assets", ["docker", "rm"], "cleanup")
        stage = "starting" if operation == "start" else "cleanup"
        return self.interrupt(f"verify {role} startup", ["docker", operation], stage, resume=True)

    def test_repeated_resume_rechecks_current_background_after_lost_start_receipt(self):
        previous = self.interrupt_recheck("background", "start")
        run = self.ops.run

        def unavailable(args, **kwargs):
            step = (self.state().get("in_progress") or {}).get("step")
            if args[:3] == ["docker", "start", "--attach"] and step == "verify background startup":
                self.assertNotEqual(previous["container_id"], args[-1])
                with mock.patch.object(self.ops, "check_fails", True):
                    return run(args, **kwargs)
            return run(args, **kwargs)

        with mock.patch.object(self.ops, "run", side_effect=unavailable):
            code, error = self.cli("resume")
        self.assertEqual(1, code)
        self.assertIn("verify background startup", error)
        self.assertFalse(self.ops.switched)
        self.assertTrue(self.ops.containers["old-bg"]["State"]["Running"])
        self.assertEqual("preparing", self.state()["in_progress"]["phase"])

    def test_repeated_resume_checks_both_roles_after_lost_cleanup_receipt(self):
        self.interrupt_recheck("serving", "rm")
        checks = self.ops.oneoffs.count(["-check-startup"])
        self.assertEqual((0, ""), self.cli("resume"))
        self.assertEqual(checks + 2, self.ops.oneoffs.count(["-check-startup"]))
        self.assertEqual(1, self.ops.oneoffs.count(["-migrate-only", "001_add.sql"]))
        self.assertEqual(1, self.ops.oneoffs.count(["-export-web-assets", "/export"]))
        self.assertIsNone(self.state()["in_progress"])

    def test_refused_resumed_slot_removal_does_not_force_remove_by_name(self):
        old_slot = self.cfg.slot_view("a")
        candidate = old_slot["containers"]["serving"]
        self.ops.add(candidate, old_slot["ports"]["serving"], running=False)
        cid = self.ops.containers[candidate]["Id"]
        self.interrupt("export assets", ["docker", "rm"], "cleanup")
        run = self.ops.run

        def refuse(args, **kwargs):
            if args == ["docker", "rm", cid]:
                self.ops.containers[candidate]["State"].update(Running=True, Status="running", StartedAt="changed")
                raise deploy.DeployError("fixture daemon refuses removal")
            return run(args, **kwargs)

        with mock.patch.object(self.ops, "run", side_effect=refuse):
            result, error = self.cli("resume")
        self.assertEqual(1, result)
        self.assertIn("could not confirm removal of the recorded target serving", error)
        self.assertTrue(self.ops.containers[candidate]["State"]["Running"])
        self.assertNotIn(["docker", "rm", "-f", candidate], self.ops.commands)
        self.assertEqual("failed", self.state()["in_progress"]["phase"])
        self.assertTrue(self.ops.containers["old-bg"]["State"]["Running"])

    def test_interrupted_new_preparation_cannot_proceed_with_unconfirmed_reload(self):
        self.interrupt("list migrations", ["docker", "create"], "creating")
        state = self.state()
        state["serving_last_reload"] = {"reload_confirmed": False}
        deploy.save_state(self.cfg, state)
        self.assert_refuses("resume", "managed route reload is not confirmed")
        self.assert_refuses("abort", "managed route reload is not confirmed")
        self.assertFalse(self.ops.switched)

    def test_abort_can_resume_exact_cleanup_after_lost_remove_receipt(self):
        op = self.interrupt("list migrations", ["docker", "create"], "creating")
        run = self.ops.run

        def cut(args, **kwargs):
            result = run(args, **kwargs)
            if args[:2] == ["docker", "rm"]:
                self.assertEqual("discarding", self.state()["in_progress"]["operations"]["list migrations"]["stage"])
                raise HardInterrupt
            return result

        with (mock.patch.object(self.ops, "run", side_effect=cut), self.assertRaises(HardInterrupt)):
            self.cli("abort")
        self.assertNotIn(op["container"], self.ops.containers)
        self.assert_refuses("resume", "preparation cleanup is incomplete")
        self.assertEqual((0, ""), self.cli("abort"))
        self.assertIsNone(self.state()["in_progress"])
        self.assertEqual([], self.ops.oneoffs)


if __name__ == "__main__":
    unittest.main()
