"""Release timing tracks observed boundaries without driving recovery."""
import datetime as dt
import json
import stat
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import mock

import deploy
import test_deploy


class ReleaseStageTimingTest(unittest.TestCase):
    def setUp(self):
        tmp = Path(self.enterContext(TemporaryDirectory()))
        self.tmp = tmp
        self.cfg = test_deploy.make_config(tmp)
        self.current = test_deploy.LEGACY
        self.path = deploy.timing_path(self.cfg)
        self.set_up_runner(test_deploy.FakeOps)

    def set_up_runner(self, ops_cls):
        self.ops = ops_cls(self.tmp)
        self.ops.upstream_file = self.cfg.upstream_file
        for role, name in self.current["containers"].items():
            self.ops.add(name, self.current["ports"][role])
            self.ops.containers[name]["role"] = role
        self.ops.files[self.cfg.upstream_file] = self.ops.loaded_upstreams = deploy.render_upstreams(
            self.current["ports"]["serving"], self.current["ports"]["background"])
        for path in self.cfg.env_files.values():
            self.ops.files[path] = "SETTING=placeholder\n"
        deploy.save_state(self.cfg, {"current": self.current, "previous": None, "in_progress": None})
        self.runner = deploy.Deployer(self.cfg, self.ops)

    def run_release(self, **options):
        with deploy.release_lock(self.cfg.lock_file):
            self.runner.deploy(getattr(self.ops, "image", "fixture-image"), **options)

    def history(self):
        return [json.loads(line) for line in Path(self.cfg.history_file).read_text().splitlines()]

    def test_live_stages_and_final_history_use_the_monotonic_clock(self):
        self.ops.pending = ""
        self.ops.drain_seconds[self.current["containers"]["background"]] = 3
        check = self.runner.one_off
        observed = {}

        def startup(image, role, command, *args, **kwargs):
            if command == ["-check-startup"]:
                observed.update(deploy.status(self.cfg, self.ops))
            return check(image, role, command, *args, **kwargs)

        # UTC can jump backwards during a release. Durations must still
        # reflect only the fake monotonic clock and never become negative.
        wall = dt.datetime(2031, 1, 1, tzinfo=dt.timezone.utc)

        def reverse_wall():
            nonlocal wall
            wall -= dt.timedelta(seconds=1)
            return wall.isoformat()

        with (mock.patch.object(deploy, "now", side_effect=reverse_wall),
              mock.patch.object(deploy, "release_process_generation", return_value="fixture-generation"),
              mock.patch.object(self.runner, "one_off", side_effect=startup)):
            self.run_release()
        live = observed["stage_timing"]
        self.assertEqual("startup check", live["active_stage"])
        self.assertEqual("running", live["status"])
        self.assertIsNone(live["stages"][-1]["seconds"])
        self.assertNotIn("owner", live)
        self.assertEqual(0o600, stat.S_IMODE(self.path.stat().st_mode))

        state = deploy.status(self.cfg, self.ops)
        self.assertIsNone(state["in_progress"])
        timing = state["stage_timing"]
        self.assertEqual("completed", timing["status"])
        self.assertIsNone(timing["active_stage"])
        self.assertEqual(timing["stages"], self.history()[0]["stage_timing"])
        stages = {item["stage"]: item for item in timing["stages"]}
        self.assertEqual("skipped", stages["migrate"]["status"])
        self.assertIsNone(stages["migrate"]["seconds"])
        drain = stages["drain old background"]
        self.assertGreaterEqual(drain["seconds"], 3)
        self.assertLess(drain["finished_at"], drain["started_at"])
        for name in ("startup check", "export assets", "verify assets", "wait for serving readiness",
                     "start background and wait for readiness", "guard", "verify final route"):
            self.assertEqual("completed", stages[name]["status"])

    def test_guard_failure_records_watch_and_recovery_separately(self):
        self.ops.memory_after_switch = 20 * deploy.GIB
        serving_before = self.ops.loaded_upstreams
        hand_back = self.runner.hand_back

        def wait_before_hand_back(*args, **kwargs):
            self.ops.sleep(7)
            return hand_back(*args, **kwargs)

        with mock.patch.object(self.runner, "hand_back", side_effect=wait_before_hand_back):
            with self.assertRaisesRegex(deploy.DeployError, "guard failed"):
                self.run_release()

        timing = deploy.status(self.cfg, self.ops)["stage_timing"]
        self.assertEqual("failed", timing["status"])
        self.assertEqual("failed", self.history()[0]["result"])
        self.assertEqual(serving_before, self.ops.loaded_upstreams)
        stages = {item["stage"]: item for item in self.history()[0]["stage_timing"]}
        self.assertEqual("failed", stages["guard"]["status"])
        self.assertEqual("completed", stages["guard rollback"]["status"])
        self.assertLess(stages["guard"]["seconds"], 7)
        self.assertGreaterEqual(stages["guard rollback"]["seconds"], 7)
        self.assertEqual("completed", stages["verify restored route"]["status"])
        self.assertNotIn("verify final route", stages)

    def test_interrupted_stage_keeps_unknown_duration_and_does_not_run_later_work(self):
        with mock.patch.object(self.runner, "export_assets", side_effect=KeyboardInterrupt):
            with self.assertRaises(KeyboardInterrupt):
                self.run_release()

        timing = deploy.status(self.cfg, self.ops)["stage_timing"]
        self.assertEqual("interrupted", timing["status"])
        result = self.history()[0]
        self.assertEqual("interrupted", result["result"])
        self.assertEqual(timing["stages"], result["stage_timing"])
        self.assertEqual(("export assets", "interrupted", None),
                         tuple(result["stage_timing"][-1][k] for k in ("stage", "status", "seconds")))
        self.assertEqual(self.current, deploy.load_state(self.cfg)["current"])

    def test_dead_writer_or_another_generation_never_fabricates_an_end_time(self):
        with mock.patch.object(deploy, "release_process_generation", return_value="original"):
            with deploy.release_lock(self.cfg.lock_file):
                timing = deploy.ReleaseStageTiming(self.cfg, "deploy", self.ops.log)
                timing.begin("startup check", 0.0)
                before = self.path.read_bytes()
                # The lock itself can belong to another operation after the
                # original process has died and its PID has been reused.
                with mock.patch.object(deploy, "release_process_generation", return_value="different"):
                    report = deploy.status(self.cfg, self.ops)["stage_timing"]
                    self.assertEqual("interrupted", report["status"])

        report = deploy.status(self.cfg, self.ops)["stage_timing"]
        self.assertEqual("interrupted", report["status"])
        self.assertEqual("interrupted", report["stages"][0]["status"])
        self.assertIsNone(report["stages"][0]["seconds"])
        self.assertIsNone(report["stages"][0]["finished_at"])
        self.assertNotIn("owner", report)
        self.assertEqual(before, self.path.read_bytes())

    def test_resume_uses_only_the_new_attempt_and_dry_run_preserves_timing(self):
        self.set_up_runner(test_deploy.HoldOps)
        self.run_release(hold_before_switch=True)
        saved = self.path.read_bytes()
        before = deploy.load_state(self.cfg)
        self.ops.dry_run = True
        self.runner.resume()
        self.assertEqual(saved, self.path.read_bytes())
        self.assertEqual(before, deploy.load_state(self.cfg))
        self.ops.dry_run = False

        # A pause is much longer than any release stage in this fixture.
        self.ops.clock += 100_000
        with deploy.release_lock(self.cfg.lock_file):
            self.runner.resume()
        held, resumed = self.history()
        self.assertEqual(("held", "ok"), (held["result"], resumed["result"]))
        self.assertIn("startup check", {s["stage"] for s in held["stage_timing"]})
        self.assertNotIn("startup check", {s["stage"] for s in resumed["stage_timing"]})
        self.assertLess(max(s["seconds"] for s in resumed["stage_timing"] if s["seconds"] is not None), 1_000)

    def test_timing_file_failure_does_not_block_release_and_history(self):
        self.path.mkdir()
        self.run_release()
        self.assertEqual("ok", self.history()[0]["result"])
        self.assertTrue(self.history()[0]["stage_timing"])
        self.assertIsNone(deploy.status(self.cfg, self.ops)["stage_timing"])
        self.assertIsNone(deploy.load_state(self.cfg)["in_progress"])
        self.assertEqual(1, sum("stage timing could not be saved" in line for line in self.ops.logs))


if __name__ == "__main__":
    unittest.main()
