"""Real Git objects for release-only classification, including sparse checkout inputs."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

import backend_ci as ci
import release_metadata as meta


class MetadataTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, os.getcwd())
        os.chdir(tmp.name)
        self.git("init", "-q")
        self.git("config", "user.name", "CI")
        self.git("config", "user.email", "ci@localhost")
        self.write(meta.SCOPE, json.dumps({"schema": 1, "default": ["main", "portal"], "releases": {}}))
        self.prepare("1.2.3", "")
        self.prior = self.commit()
        self.git("tag", "v1.2.3")
        self.prepare("1.2.4", Path(meta.CHANGES).read_text())
        self.pin()
        self.head = self.commit()

    def git(self, *args):
        return subprocess.check_output(["git", *args], text=True).strip()

    def commit(self):
        self.git("add", "-A")
        self.git("commit", "-qm", "fixture")
        return self.git("rev-parse", "HEAD")

    def write(self, path, value):
        p = Path(path)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(value)

    def pin(self):
        data = json.loads(Path(meta.SCOPE).read_text())
        data["releases"]["1.2.4"] = ["main"]
        self.write(meta.SCOPE, json.dumps(data))

    def prepare(self, version, log):
        version_bytes = version + "\n"
        self.write(meta.VERSION, version_bytes)
        self.write(meta.REGISTER, json.dumps({"files": [{
            "path": meta.VERSION, "sha256": hashlib.sha256(version_bytes.encode()).hexdigest(),
            "reason": "fixture"
        }]}))
        notes = "## Main " + version + " — 2025-01-01\n\nRelease example"
        self.write(meta.CHANGES, "# Changes\n\n" + notes + "\n\n" + log.removeprefix("# Changes\n\n"))
        self.write(meta.NOTES, notes + "\n\n---\nfooter\n")

    def select(self, head=None, base=None, mode="enforce"):
        return ci.select(dict(GITHUB_EVENT_NAME="pull_request", PR_BASE=base or self.prior,
                              PR_HEAD=head or self.head, RELEASE_METADATA_MODE=mode))

    def test_sparse_read_and_modes(self):
        Path(meta.REGISTER).unlink()
        self.assertEqual(self.select(), {"tooling", "deploy"})
        for mode in ("shadow", "", "off"):
            self.assertEqual(self.select(mode=mode), ci.LINUX)
        self.assertEqual(ci.select(dict(GITHUB_EVENT_NAME="push", PUSH_BEFORE=self.prior,
                                        GITHUB_SHA=self.head, RELEASE_METADATA_MODE="enforce")), ci.LINUX)
        self.git("tag", "-d", "v1.2.3")
        self.assertEqual(self.select(), ci.LINUX)

    def test_default_scope(self):
        self.write(meta.SCOPE, self.git("show", self.prior + ":" + meta.SCOPE))
        self.assertEqual(self.select(self.commit()), {"tooling", "deploy"})

    def test_reject_malformed_content(self):
        prev, new = [{name: meta.git("show", rev + ":" + name) for name in meta.REQUIRED | {meta.SCOPE}}
                     for rev in (self.prior, self.head)]
        for name, content in [
            (meta.VERSION, b"1.2.6"), (meta.REGISTER, prev[meta.REGISTER]),
            (meta.REGISTER, new[meta.REGISTER].replace(b'{"files"', b'{"extra":true,"files"')),
            (meta.SCOPE, new[meta.SCOPE].replace(b'"1.2.4"', b'"1.2.2"')),
            (meta.SCOPE, new[meta.SCOPE].replace(b'"schema": 1', b'"schema":1, "schema":1')),
            (meta.SCOPE, new[meta.SCOPE].replace(b'"schema": 1', b'"schema":true')),
            (meta.NOTES, new[meta.NOTES] + b"new footer"),
            (meta.CHANGES, new[meta.CHANGES] + b"old section changed"),
        ]:
            with self.subTest(name=name), self.assertRaises(ValueError):
                meta.validate(prev, dict(new, **{name: content}))

    def test_mode_change_and_mixed_code(self):
        self.git("update-index", "--chmod=+x", meta.NOTES)
        self.git("commit", "-qm", "mode")
        self.assertEqual(self.select(self.git("rev-parse", "HEAD")), ci.LINUX)
        self.write("backend/extra.go", "package extra")
        self.assertEqual(self.select(self.commit()), ci.LINUX)
        self.write(".github/workflows/backend-ci.yml", "changed")
        self.assertEqual(self.select(self.commit()), ci.LINUX)

    def test_existing_tag(self):
        self.git("tag", "v1.2.4")
        with self.assertRaises(ValueError):
            self.select()

    def test_prior_portal_change_blocks_main_only(self):
        self.git("switch", "-qc", "portal", self.prior)
        self.write("extensions/sources-portal/feature.go", "package feature")
        base = self.commit()
        self.assertEqual(self.select(base=base), ci.LINUX)
        self.git("cherry-pick", self.head)
        with self.assertRaisesRegex(ValueError, "Portal inputs"):
            self.select(self.git("rev-parse", "HEAD"), base)


if __name__ == "__main__":
    unittest.main()
