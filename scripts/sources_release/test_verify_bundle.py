import hashlib
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import verify_bundle as bundle


class BundlePreflightTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.sha = 'a' * 40
        self.manifest = self.root / 'build-manifest.json'
        baseline = bundle.load_baseline()
        files = {}
        for name in ('main/sub2api', 'main/Dockerfile', 'portal/sources-portal',
                     'portal/Dockerfile', 'portal/homeweb/index.html', 'core-source.tar.gz'):
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b'test')
            files[name] = hashlib.sha256(b'test').hexdigest()
        self.manifest.write_text(json.dumps(dict(
            source_commit=self.sha, version='1.2.3', platform=baseline['platform'],
            upstream=baseline, upstream_commit=baseline['commit'], files=files)))

    def test_identity_before_scan(self):
        with patch.object(bundle, 'verify_file_set') as scan:
            for sha, version in [('b' * 40, '1.2.3'), (self.sha, '1.2.30'), (self.sha, '')]:
                with self.assertRaises(ValueError):
                    bundle.verify(self.root, sha, version=version)
            data = json.loads(self.manifest.read_text())
            data['upstream']['commit'] = 'b' * 40
            self.manifest.write_text(json.dumps(data))
            with self.assertRaisesRegex(ValueError, 'upstream'):
                bundle.verify(self.root, self.sha, version='1.2.3')
            scan.assert_not_called()

    def test_duplicate_digest_is_ambiguous(self):
        self.manifest.write_text(self.manifest.read_text().replace(
            '"files": {', '"files": {"main/sub2api": "other", '))
        with self.assertRaisesRegex(ValueError, 'duplicate'):
            bundle.verify(self.root, self.sha)

    def test_missing_file(self):
        (self.root / 'portal/Dockerfile').unlink()
        with self.assertRaisesRegex(ValueError, 'file set'):
            bundle.verify(self.root, self.sha)

    def test_recheck_bytes(self):
        bundle.verify(self.root, self.sha, version='1.2.3')
        (self.root / 'main/sub2api').write_bytes(b'edit')
        with self.assertRaisesRegex(ValueError, 'bytes changed'):
            bundle.verify(self.root, self.sha, version='1.2.3')

    def test_manifest_link(self):
        target = self.manifest.rename(self.root / 'original')
        self.manifest.symlink_to(target)
        with self.assertRaisesRegex(ValueError, 'symlink'):
            bundle.verify(self.root, self.sha)

    def test_manifest_must_be_regular_before_reading(self):
        self.manifest.unlink()
        os.mkfifo(self.manifest)
        with patch.object(Path, 'read_text', side_effect=AssertionError('unexpected read')):
            with self.assertRaisesRegex(ValueError, 'non-regular'):
                bundle.verify(self.root, self.sha)

    def test_unlisted_inputs(self):
        extra = self.root / 'portal/homeweb/extra'
        for create, reason in [(lambda: extra.symlink_to(self.root), 'symlink'),
                               (lambda: os.mkfifo(extra), 'non-regular'),
                               (extra.touch, 'file set')]:
            create()
            with self.assertRaisesRegex(ValueError, reason):
                bundle.verify(self.root, self.sha)
            extra.unlink()
