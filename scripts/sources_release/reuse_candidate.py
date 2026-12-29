"""Read a trusted build by exact SHA, or explicitly request a fresh tag build."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import stat
import subprocess
import tempfile
import time
import zipfile

from candidate import ROOT, VERSION, WORKFLOW, load_identity, output, provenance, require, selected_components
from verify_bundle import verify


def api(endpoint):
    return json.loads(subprocess.check_output(['gh', 'api', endpoint], timeout=60))


def candidate_run(repo, sha):
    path = f'repos/{repo}/actions/workflows/release-candidate.yml/runs'
    data = api(f'{path}?event=push&branch=main&head_sha={sha}&per_page=100')
    runs = data['workflow_runs']
    require(data['total_count'] == len(runs) <= 1, 'ambiguous candidate runs')
    if not runs:
        return None
    run = runs[0]
    require(run['event'] == 'push' and run['path'] == WORKFLOW and run['head_branch'] == 'main'
            and run['head_sha'] == sha and run['head_repository']['full_name'] == repo
            and run['repository']['full_name'] == repo, 'untrusted candidate origin')
    require(all(type(run[k]) is int and run[k] > 0 for k in ('id', 'run_attempt')),
            'missing candidate run identity')
    if run['status'] == 'completed':
        require(run['conclusion'] == 'success', 'candidate did not succeed')
    return run


def wait_run(repo, sha, timeout=1800):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        run = candidate_run(repo, sha)
        if run is None or run['status'] == 'completed':
            return run
        time.sleep(15)
    raise TimeoutError('candidate still running; refusing a concurrent rebuild')


def artifact(repo, run):
    path = f"repos/{repo}/actions/runs/{run['id']}/artifacts?per_page=100"
    response = api(path)
    require(response['total_count'] == len(response['artifacts']), 'incomplete artifact list')
    name = f"sources-candidate-{run['head_sha']}-{run['run_attempt']}"
    items = [a for a in response['artifacts'] if a['name'] == name]
    require(len(items) == 1, 'missing or ambiguous candidate artifact')
    item = items[0]
    if item['expired'] is True:
        return None
    require(item['expired'] is False and type(item['id']) is int and item['id'] > 0 and
            re.fullmatch(r'sha256:[a-f0-9]{64}', item['digest']), 'missing immutable artifact identity')
    return item


def unpack(archive, digest, dest):
    with archive.open('rb') as stream:
        require('sha256:' + hashlib.file_digest(stream, 'sha256').hexdigest() == digest,
                'candidate zip digest differs')
    dest.mkdir()
    with zipfile.ZipFile(archive) as z:
        require(sum(f.file_size for f in z.infolist()) <= 2 * 1024**3, 'unexpected bundle size')
        for f in z.infolist():
            path = PurePosixPath(f.filename)
            require(not path.is_absolute() and '..' not in path.parts and '\\' not in f.filename
                    and path.as_posix() == f.filename.rstrip('/'), 'invalid candidate path')
            mode = stat.S_IFMT(f.external_attr >> 16)
            if f.is_dir():
                require(mode in (0, stat.S_IFDIR), 'invalid candidate directory')
                continue
            require(mode in (0, stat.S_IFREG), 'non-file in candidate')
            target = dest / path
            target.parent.mkdir(exist_ok=True, parents=True)
            with z.open(f) as source, target.open('xb') as out:
                shutil.copyfileobj(source, out)


def verify_origin(directory, manifest, repo, sha, version, scope, run):
    """Check provenance on the manifest just verified in this phase."""
    builder = {'GITHUB_REPOSITORY': repo, 'GITHUB_REF': 'refs/heads/main', 'GITHUB_SHA': sha,
               'GITHUB_EVENT_NAME': 'push', 'GITHUB_RUN_ID': str(run['id']),
               'GITHUB_RUN_ATTEMPT': str(run['run_attempt'])}
    expected = provenance(builder, version, scope)
    require(manifest['candidate'] == expected and manifest['ci_run_id'] == expected['run_id']
            and manifest['ci_run_attempt'] == expected['run_attempt'], 'candidate provenance differs')
    require(manifest['schema'] == 1 and manifest['component'] == 'sources-core'
            and manifest['production_access'] is False and manifest['version'] == version
            and manifest['source_date_epoch'] == int(output('git', 'show', '-s', '--format=%ct', sha))
            and 'static/main/index.html' in manifest['files'], 'candidate build contract differs')
    for part in ('main', 'portal'):
        dockerfile = (ROOT / 'deploy/clean' / ('Dockerfile.' + part)).read_bytes()
        require((directory / part / 'Dockerfile').read_bytes() == dockerfile, 'Dockerfile differs')


def restore(repo, sha, version, scope, directory, shadow=False):
    require(repo == load_identity()['repository'] and re.fullmatch('[a-f0-9]{40}', sha)
            and sha == output('git', 'rev-parse', 'HEAD'), 'wrong release checkout')
    require((ROOT / VERSION).read_text().strip() == version and tuple(scope) == tuple(selected_components(version)),
            'component selection or version changed')
    run = wait_run(repo, sha)
    if run is None:
        print('No candidate run; use original build')
        return False
    item = artifact(repo, run)
    if item is None:
        print('Expired candidate; use original build')
        return False
    require(not directory.exists(), 'refuse to overwrite release input')
    with tempfile.TemporaryDirectory(dir=directory.parent) as tmp:
        archive, bundle = Path(tmp) / 'input.zip', Path(tmp) / 'bundle'
        with archive.open('xb') as sink:
            subprocess.run(['gh', 'api', f"repos/{repo}/actions/artifacts/{item['id']}/zip"],
                           stdout=sink, timeout=300, check=True)
        unpack(archive, item['digest'], bundle)
        manifest = verify(bundle, sha, version=version)
        verify_origin(bundle, manifest, repo, sha, version, scope, run)
        latest = candidate_run(repo, sha)
        require(latest and latest['status'] == 'completed' and
                (latest['id'], latest['run_attempt']) == (run['id'], run['run_attempt']),
                'candidate changed during verification')
        print('Verified source candidate', run['id'], run['run_attempt'], item['id'], item['digest'])
        if shadow:
            print('Observation only; using original build')
            return False
        bundle.rename(directory)
    return True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory', type=Path)
    parser.add_argument('--confirm', action='store_true')
    args = parser.parse_args()
    env = os.environ
    if args.confirm:
        repo = load_identity()['repository']
        sha = env['SOURCE_SHA']
        require(env['GITHUB_REPOSITORY'] == repo and sha == output('git', 'rev-parse', 'HEAD'),
                'publication checkout changed')
        version = (ROOT / VERSION).read_text().strip()
        manifest = verify(args.directory, sha, version=version)
        if 'candidate' in manifest:
            run = candidate_run(repo, sha)
            require(run and run['status'] == 'completed', 'candidate is no longer complete')
            scope = selected_components(version)
            require(env['COMPONENTS'].split(',') == list(scope), 'scope changed')
            verify_origin(args.directory, manifest, repo, sha, version, scope, run)
        return
    policy = env.get('CANDIDATE_POLICY') or 'shadow'
    require(policy in ('off', 'shadow', 'reuse'), 'unknown candidate policy')
    reused = False
    if policy != 'off':
        reused = restore(env['GITHUB_REPOSITORY'], env['SOURCE_SHA'], env['RELEASE_VERSION'],
                         env['COMPONENTS'].split(','), args.directory, shadow=policy == 'shadow')
    with open(env['GITHUB_OUTPUT'], 'a') as stream:
        print('reused=' + str(reused).lower(), file=stream)


if __name__ == '__main__':
    main()
