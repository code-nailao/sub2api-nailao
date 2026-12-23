"""Build-side checks and provenance for an unprivileged release candidate."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / 'scripts'))
sys.path.insert(0, str(ROOT / '.github' / 'release-tools'))
from sources_baseline import load_identity
from clean_components import selected_components
from verify_bundle import verify

VERSION = 'backend/cmd/server/VERSION'
WORKFLOW = '.github/workflows/release-candidate.yml'


def output(*args, cwd=ROOT):
    return subprocess.check_output(args, cwd=cwd, text=True).strip()


def require(condition, message):
    if not condition:
        raise ValueError(message)


def go_version():
    return 'go' + re.search(r'^go ([0-9.]+)$', (ROOT / 'backend/go.mod').read_text(), re.M)[1]


def check(env):
    repo = load_identity()['repository']
    require(env['GITHUB_REPOSITORY'] == repo and env['GITHUB_REF'] == 'refs/heads/main',
            'candidate requires the original main branch')
    require(env['GITHUB_SHA'] == output('git', 'rev-parse', 'HEAD'), 'candidate checkout mismatch')
    require(env['GITHUB_WORKFLOW_REF'] == f"{repo}/{WORKFLOW}@refs/heads/main", 'wrong candidate workflow')
    current = (ROOT / VERSION).read_text().strip()
    selected_components(current)
    if env['GITHUB_EVENT_NAME'] == 'workflow_dispatch':
        return
    require(env['GITHUB_EVENT_NAME'] == 'push', 'not a main push')
    before = env['BEFORE']
    require(re.fullmatch('[0-9a-f]{40}', before) and before != '0' * 40, 'missing previous source')
    require(output('git', 'merge-base', before, 'HEAD') == before, 'not a forward main update')
    previous = output('git', 'show', before + ':' + VERSION)
    require(previous != current, 'no version update')


def provenance(env, version, components):
    return {
        'repository': env['GITHUB_REPOSITORY'], 'event': env['GITHUB_EVENT_NAME'],
        'workflow': WORKFLOW, 'ref': env['GITHUB_REF'], 'sha': env['GITHUB_SHA'],
        'run_id': env['GITHUB_RUN_ID'], 'run_attempt': env['GITHUB_RUN_ATTEMPT'],
        'version': version, 'scope': list(components),
        'tools': {'go': go_version(), 'node_major': '24', 'pnpm': '9.15.9'},
    }


def seal(directory, env):
    check(env)
    manifest = verify(directory, env['GITHUB_SHA'])
    version = (ROOT / VERSION).read_text().strip()
    require(manifest['version'] == version and manifest['production_access'] is False,
            'invalid candidate manifest')
    require((manifest['ci_run_id'], manifest['ci_run_attempt']) ==
            (env['GITHUB_RUN_ID'], env['GITHUB_RUN_ATTEMPT']), 'build run changed')
    require(output('go', 'env', 'GOVERSION', cwd=ROOT / 'backend') == go_version(), 'Go mismatch')
    require(output('node', '--version').startswith('v24.'), 'Node mismatch')
    require(output('corepack', 'pnpm@9.15.9', '--version') == '9.15.9', 'pnpm mismatch')
    manifest['candidate'] = provenance(env, version, selected_components(version))
    (directory / 'build-manifest.json').write_text(json.dumps(manifest, indent=2) + '\n')
    verify(directory, env['GITHUB_SHA'])


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('action', choices=['check', 'seal'])
    parser.add_argument('directory', nargs='?', type=Path)
    args = parser.parse_args()
    if args.action == 'check':
        check(os.environ)
    elif args.directory:
        seal(args.directory, os.environ)
    else:
        parser.error('seal requires a bundle')
