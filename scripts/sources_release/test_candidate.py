from pathlib import Path
import tempfile
import json
import unittest
from unittest.mock import patch

import candidate as c


class CandidateTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.env = dict(GITHUB_REPOSITORY='example/source', GITHUB_REF='refs/heads/main',
                        GITHUB_SHA='a'*40, BEFORE='b'*40, GITHUB_EVENT_NAME='push',
                        GITHUB_WORKFLOW_REF='example/source/' + c.WORKFLOW + '@refs/heads/main',
                        GITHUB_RUN_ID='42', GITHUB_RUN_ATTEMPT='2')
        (self.root / c.VERSION).parent.mkdir(parents=True)
        (self.root / c.VERSION).write_text('1.2.3\n')
        (self.root / 'backend/go.mod').write_text('go 1.27.5\n')
        for target, value in [('ROOT', self.root), ('load_identity', lambda: {'repository':'example/source'})]:
            mock = patch.object(c, target, value)
            mock.start()
            self.addCleanup(mock.stop)

    def output(self, *args, **kwargs):
        return {('git', 'rev-parse'): 'a'*40, ('git', 'merge-base'): 'b'*40,
                ('git', 'show'): '1.2.2', ('go', 'env'): 'go1.27.5',
                ('node', '--version'): 'v24.0.0', ('corepack', 'pnpm@9.15.9'): '9.15.9'}[args[:2]]

    def test_only_main_and_forward_updates(self):
        with patch.object(c, 'output', side_effect=self.output):
            c.check(self.env)
            c.check(dict(self.env, GITHUB_EVENT_NAME='workflow_dispatch', BEFORE=''))
            for key, bad in [('GITHUB_EVENT_NAME', 'pull_request'), ('BEFORE', '0'*40),
                             ('GITHUB_REF','refs/heads/topic'), ('GITHUB_SHA', 'b'*40),
                             ('GITHUB_WORKFLOW_REF', 'other'), ('GITHUB_REPOSITORY', 'other/fork')]:
                with self.subTest(field=key), self.assertRaises(ValueError):
                    c.check(dict(self.env, **{key:bad}))
            (self.root / c.VERSION).write_text('1.2.2')
            with self.assertRaises(ValueError):
                c.check(self.env)

    def test_provenance_keeps_the_builder_attempt(self):
        fixture = dict(version='1.2.3', production_access=False, ci_run_id='42', ci_run_attempt='2')
        with patch.object(c, 'output', side_effect=self.output), patch.object(c, 'verify', return_value=fixture):
            c.seal(self.root, self.env)
            data = json.loads((self.root / 'build-manifest.json').read_text())
            self.assertEqual(data['candidate']['run_id'], '42')
            self.assertEqual(data['candidate']['run_attempt'], '2')
            self.assertEqual(data['candidate']['event'], 'push')
            with self.assertRaises(ValueError):
                c.seal(self.root, dict(self.env, GITHUB_RUN_ATTEMPT='3'))

    def test_workflow_is_unprivileged(self):
        workflow = (Path(__file__).resolve().parents[2] / c.WORKFLOW).read_text()
        self.assertIn("paths: ['backend/cmd/server/VERSION']", workflow)
        self.assertIn('contents: read', workflow)
        for unexpected in (': write', 'login-action', 'publish.sh', 'pull_request_target'):
            self.assertNotIn(unexpected, workflow)


if __name__ == '__main__':
    unittest.main()
