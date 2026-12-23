#!/usr/bin/env python3
"""Require the latest main push CI and Security Scan on the same reviewed commit."""
import argparse
import json
from pathlib import Path
import re
import subprocess
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from sources_baseline import load_identity


def select_run(runs, repository, sha, workflow=None):
    valid = [run for run in runs if run['event'] == 'push' and run['head_sha'] == sha
             and (run.get('head_repository') or {}).get('full_name') == repository
             and (workflow is None or (
                 run.get('head_branch') == 'main'
                 and run.get('path') == '.github/workflows/' + workflow
                 and (run.get('repository') or {}).get('full_name') == repository))]
    if not valid:
        return None
    return max(valid, key=lambda run: (int(run['id']), int(run['run_attempt'])))


def evaluate(run):
    if run is None or run['status'] != 'completed':
        return 'wait'
    if run['conclusion'] != 'success':
        raise ValueError('latest push CI failed: run='+str(run['id'])+' conclusion='+str(run['conclusion']))
    return 'pass'


WORKFLOWS = ('backend-ci.yml', 'security-scan.yml')


def api(endpoint):
    return json.loads(subprocess.check_output(['gh', 'api', endpoint], timeout=45))


def latest(repository, sha, workflow):
    path = f'repos/{repository}/actions/workflows/{workflow}/runs'
    data = api(f'{path}?branch=main&event=push&head_sha={sha}&per_page=100')
    if data['total_count'] != len(data['workflow_runs']):
        raise ValueError('incomplete workflow history')
    return select_run(data['workflow_runs'], repository, sha, workflow)


def receipts(repository, sha):
    # Query BOTH queues before deciding to wait: a failed check is terminal.
    runs = [latest(repository, sha, workflow) for workflow in WORKFLOWS]
    if 'wait' in [evaluate(run) for run in runs]:
        return None
    result = []
    for workflow, run in zip(WORKFLOWS, runs):
        detail = api(f"repos/{repository}/actions/runs/{int(run['id'])}")
        if select_run([detail], repository, sha, workflow) is None or detail['id'] != run['id']:
            raise ValueError('inconsistent push identity')
        if evaluate(detail) == 'wait' or detail['run_attempt'] != run['run_attempt']:
            return None
        receipt = {key:detail[key] for key in (
            'id','run_attempt','head_sha','head_branch','path','event','status',
            'conclusion','html_url','updated_at')}
        receipt['repository'] = repository
        result.append(receipt)
    for workflow, run in zip(WORKFLOWS, runs):
        last = latest(repository, sha, workflow)
        if evaluate(last) == 'wait' or (last['id'], last['run_attempt']) != (run['id'], run['run_attempt']):
            return None
    ci, security = result
    ci['security_scan'] = security
    return ci


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('--repository', default=load_identity()['repository'])
    p.add_argument('--sha', required=True)
    p.add_argument('--output', required=True)
    p.add_argument('--timeout', type=int, default=1800)
    a = p.parse_args()
    if a.repository != load_identity()['repository'] or not re.fullmatch('[a-f0-9]{40}', a.sha):
        p.error('invalid release source')
    output = Path(a.output)
    start = time.monotonic()
    while time.monotonic()-start < a.timeout:
        receipt = receipts(a.repository, a.sha)
        if receipt is not None:
            output.parent.mkdir(parents=True, exist_ok=True)
            with output.open('x') as f:
                f.write(json.dumps(receipt, indent=2)+'\n')
            print('CI_GATE_PASS run='+str(receipt['id'])+' attempt='+str(receipt['run_attempt'])
                  +' source='+a.sha+' security='+str(receipt['security_scan']['id']))
            return
        time.sleep(15)
    raise TimeoutError('main push CI or Security Scan is not complete; no publication')


if __name__ == '__main__':
    main()
