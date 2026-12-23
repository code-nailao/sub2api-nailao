import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

import yaml

import backend_ci

WORKFLOW = Path(__file__).resolve().parents[1] / "workflows/backend-ci.yml"
JOBS = yaml.safe_load(WORKFLOW.read_text())["jobs"]
LINUX = {"backend", "deploy", "frontend", "tooling"}
ALL = LINUX | {"apple"}
REVISIONS = {"PR_BASE": "a" * 40, "PR_HEAD": "b" * 40, "PUSH_BEFORE": "c" * 40, "GITHUB_SHA": "d" * 40}


class SelectionTests(unittest.TestCase):
    def select(self, event, *files):
        diff = b"".join(os.fsencode(name) + b"\0" for name in files)
        with patch.object(subprocess, "check_output", return_value=diff) as git, \
                patch.object(backend_ci.release_metadata, "candidate", return_value=False):
            selected = backend_ci.select(dict(REVISIONS, GITHUB_EVENT_NAME=event))
        args = git.call_args.args[0]
        self.assertIn("--no-renames", args)
        self.assertIn("-z", args)
        self.assertEqual("--merge-base" in args, event == "pull_request")
        keys = ("PR_BASE", "PR_HEAD") if event == "pull_request" else ("PUSH_BEFORE", "GITHUB_SHA")
        self.assertEqual(args[-3:], [REVISIONS[keys[0]], REVISIONS[keys[1]], "--"])
        return selected

    def test_native_lifecycle_inputs_and_renames(self):
        for event in ("push", "pull_request"):
            for path in ("deploy/apple-container.sh", "deploy/.env.example",
                         "deploy/tests/apple-container-test.sh", "deploy/tests/fixtures/bin/container",
                         "deploy/tests/fixtures/bin/curl", "deploy/tests/fixtures/bin/new-command"):
                with self.subTest(event=event, path=path):
                    jobs = self.select(event, path, "unrelated/renamed")
                    self.assertIn("apple", jobs)
                    self.assertIn("deploy", jobs)

    def test_workflow_maintenance_does_not_queue_an_apple_runner(self):
        for event in ("pull_request", "push"):
            for path in (".github/workflows/backend-ci.yml", ".github/workflows/release.yml",
                         ".github/workflows/release-candidate.yml", ".github/actions/go-cache/action.yml",
                         ".github/release-tools/backend_ci.py", ".github/release-tools/release_metadata.py",
                         ".github/release-tools/test_backend_ci.py"):
                with self.subTest(event=event, path=path):
                    self.assertEqual(self.select(event, path), LINUX)
                    self.assertEqual(self.select(event, path, "deploy/apple-container.sh"), ALL)
            for path in ("backend/main.go", "frontend/index.html", "deploy/clean/RELEASE-NOTES.md",
                         "deploy/tests/fixtures/unrelated.txt", "deploy/tests/docker-compose-security-test.sh"):
                with self.subTest(event=event, path=path):
                    self.assertNotIn("apple", self.select(event, path))

    def test_native_coverage_tracks_script_inputs(self):
        root = WORKFLOW.parents[2]
        self.assertIn('"${SCRIPT_DIR}/.env.example"', (root / "deploy/apple-container.sh").read_text())
        self.assertIn('${TEST_DIR}/fixtures/bin:', (root / "deploy/tests/apple-container-test.sh").read_text())

    def test_unverified_release_preparation_keeps_all_linux_checks(self):
        for event in ("push", "pull_request"):
            self.assertEqual(self.select(event, ".github/release-tools/component-scopes.json",
                                         "backend/cmd/server/VERSION", "CHANGELOG.md",
                                         "deploy/clean/RELEASE-NOTES.md", "docs/sources/CORE-PATCHES.json"), LINUX)
            self.assertEqual(self.select(event, ".github/workflows/release.yml"), LINUX)
        self.assertEqual(self.select("push", "README.md"), LINUX)

    def test_pr_scopes(self):
        for path, jobs in (("README.md", set()), ("backend/go.mod", {"backend", "tooling"}),
                           ("docs/legal/terms.md", {"frontend", "tooling"}),
                           ("Makefile", {"backend", "frontend", "tooling"}),
                           ("extensions/module/main.go", {"tooling"}),
                           ("deploy/Caddyfile", {"deploy", "tooling"}),
                           ("deploy/docker-compose.yml", {"deploy", "tooling"})):
            with self.subTest(path=path):
                self.assertEqual(self.select("pull_request", path), jobs)

    def test_manual_missing_and_failed_diff_run_every_check(self):
        with patch.object(subprocess, "check_output") as git:
            self.assertEqual(backend_ci.select({"GITHUB_EVENT_NAME": "workflow_dispatch"}), ALL)
            self.assertEqual(backend_ci.select({"GITHUB_EVENT_NAME": "pull_request"}), ALL)
            env = dict(REVISIONS, GITHUB_EVENT_NAME="push")
            self.assertEqual(backend_ci.select(dict(env, PUSH_BEFORE="0" * 40)), ALL)
            git.assert_not_called()
            git.side_effect = [b"", b"truncated", subprocess.CalledProcessError(128, "git")]
            for _ in range(3):
                self.assertEqual(backend_ci.select(env), ALL)


class WorkflowTests(unittest.TestCase):
    def test_jobs_are_wired_into_the_gate(self):
        self.assertEqual(set(JOBS["ci"]["needs"]), set(JOBS) - {"ci"})
        self.assertEqual(JOBS["ci"]["if"], "always()")
        self.assertEqual(set(JOBS["changes"]["outputs"]), ALL)
        self.assertEqual(JOBS["changes"]["steps"][0]["with"]["fetch-depth"], 0)
        self.assertEqual(JOBS["shell"]["runs-on"], "ubuntu-latest")
        self.assertEqual(JOBS["apple"]["runs-on"], "macos-15-intel")
        self.assertEqual(JOBS["apple"]["if"], "${{ !cancelled() && needs.changes.outputs.apple != 'false' }}")
        self.assertIn("deploy/tests/apple-container-test.sh", JOBS["apple"]["steps"][-1]["run"])

    def gate(self, event, selected, *, missing=None, mode="", **results):
        # Execute the actual aggregation step without duplicating its policy.
        needs = {name: {"result": results.get(name, "success")} for name in JOBS["ci"]["needs"]}
        needs["changes"]["outputs"] = {key: str(key in selected).lower() for key in ALL}
        if missing:
            del needs["changes"]["outputs"][missing]
        run = subprocess.run(["bash", "-ec", JOBS["ci"]["steps"][-1]["run"]], capture_output=True,
                             env=dict(os.environ, GITHUB_EVENT_NAME=event, INTEGRATION_MODE=mode, RESULTS=json.dumps(needs)))
        return run.returncode

    def test_combined_tag_regressions_cannot_be_lost(self):
        job = JOBS["postgres-combined"]
        self.assertEqual(job["needs"], "changes")
        self.assertIn("go run ../scripts/sources_validation/combined_postgres.go", job["steps"][-1]["run"])
        for event in ("pull_request", "push", "workflow_dispatch"):
            for status in ("skipped", "cancelled", "failure"):
                self.assertNotEqual(self.gate(event, ALL, **{"postgres-combined": status}), 0)

    def test_service_partition_is_required_unless_serial_suite_covers_it(self):
        steps = JOBS["integration"]["steps"]
        test = next(step for step in steps if step.get("name") == "Integration tests")
        self.assertIn("== 'serial' && 'all' || 'other'", test["env"]["SUITE"])
        self.assertIn("!= 'serial'", JOBS["integration-service"]["if"])
        skipped = {"integration-service": "skipped"}
        for event in ("push", "pull_request", "workflow_dispatch"):
            self.assertNotEqual(self.gate(event, ALL, **skipped), 0)
            self.assertEqual(self.gate(event, ALL, mode="serial", **skipped), 0)
            self.assertNotEqual(self.gate(event, ALL, mode="serial", integration="skipped", **skipped), 0)

    def test_allowed_skips(self):
        self.assertEqual(self.gate("push", LINUX, apple="skipped", **{"issue-link": "skipped"}), 0)
        skipped = {name: "skipped" for name in JOBS["ci"]["needs"] if name not in ("changes", "tree", "issue-link")}
        self.assertEqual(self.gate("pull_request", set(), **skipped), 0)
        self.assertEqual(self.gate("workflow_dispatch", ALL, **{"issue-link": "skipped"}), 0)

    def test_missing_required_success_and_unsuccessful_optional_jobs_fail(self):
        for name in JOBS["ci"]["needs"]:
            with self.subTest(name=name):
                self.assertNotEqual(self.gate("pull_request", ALL, **{name: "skipped"}), 0)
        for status in ("failure", "cancelled"):
            self.assertNotEqual(self.gate("push", LINUX, apple=status), 0)
        self.assertNotEqual(self.gate("workflow_dispatch", LINUX, apple="skipped"), 0)
        self.assertNotEqual(self.gate("push", set(), shell="skipped"), 0)
        self.assertNotEqual(self.gate("push", LINUX, missing="apple", apple="skipped"), 0)


if __name__ == "__main__":
    unittest.main()
