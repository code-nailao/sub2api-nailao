"""Run local checks on a trusted, immutable Git commit. No publication actions."""
import argparse
from contextlib import contextmanager
from concurrent.futures import ThreadPoolExecutor, as_completed
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[2]
GO = '1.27.5'
LINT = '2.14.0'
CHECKS = ('lint', 'public_tree', 'core_parity', 'boundaries')


def command(argv, cwd, env):
    result = subprocess.run(argv, cwd=cwd, env=env, text=True, errors='replace',
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=1900)
    if result.returncode:
        raise RuntimeError(f'{argv[0]} exit {result.returncode}: {result.stdout.strip()}')
    return result.stdout.strip()


def snapshot(root, sha, env):
    if not re.fullmatch('[0-9a-f]{40}', sha):
        raise ValueError('expected a full lowercase commit SHA')
    objects = command(['git', 'rev-parse', '--path-format=absolute', '--git-path', 'objects'], ROOT, env)
    command(['git', 'init', '-q', '--template='], root, env)
    env['GIT_ALTERNATE_OBJECT_DIRECTORIES'] = objects
    if command(['git', 'cat-file', '-t', sha], root, env) != 'commit':
        raise ValueError('expected a commit')
    command(['git', 'read-tree', sha], root, env)
    command(['git', 'checkout-index', '--all', '--index'], root, env)
    version = (root / 'backend/cmd/server/VERSION').read_text().strip()
    if not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', version):
        raise ValueError('invalid Main version')
    return version


def lint(root, env, tools):
    backend = root / 'backend'
    if not re.search(rf'^go {re.escape(GO)}$', (backend / 'go.mod').read_text(), re.M):
        raise ValueError('unexpected backend Go directive')
    if not (backend / '.golangci.yml').is_file():
        raise ValueError('missing backend lint configuration')
    go = tools['go'] = command(['go', 'version'], backend, env)
    if not go.startswith(f'go version go{GO} '):
        raise ValueError(f'expected Go {GO}, got {go}')
    tool = tools['golangci_lint'] = command(['golangci-lint', 'version'], backend, env)
    if not re.search(rf'\bversion v?{re.escape(LINT)} built with go{re.escape(GO)}(?= |$)', tool):
        raise ValueError(f'expected golangci-lint {LINT} built with Go {GO}, got {tool}')
    print(go, tool, file=sys.stderr, flush=True)
    return command(['golangci-lint', 'run', '--timeout=30m'], backend, env)


def run_check(name, root, env, tools):
    if name == 'lint':
        return lint(root, env, tools)
    script = {'public_tree': 'check_public_tree', 'core_parity': 'core_parity',
              'boundaries': 'check_boundaries'}[name]
    return command([sys.executable, '-B', f'scripts/sources_extensions/{script}.py'], root, env)


def timed(fn, *args):
    start = time.monotonic()
    try:
        result = dict(ok=True, output=fn(*args))
    except (OSError, ValueError, RuntimeError, subprocess.TimeoutExpired) as exc:
        result = dict(ok=False, error=str(exc))
    return dict(result, seconds=round(time.monotonic() - start, 4))


def verify_snapshot(root, sha, env):
    command(['git', 'diff', '--cached', '--exit-code', '--no-ext-diff', '--quiet', sha, '--'], root, env)
    command(['git', 'diff', '--exit-code', '--no-ext-diff', '--quiet', sha, '--'], root, env)
    if command(['git', 'ls-files', '--others', '-z'], root, env):
        raise ValueError('unexpected files created in snapshot')
    return 'unchanged'


@contextmanager
def workspace(cache):
    # Go build inputs include source paths. Keep the path stable, never reuse files.
    cache.mkdir(mode=0o700, parents=True, exist_ok=True)
    root = cache / 'preflight-source'
    root.mkdir(mode=0o700)  # Exclusive. Never clean a pre-existing directory.
    try:
        yield root
    finally:
        shutil.rmtree(root)


def run(sha, cache, jobs):
    start = time.monotonic()
    report = dict(sha=sha, jobs=jobs, required_go=GO, required_lint=LINT, tools={}, stages={}, ok=False)
    cache = cache.resolve()
    with tempfile.TemporaryDirectory() as tmp, workspace(cache) as root:
        env = dict(PATH=os.environ['PATH'], HOME=tmp, TMPDIR=tmp, GIT_CONFIG_NOSYSTEM='1',
                   GIT_CONFIG_GLOBAL=os.devnull, GIT_NO_LAZY_FETCH='1', GIT_ALLOW_PROTOCOL='',
                   GOENV='off', GOWORK='off', GOTOOLCHAIN='local', GOPROXY='off', GOSUMDB='off',
                   GOFLAGS='-mod=readonly -p=2', GOMAXPROCS='3', GOCACHE=str(cache / 'build'),
                   GOMODCACHE=str(cache / 'mod'), GOLANGCI_LINT_CACHE=str(cache / 'lint'))
        report['snapshot'] = timed(snapshot, root, sha, env)
        if report['snapshot']['ok']:
            report['version'] = report['snapshot']['output']
            with ThreadPoolExecutor(max_workers=jobs) as pool:
                futures = {pool.submit(timed, run_check, name, root, env, report['tools']): name for name in CHECKS}
                for future in as_completed(futures):
                    name = futures[future]
                    stage = report['stages'][name] = future.result()
                    print(name, json.dumps(stage, ensure_ascii=False), file=sys.stderr, flush=True)
            report['integrity'] = timed(verify_snapshot, root, sha, env)
            report['ok'] = report['integrity']['ok'] and all(
                report['stages'][name]['ok'] for name in CHECKS)
    report['seconds'] = round(time.monotonic() - start, 4)
    return report


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--sha', required=True)
    parser.add_argument('--cache', type=Path, required=True, help='Private directory containing mod/')
    parser.add_argument('--jobs', type=int, choices=range(1, 5), default=2)
    args = parser.parse_args()
    try:
        result = run(args.sha, args.cache, args.jobs)
    except OSError as exc:
        result = dict(sha=args.sha, ok=False, error=str(exc), stages={})
    print(json.dumps(result, ensure_ascii=False, indent=2))
    sys.exit(0 if result['ok'] else 1)
