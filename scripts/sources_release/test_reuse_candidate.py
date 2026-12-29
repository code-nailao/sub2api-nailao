import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import reuse_candidate as r
from sources_baseline import load_baseline


class ReuseTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.repo, self.sha, self.version = 'example/source', 'a' * 40, '1.2.3'
        self.scope = ['main', 'portal']
        repo = {'full_name': self.repo}
        self.run_info = dict(event='push', path=r.WORKFLOW, id=4, run_attempt=2,
                             head_branch='main', head_sha=self.sha, head_repository=repo, repository=repo,
                             status='completed', conclusion='success')
        self.item = dict(id=7, name='sources-candidate-' + self.sha + '-2', expired=False,
                         digest='sha256:' + 'a' * 64)
        self.dest = self.root / 'new'
        self.archive = self.root / 'input.zip'
        self.builder = dict(GITHUB_REPOSITORY=self.repo, GITHUB_EVENT_NAME='push', GITHUB_REF='refs/heads/main',
                            GITHUB_SHA=self.sha, GITHUB_RUN_ID='4', GITHUB_RUN_ATTEMPT='2')
        self.origin = (self.repo, self.sha, self.version, self.scope)
        self.baseline = load_baseline()

    def runs(self, rows):
        with patch.object(r, 'api', return_value=dict(total_count=len(rows), workflow_runs=rows)):
            return r.candidate_run(self.repo, self.sha)

    def test_run_identity(self):
        self.assertIsNone(self.runs([]))
        self.assertEqual(self.run_info, self.runs([self.run_info]))
        with self.assertRaises(ValueError):
            self.runs([self.run_info, self.run_info])
        for key, wrong in (('head_sha','b'*40), ('head_branch','topic'), ('event','pull_request'),
                           ('event','workflow_dispatch'), ('path','other.yml'), ('run_attempt',0),
                           ('conclusion','failure'), ('conclusion','cancelled'),
                           ('head_repository',{'full_name':'other/fork'})):
            with self.subTest(field=key), self.assertRaises(ValueError):
                self.runs([dict(self.run_info, **{key:wrong})])

    def test_wait_for_pending_do_not_rebuild(self):
        pending = dict(self.run_info, status='in_progress', conclusion=None)
        with patch.object(r, 'candidate_run', side_effect=[pending, self.run_info]), patch.object(r.time, 'sleep'):
            self.assertEqual(r.wait_run(self.repo, self.sha), self.run_info)
        with self.assertRaises(TimeoutError):
            r.wait_run(self.repo, self.sha, 0)

    def test_exact_artifact(self):
        def select(*items):
            with patch.object(r, 'api', return_value=dict(total_count=len(items), artifacts=items)):
                return r.artifact(self.repo, self.run_info)
        self.assertIsNone(select(dict(self.item, expired=True)))
        self.assertEqual(select(self.item), self.item)
        for items in ([], [self.item,self.item], [dict(self.item, digest='')],
                      [dict(self.item, name=self.item['name'][:-1] + '1')]):
            with self.assertRaises(ValueError):
                select(*items)

    def test_digest_and_paths(self):
        with zipfile.ZipFile(self.archive, 'w') as z:
            z.writestr('../outside', 'test')
        for digest in ('invalid', 'sha256:' + hashlib.sha256(self.archive.read_bytes()).hexdigest()):
            with self.assertRaises(ValueError):
                r.unpack(self.archive, digest, self.dest)
        self.assertFalse((self.root / 'outside').exists())

    def bundle(self, **overrides):
        data = {'static/main/index.html':b'test', 'portal/homeweb/index.html':b'test',
                'core-source.tar.gz':b'source', 'main/sub2api':b'main', 'portal/sources-portal':b'portal'}
        for part in ('main','portal'):
            data[part + '/Dockerfile'] = (r.ROOT / 'deploy/clean' / ('Dockerfile.' + part)).read_bytes()
        manifest = dict(files={k:hashlib.sha256(v).hexdigest() for k,v in data.items()},
                        schema=1, component='sources-core', platform='linux/amd64',
                        production_access=False, upstream=self.baseline, upstream_commit=self.baseline['commit'],
                        source_commit=self.sha, version=self.version, source_date_epoch=123,
                        ci_run_id='4', ci_run_attempt='2',
                        candidate=r.provenance(self.builder, self.version, self.scope))
        manifest.update(overrides)
        with zipfile.ZipFile(self.archive, 'w') as z:
            for path, content in data.items():
                z.writestr(path, content)
            z.writestr('build-manifest.json', json.dumps(manifest))
        self.item['digest'] = 'sha256:' + hashlib.sha256(self.archive.read_bytes()).hexdigest()

    def restore(self, *, manual=False, runs=None):
        # Test a local archive; never contact a registry or GitHub.
        root = self.root / 'checkout'
        version_file = root / r.VERSION
        version_file.parent.mkdir(parents=True, exist_ok=True)
        version_file.write_text(self.version)
        for part in ('main', 'portal'):
            path = Path('deploy/clean') / ('Dockerfile.' + part)
            (root / path).parent.mkdir(parents=True, exist_ok=True)
            (root / path).write_bytes((r.ROOT / path).read_bytes())

        def fetch(cmd, stdout, **kwargs):
            self.assertTrue(cmd[-1].endswith('/7/zip'))
            stdout.write(self.archive.read_bytes())

        with patch.object(r, 'ROOT', root), patch.object(r, 'load_identity', return_value={'repository':self.repo}), \
             patch.object(r, 'selected_components', return_value=self.scope), \
             patch.object(r, 'candidate_run', side_effect=runs or [self.run_info, self.run_info]), \
             patch.object(r, 'artifact', return_value=self.item), patch.object(r.subprocess, 'run', side_effect=fetch), \
             patch.object(r, 'output', side_effect=[self.sha, '123']):
            return r.restore(*self.origin, self.dest, shadow=manual)

    def test_rehearsal_then_verified_reuse(self):
        self.bundle()
        self.assertFalse(self.restore(manual=True))
        self.assertFalse(self.dest.exists())
        self.assertTrue(self.restore())
        self.assertEqual((self.dest / 'main/sub2api').read_bytes(), b'main')

    def test_no_run_vs_changed_run(self):
        self.assertFalse(self.restore(runs=[None]))
        self.bundle()
        with self.assertRaises(ValueError):
            self.restore(runs=[self.run_info, dict(self.run_info,run_attempt=3)])
        self.assertFalse(self.dest.exists())

    def test_confirm_rechecks_bytes_once_and_requires_current_attempt(self):
        self.bundle()
        self.assertTrue(self.restore())
        env = dict(GITHUB_REPOSITORY=self.repo, SOURCE_SHA=self.sha, COMPONENTS=','.join(self.scope))
        with (patch.object(r, 'ROOT', self.root / 'checkout'),
              patch.object(r, 'load_identity', return_value={'repository': self.repo}),
              patch.object(r, 'selected_components', return_value=self.scope),
              patch.object(r, 'candidate_run', return_value=self.run_info) as current,
              patch.object(r, 'output', side_effect=[self.sha, '123', self.sha, self.sha]),
              patch.object(r, 'verify', wraps=r.verify) as verify,
              patch.dict(r.os.environ, env, clear=True),
              patch('sys.argv', ['reuse_candidate.py', '--confirm', str(self.dest)])):
            r.main()
            verify.assert_called_once_with(self.dest, self.sha, version=self.version)
            current.return_value = dict(self.run_info, run_attempt=3)
            with self.assertRaisesRegex(ValueError, 'provenance'):
                r.main()
            (self.dest / 'main/sub2api').write_bytes(b'changed after restore')
            with self.assertRaisesRegex(ValueError, 'bytes changed'):
                r.main()

    def test_manifest_cannot_claim_another_attempt_scope_or_event(self):
        for data in (dict(ci_run_attempt='1'), dict(version='1.2.2'), dict(production_access=True),
                     dict(source_date_epoch=124),
                     dict(candidate=dict(r.provenance(self.builder, self.version, self.scope), tools={})),
                     dict(candidate=r.provenance(self.builder, self.version, ['main'])),
                     dict(candidate=r.provenance(dict(self.builder,GITHUB_EVENT_NAME='workflow_dispatch'),
                                                 self.version,self.scope))):
            self.bundle(**data)
            with self.assertRaises(ValueError):
                self.restore()
            self.assertFalse(self.dest.exists())


if __name__ == '__main__':
    unittest.main()
