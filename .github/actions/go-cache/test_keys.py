import os
from pathlib import Path
import subprocess
import tempfile
import unittest

import yaml
from keys import key_parts, fingerprints

HERE = Path(__file__).resolve().parent


class KeyTests(unittest.TestCase):
    def test_namespaces_and_source_updates(self):
        args = ["lint", "Linux", "X64", "go1.27.5", "a"*64, "b"*64]
        original = key_parts(*args)
        for i, changed in enumerate(["integration", "macOS", "ARM64", "go1.27.6", "c"*64, "d"*64]):
            with self.subTest(position=i):
                updated = key_parts(*(args[:i] + [changed] + args[i+1:]))
                self.assertNotEqual(original["build"], updated["build"])
                self.assertEqual(original["module"] == updated["module"], i in (0, 5))
                self.assertEqual(original["prefix"] == updated["prefix"], i == 5)

    def test_versions_reuse_cache_but_source_and_dependency_updates_do_not(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, os.getcwd())
        os.chdir(tmp.name)
        subprocess.run(["git", "init", "-q"], check=True)
        def commit():
            subprocess.run(["git", "add", "backend"], check=True)
            subprocess.run(["git", "-c", "user.email=ci@localhost", "-c", "user.name=CI",
                            "commit", "-qm", "fixture"], check=True)
            return fingerprints()
        path = Path("backend/cmd/server")
        path.mkdir(parents=True)
        Path("backend/go.sum").write_text("sum")
        Path("backend/go.mod").write_text("module")
        (path / "VERSION").write_text("old")
        start = commit()
        (path / "VERSION").write_text("new")
        self.assertEqual(start, commit())
        (path / "main.go").write_text("package main")
        source = commit()
        self.assertEqual(start[0], source[0])
        self.assertNotEqual(start[1], source[1])
        Path("backend/go.sum").write_text("other")
        self.assertNotEqual(source[0], commit()[0])

    def test_only_successful_main_can_save(self):
        steps = yaml.safe_load((HERE / "action.yml").read_text())["runs"]["steps"]
        self.assertEqual(steps[0]["env"]["CAN_SAVE"],
                         "${{ github.event_name == 'push' && github.ref == 'refs/heads/main' && inputs.writer == 'true' }}")
        writers = [s for s in steps if s.get("uses") == "actions/cache@v6"]
        self.assertEqual(len(writers), 3)
        for step in writers:
            self.assertIn("steps.keys.outputs.save == 'true'", step["if"])
        self.assertIn("inputs.family == 'unit-other'", writers[0]["if"])
        workflow = yaml.safe_load((HERE.parents[1] / "workflows/backend-ci.yml").read_text())
        matrix = workflow["jobs"]["unit"]["strategy"]["matrix"]["include"]
        self.assertEqual([x["cache"] for x in matrix if x["save"]], ["unit-other", "unit-service"])


if __name__ == "__main__":
    unittest.main()
