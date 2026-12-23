"""Compare two manual, non-publishing workflows. Never execute downloaded files."""
import argparse
import os
from pathlib import Path
import re
import subprocess
import tempfile

from reuse_candidate import WORKFLOW, api, artifact, load_identity, require, unpack, verify


def manual(repo, number, workflow):
    require(re.fullmatch('[1-9][0-9]*', number), 'invalid workflow run')
    run = api(f'repos/{repo}/actions/runs/{number}')
    require(run['event'] == 'workflow_dispatch' and run['head_branch'] == 'main'
            and run['conclusion'] == 'success' and run['status'] == 'completed'
            and run['repository']['full_name'] == repo and run['head_repository']['full_name'] == repo
            and str(run['id']) == number and run['path'] == workflow, 'not a successful manual main rehearsal')
    return run


def read_bundle(repo, item, directory, sha):
    require(item is not None and item['expired'] is False and int(item['id']) > 0, 'invalid rehearsal input')
    archive = directory.with_suffix('.zip')
    with archive.open('xb') as dest:
        subprocess.run(['gh', 'api', f"repos/{repo}/actions/artifacts/{int(item['id'])}/zip"],
                       stdout=dest, check=True, timeout=300)
    unpack(archive, item['digest'], directory)
    return verify(directory, sha)


def compare(candidate, reference, builder, original):
    for manifest, run in ((candidate, builder), (reference, original)):
        require(manifest['ci_run_id'] == str(run['id']) and manifest['ci_run_attempt'] == str(run['run_attempt'])
                and manifest['production_access'] is False, 'rehearsal identity mismatch')
    require(candidate['candidate']['event'] == 'workflow_dispatch' and 'candidate' not in reference,
            'expected candidate rehearsal versus original build')
    for key in ('source_commit', 'source_date_epoch', 'version', 'upstream', 'platform', 'component', 'schema'):
        require(candidate[key] == reference[key], 'different build inputs: ' + key)
    changed = [path for path in set(candidate['files']) | set(reference['files'])
               if candidate['files'].get(path) != reference['files'].get(path)]
    if changed:
        # Only summarize known build sections. File names come from downloaded data.
        for prefix in ('core-source', 'static/', 'main/', 'portal/'):
            print(prefix, sum(name.startswith(prefix) for name in changed))
        raise ValueError('rehearsal bundle file hashes differ')
    print('REHEARSAL_MATCH verified equal files:', len(reference['files']))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('candidate')
    parser.add_argument('reference')
    args = parser.parse_args()
    repo = load_identity()['repository']
    require(os.environ['GITHUB_REPOSITORY'] == repo, 'wrong rehearsal repository')
    build = manual(repo, args.candidate, WORKFLOW)
    original = manual(repo, args.reference, '.github/workflows/release.yml')
    sha = build['head_sha']
    jobs = api(f'repos/{repo}/actions/runs/{args.reference}/jobs?per_page=100')
    require(any(j['name'] == 'publish' and j['conclusion'] == 'skipped' for j in jobs['jobs']),
            'reference must be a dry run')
    items = api(f'repos/{repo}/actions/runs/{args.reference}/artifacts?per_page=100')
    require(items['total_count'] == len(items['artifacts']), 'incomplete reference artifacts')
    item, = [a for a in items['artifacts'] if a['name'] == 'sources-core-' + sha]
    with tempfile.TemporaryDirectory() as tmp:
        left = read_bundle(repo, artifact(repo, build), Path(tmp) / 'candidate', sha)
        right = read_bundle(repo, item, Path(tmp) / 'reference', sha)
        compare(left, right, build, original)


if __name__ == '__main__':
    main()
