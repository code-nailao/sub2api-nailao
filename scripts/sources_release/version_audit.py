#!/usr/bin/env python3
"""Observe public release metadata for one fixed Main version."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import signal
import sys
from urllib.parse import urlencode

from version_audit_http import DIGEST, TOTAL_SECONDS, PublicReleaseAPI, Unavailable, parse_json

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / 'scripts'))
sys.path.insert(0, str(ROOT / '.github' / 'release-tools'))
from clean_components import DEFAULT, VALID_SCOPES, parse_scope_manifest
from sources_baseline import load_identity

SHA = re.compile(r'[a-f0-9]{40}')
HASH = re.compile(r'[a-f0-9]{64}')
NUMERIC_ID = re.compile(r'[1-9][0-9]*')
VERSION = re.compile(r'v?[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}')
VERSION_PATH = 'backend/cmd/server/VERSION'
SCOPE_PATH = '.github/release-tools/component-scopes.json'
CANDIDATE = 'release-candidate.yml'
PUBLISH = 'release.yml'
ARTIFACTS = ('build-manifest.json', 'release-images.json', 'core-source.tar.gz')
ASSET_LIMITS = {'build-manifest.json': 256 * 1024, 'release-images.json': 16 * 1024}
RUN_STATUSES = {'queued', 'in_progress', 'requested', 'waiting', 'pending', 'completed'}


class Drift(Exception):
    """Observed metadata conflicts with the fixed release identity."""


def require(condition, reason):
    if not condition:
        raise Drift(reason)


def valid(pattern, value):
    return isinstance(value, str) and pattern.fullmatch(value) is not None


def tag_commit(api, tag):
    ref = api.object('/git/ref/tags/' + tag, optional=True)
    if ref is None:
        return None
    if ref.get('ref') != 'refs/tags/' + tag:
        raise Unavailable('tag_identity_unverified')
    obj = ref['object']
    # Annotated tags can point to other tags. Bound the number of dereferences.
    for hops in range(4):
        sha = obj['sha']
        if not valid(SHA, sha):
            raise Unavailable('tag_identity_unverified')
        if obj['type'] == 'commit':
            return sha
        require(obj['type'] == 'tag', 'tag_does_not_point_to_commit')
        if hops == 3:
            break
        obj = api.object('/git/tags/' + sha)['object']
    raise Unavailable('tag_chain_limit')


def main_commit(api):
    ref = api.object('/git/ref/heads/main')
    if ref.get('ref') != 'refs/heads/main' or ref['object']['type'] != 'commit' or not valid(SHA, ref['object']['sha']):
        raise Unavailable('main_identity_unverified')
    return ref['object']['sha']


def scope_at(api, sha, version):
    raw = api.contents(SCOPE_PATH, sha, limit=32 * 1024, optional=True)
    if raw is None:
        return DEFAULT  # Legacy publishers always required both components.
    try:
        scopes = parse_scope_manifest(parse_json(raw))
    except (TypeError, ValueError) as err:
        raise Drift('invalid_component_scope_at_source') from err
    return tuple(scopes['releases'][version]) if version in scopes['releases'] else None


def matching_runs(api, workflow, branch, sha):
    query = urlencode({'head_sha': sha, 'branch': branch, 'event': 'push', 'per_page': 10})
    data = api.object(f'/actions/workflows/{workflow}/runs?{query}')
    records = data['workflow_runs']
    if not isinstance(records, list) or data['total_count'] != len(records) or len(records) > 10:
        raise Unavailable('incomplete_workflow_list')
    for row in records:
        if (row['head_sha'] != sha or row['head_branch'] != branch
                or row['path'] != '.github/workflows/' + workflow or row['event'] != 'push'
                or row['head_repository']['full_name'] != api.repo or row['repository']['full_name'] != api.repo
                or type(row['id']) is not int or row['id'] <= 0 or type(row['run_attempt']) is not int
                or row['run_attempt'] <= 0 or row['status'] not in RUN_STATUSES):
            raise Unavailable('workflow_identity_unverified')
    return records


def candidate_state(api, sha):
    runs = matching_runs(api, CANDIDATE, 'main', sha)
    if len(runs) > 1:
        raise Unavailable('candidate_run_ambiguous')
    if not runs:
        return 'absent'
    run = runs[0]
    if run['status'] != 'completed':
        return 'building'
    if run['conclusion'] != 'success':
        return 'failed'
    result = api.object(f"/actions/runs/{run['id']}/artifacts?per_page=25")
    entries = result['artifacts']
    if not isinstance(entries, list) or len(entries) > 25 or len(entries) != result['total_count']:
        raise Unavailable('incomplete_candidate_artifact_list')
    wanted = f"sources-candidate-{sha}-{run['run_attempt']}"
    found = [item for item in entries if item['name'] == wanted]
    if not found:
        return 'artifact_missing'
    if len(found) != 1:
        raise Unavailable('candidate_artifact_ambiguous')
    artifact = found[0]
    if artifact['expired'] is True:
        return 'expired'
    if (artifact['expired'] is not False or type(artifact['id']) is not int or artifact['id'] <= 0
            or type(artifact['size_in_bytes']) is not int or artifact['size_in_bytes'] <= 0
            or not valid(DIGEST, artifact['digest'])):
        raise Unavailable('candidate_artifact_unverified')
    return 'ready'


def release_assets(api, release):
    release_id = release['id']
    if type(release_id) is not int or release_id <= 0:
        raise Unavailable('release_identity_unverified')
    headers, records = api.metadata(f'/releases/{release_id}/assets?per_page=50')
    if (not isinstance(records, list) or len(records) > 50
            or 'rel="next"' in headers.get('Link', '')):
        raise Unavailable('incomplete_release_asset_list')
    selected = {}
    for item in records:
        name = item['name']
        if name in ARTIFACTS and item['state'] == 'uploaded':
            require(name not in selected, 'duplicate_release_asset')
            if type(item['id']) is not int or item['id'] <= 0 or type(item['size']) is not int or item['size'] < 0:
                raise Unavailable('release_asset_identity_unverified')
            selected[name] = item
    return selected


def asset_digest(item):
    value = item.get('digest')
    if not valid(DIGEST, value):
        raise Unavailable('release_asset_digest_unavailable')
    return value


def release_manifest(api, asset, name):
    limit = ASSET_LIMITS[name]
    if asset['size'] > limit:
        raise Unavailable('manifest_size_limit')
    content = api.asset_bytes(asset['id'], limit)
    digest = 'sha256:' + hashlib.sha256(content).hexdigest()
    require(asset['size'] == len(content) and asset_digest(asset) == digest, 'manifest_asset_digest_differs')
    try:
        value = parse_json(content)
    except ValueError as err:
        raise Drift('invalid_release_manifest') from err
    require(isinstance(value, dict), 'invalid_release_manifest')
    return value, digest.removeprefix('sha256:')


def verify_release(api, assets, sha, tag, pinned):
    build, build_hash = release_manifest(api, assets['build-manifest.json'], 'build-manifest.json')
    images, _ = release_manifest(api, assets['release-images.json'], 'release-images.json')
    version = tag[1:]
    for manifest in (build, images):
        require(type(manifest.get('schema')) is int and manifest['schema'] == 1
                and manifest.get('version') == version and manifest.get('source_commit') == sha,
                'manifest_source_or_version_differs')
    require(build.get('component') == 'sources-core' and build.get('platform') == 'linux/amd64'
            and build.get('production_access') is False and images.get('build_manifest_sha256') == build_hash,
            'build_manifest_identity_differs')
    files = build.get('files')
    expected = files.get('core-source.tar.gz') if isinstance(files, dict) else None
    require(valid(HASH, expected), 'source_archive_digest_missing_from_manifest')
    archive = assets['core-source.tar.gz']
    require(archive['size'] > 0 and asset_digest(archive) == 'sha256:' + expected, 'source_archive_digest_differs')
    scope = images.get('publication_scope', list(DEFAULT))
    require(isinstance(scope, list) and tuple(scope) in VALID_SCOPES
            and (pinned is None or pinned == tuple(scope)), 'release_scope_differs')
    if 'candidate' in build:
        candidate = build['candidate']
        expected = {'repository': api.repo, 'event': 'push', 'workflow': '.github/workflows/' + CANDIDATE,
                    'ref': 'refs/heads/main', 'sha': sha, 'version': version, 'scope': scope,
                    'run_id': build.get('ci_run_id'), 'run_attempt': build.get('ci_run_attempt')}
        require(isinstance(candidate, dict) and all(candidate.get(k) == v for k, v in expected.items())
                and all(valid(NUMERIC_ID, expected[key]) for key in ('run_id', 'run_attempt')),
                'candidate_manifest_identity_differs')
    fields = images.get('images')
    require(isinstance(fields, dict) and set(fields) == set(scope), 'release_receipt_components_differ')
    for name in scope:
        entry = fields[name]
        require(isinstance(entry, dict) and entry.get('source_commit') == sha and entry.get('tag') == tag
                and entry.get('repository') == api.images[name] and entry.get('platform') == 'linux/amd64'
                and valid(DIGEST, entry.get('digest')), 'image_receipt_identity_differs')
    return scope, fields, 'recorded' if 'candidate' in build else None


def observe(api, report):
    repo = api.object()
    if repo.get('full_name') != api.repo or repo.get('private') is not False:
        raise Unavailable('public_repository_unverified')
    tag, version = report['tag'], report['version']
    tagged = tag_commit(api, tag)
    release = api.object('/releases/tags/' + tag, optional=True)
    if release is not None:
        require(tagged is not None, 'release_has_no_fixed_tag')
        require(release.get('tag_name') == tag and release.get('draft') is False
                and release.get('prerelease') is False, 'release_identity_differs')
    sha = tagged or main_commit(api)
    report['source_commit'] = tagged
    raw_version = api.contents(VERSION_PATH, sha, limit=64, optional=True)
    if raw_version is None or raw_version.strip() != version.encode('ascii'):
        if tagged is not None:
            raise Drift('tagged_version_differs')
        return 'missing', 'fixed_tag_absent'
    report['source_commit'] = sha
    pinned = scope_at(api, sha, version)
    report['components'] = list(pinned or DEFAULT)
    if release is not None:
        assets = release_assets(api, release)
        report['missing_assets'] = [name for name in ARTIFACTS if name not in assets]
        if not report['missing_assets']:
            scope, fields, report['candidate'] = verify_release(api, assets, sha, tag, pinned)
            report['components'] = scope
            for name in scope:
                digest = api.image_digest(name, tag)
                if digest is None:
                    report['missing_images'].append(name)
                else:
                    require(digest == fields[name]['digest'], 'fixed_image_digest_differs')
            if report['missing_images']:
                return 'missing', 'fixed_image_absent'
            if tag_commit(api, tag) != tagged:
                raise Unavailable('tag_changed_during_audit')
            return 'consistent', 'fixed_release_matches'

    runs = matching_runs(api, PUBLISH, tag, sha) if tagged is not None else []
    if any(run['status'] != 'completed' for run in runs):
        return 'publishing', 'fixed_tag_publish_active'
    if release is not None:
        return 'missing', 'required_release_assets_absent'
    if runs:
        return 'missing', 'release_record_absent_after_publish_run'
    if any(api.image_digest(name, tag) is not None for name in report['components']):
        return 'missing', 'release_record_absent_with_fixed_image'
    report['candidate'] = candidate_state(api, sha)
    if report['candidate'] == 'ready':
        if tag_commit(api, tag) != tagged or (tagged is None and main_commit(api) != sha):
            raise Unavailable('source_changed_during_audit')
        return 'prepared', 'verified_candidate_metadata'
    return 'missing', 'release_record_absent'


def audit(api, version):
    if not valid(VERSION, version):
        raise ValueError('an explicit numeric release version is required')
    version = version.removeprefix('v')
    report = {'schema': 1, 'version': version, 'tag': 'v' + version, 'source_commit': None,
              'components': [], 'missing_assets': [], 'missing_images': [], 'candidate': None}
    try:
        state, reason = observe(api, report)
    except Drift as err:
        state, reason = 'drift', str(err)
    except Unavailable as err:
        state, reason = 'unavailable', str(err)
    except (KeyError, TypeError, ValueError, AttributeError):
        state, reason = 'unavailable', 'unexpected_public_metadata'
    return {**report, 'state': state, 'reason': reason}


def deadline_reached(_signal, _frame):
    raise Unavailable('audit_deadline_exceeded')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('version', help='fixed version, such as v0.2.100')
    args = parser.parse_args()
    if not valid(VERSION, args.version):
        parser.error('an explicit numeric release version is required')
    api = PublicReleaseAPI(load_identity(), os.environ.get('GH_TOKEN'))
    signal.signal(signal.SIGALRM, deadline_reached)
    signal.setitimer(signal.ITIMER_REAL, TOTAL_SECONDS)
    try:
        report = audit(api, args.version)
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
    # Observation only. Expected release states are reported without changing
    # the result of a build or publication job.
    print(json.dumps(report, sort_keys=True))


if __name__ == '__main__':
    main()
