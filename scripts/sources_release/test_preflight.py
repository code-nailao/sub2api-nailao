import os
from pathlib import Path
import tempfile
import threading
import unittest
from unittest.mock import patch

import preflight as p


class PreflightTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        backend = self.root / 'backend'
        backend.mkdir()
        (backend / 'go.mod').write_text('go 1.27.5\n')
        (backend / '.golangci.yml').touch()

    def test_exact_tools(self):
        go = 'go version go1.27.5 linux/amd64'
        lint = 'golangci-lint has version 2.14.0 built with go1.27.5'
        for outputs in ([go.replace('5 ', '50 ')], [go, lint.replace('2.14.0', '2.14.01')],
                        [go, lint + '.1'], [FileNotFoundError('go')]):
            with patch.object(p, 'command', side_effect=outputs):
                self.assertFalse(p.timed(p.lint, self.root, {}, {})['ok'])
        with patch.object(p, 'command', side_effect=[go, lint, 'done']) as cmd:
            self.assertEqual('done', p.lint(self.root, {}, {}))
            cmd.assert_called_with(['golangci-lint', 'run', '--timeout=30m'], self.root / 'backend', {})

    def test_workspace_is_exclusive_and_fresh(self):
        with p.workspace(self.root) as first:
            marker = first / 'marker'
            marker.touch()
            with self.assertRaises(FileExistsError), p.workspace(self.root):
                self.fail('must not share a snapshot')
            self.assertTrue(marker.exists())
        with p.workspace(self.root) as second:
            self.assertEqual(first, second)
            self.assertFalse(marker.exists())

    def test_integrity_failure_blocks_success(self):
        with patch.object(p, 'snapshot', return_value='1.2.3'), patch.object(
                p, 'run_check', return_value='done'), patch.object(
                p, 'verify_snapshot', side_effect=ValueError('changed')):
            report = p.run('a' * 40, self.root, 1)
        self.assertFalse(report['ok'])
        self.assertFalse(report['integrity']['ok'])

    def test_bad_sha(self):
        for sha in ('HEAD', 'a' * 39, '0' * 40):
            report = p.run(sha, self.root, 2)
            self.assertFalse(report['ok'])
            self.assertFalse(report['snapshot']['ok'])
            self.assertEqual({}, report['stages'])

    def test_parallel_failure_keeps_all_results(self):
        barrier = threading.Barrier(2, timeout=5)

        def check(name, root, env, tools):
            self.assertEqual('off', env['GOPROXY'])
            self.assertEqual('local', env['GOTOOLCHAIN'])
            self.assertEqual('3', env['GOMAXPROCS'])
            self.assertEqual('-mod=readonly -p=2', env['GOFLAGS'])
            self.assertNotIn('GITHUB_TOKEN', env)
            if name in ('lint', 'public_tree'):
                barrier.wait()
            if name == 'lint':
                raise FileNotFoundError('golangci-lint')
            return 'done'

        with patch.object(p, 'snapshot', return_value='1.2.3'), patch.object(
                p, 'run_check', side_effect=check), patch.object(p, 'verify_snapshot', return_value='ok'):
            report = p.run('a' * 40, self.root, 2)
        self.assertFalse(report['ok'])
        self.assertEqual(set(p.CHECKS), set(report['stages']))
        self.assertEqual('golangci-lint', report['stages']['lint']['error'])
        self.assertTrue(report['integrity']['ok'])

    def fixture_commit(self):
        env = dict(PATH=os.environ['PATH'], HOME=str(self.root), GIT_CONFIG_GLOBAL=os.devnull,
                   GIT_CONFIG_NOSYSTEM='1')
        version = self.root / 'backend/cmd/server/VERSION'
        version.parent.mkdir(parents=True)
        version.write_text('1.2.3')

        def git(*args):
            return p.command(['git', *args], self.root, env)

        git('init', '-q', '--template=')
        git('add', 'backend')
        sha = git('-c', 'user.name=Test', '-c', 'user.email=test@example.com',
                  'commit-tree', git('write-tree'), '-m', 'fixture')
        version.write_text('changed')
        return sha, env

    def test_all_stages_use_committed_inputs(self):
        sha, _ = self.fixture_commit()
        cache = self.root / 'cache'

        def check(name, root, env, tools):
            self.assertEqual(cache.resolve() / 'preflight-source', root)
            return (root / 'backend/cmd/server/VERSION').read_text()

        with patch.object(p, 'ROOT', self.root), patch.object(p, 'run_check', side_effect=check):
            report = p.run(sha, cache, 2)
        self.assertTrue(report['ok'], report)
        self.assertEqual((sha, '1.2.3'), (report['sha'], report['version']))
        self.assertEqual({name: '1.2.3' for name in p.CHECKS},
                         {name: stage['output'] for name, stage in report['stages'].items()})
        self.assertFalse((cache / 'preflight-source').exists())

    def test_fixed_input_and_integrity(self):
        sha, env = self.fixture_commit()
        dest = self.root / 'isolated'
        dest.mkdir()
        with patch.object(p, 'ROOT', self.root):
            self.assertEqual('1.2.3', p.snapshot(dest, sha, env))
        self.assertEqual('unchanged', p.verify_snapshot(dest, sha, env))
        extra = dest / 'extra'
        extra.touch()
        with self.assertRaisesRegex(ValueError, 'unexpected files'):
            p.verify_snapshot(dest, sha, env)
        extra.unlink()
        mod = dest / 'backend/go.mod'
        original = mod.read_bytes()
        mod.write_text('changed')
        with self.assertRaises(RuntimeError):
            p.verify_snapshot(dest, sha, env)
        p.command(['git', 'add', 'backend/go.mod'], dest, env)
        mod.write_bytes(original)
        with self.assertRaises(RuntimeError):
            p.verify_snapshot(dest, sha, env)
