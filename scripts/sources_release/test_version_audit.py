import hashlib
import io
import json
from email.message import Message
from urllib.error import HTTPError, URLError
import unittest
from unittest.mock import patch

import version_audit_http as transport
from version_audit import audit, CANDIDATE, PUBLISH

REPO = 'fixture/project'
SOURCE = 'a' * 40
OTHER = 'b' * 40
VERSION = '0.2.157'
TAG = 'v' + VERSION
IMAGES = {name: f'ghcr.io/fixture/{name}' for name in ('main', 'portal')}
MAIN_DIGEST = 'sha256:' + 'c' * 64
PORTAL_DIGEST = 'sha256:' + 'd' * 64
ARCHIVE_DIGEST = 'sha256:' + 'e' * 64
GH = transport.ORIGIN + '/repos/' + REPO
RUNS = '/actions/workflows/{workflow}/runs?head_sha=' + SOURCE + '&branch={branch}&event=push&per_page=10'
TAG_REF = '/git/ref/tags/' + TAG
MAIN_REF = '/git/ref/heads/main'
RELEASE = '/releases/tags/' + TAG
ASSETS = '/releases/1/assets?per_page=50'
ASSET_CDN = 'https://release-assets.githubusercontent.com/fixture'


class Fixture:
    def __init__(self, *, scope=('main',), pinned=True, scoped_source=True):
        self.routes = {}
        self.calls = []
        self.http = transport.PublicReleaseAPI({'repository': REPO, 'images': IMAGES}, 'github-fixture',
                                               open_request=self.open)
        self.gh('', {'full_name': REPO, 'private': False})
        self.ref(TAG_REF, 'refs/tags/' + TAG)
        self.ref(MAIN_REF, 'refs/heads/main')
        self.content('backend/cmd/server/VERSION', VERSION.encode() + b'\n')
        self.scopes_path = '.github/release-tools/component-scopes.json'
        scopes = {'schema': 1, 'default': ['main', 'portal'], 'releases': {VERSION: list(scope)} if pinned else {}}
        self.content(self.scopes_path, scopes, status=200 if scoped_source else 404)
        self.gh(RELEASE, {'id': 1, 'tag_name': TAG, 'draft': False, 'prerelease': False})
        self.build = {
            'schema': 1, 'source_commit': SOURCE, 'version': VERSION, 'component': 'sources-core',
            'platform': 'linux/amd64', 'production_access': False,
            'ci_run_id': '25', 'ci_run_attempt': '2', 'files': {'core-source.tar.gz': ARCHIVE_DIGEST[7:]},
        }
        self.build['candidate'] = {
            'repository': REPO, 'event': 'push', 'workflow': '.github/workflows/' + CANDIDATE,
            'ref': 'refs/heads/main', 'sha': SOURCE, 'version': VERSION, 'scope': list(scope),
            'run_id': '25', 'run_attempt': '2',
        }
        self.receipt = {'schema': 1, 'source_commit': SOURCE, 'version': VERSION, 'images': {}}
        if scope != ('main', 'portal'):
            self.receipt['publication_scope'] = list(scope)
        for component in ('main', 'portal'):
            digest = MAIN_DIGEST if component == 'main' else PORTAL_DIGEST
            if component in scope:
                self.receipt['images'][component] = {
                    'repository': IMAGES[component], 'tag': TAG, 'digest': digest,
                    'source_commit': SOURCE, 'platform': 'linux/amd64',
                }
            self.image(component, digest if component in scope else None)
        self.refresh_assets()
        self.runs(PUBLISH, TAG, [])
        self.runs(CANDIDATE, 'main', [])

    def open(self, request, *, timeout):
        url = request.full_url
        method = request.get_method()
        self.calls.append((method, url, dict(request.header_items())))
        if (method, url) not in self.routes:
            raise AssertionError(f'unexpected read: {method} {url}')
        status, headers, content = self.routes[(method, url)]
        if isinstance(status, Exception):
            raise status
        response = io.BytesIO(content)
        response.status = status
        response.headers = Message()
        for key, value in headers.items():
            response.headers[key] = value
        if status != 200:
            raise HTTPError(url, status, '', response.headers, response)
        return response

    def route(self, url, body=b'', *, status=200, headers=None, method='GET'):
        content = body if isinstance(body, bytes) else json.dumps(body).encode()
        self.routes[(method, url)] = status, headers or {}, content

    def gh(self, path, body=b'', **kwargs):
        self.route(GH + path, body, **kwargs)

    def ref(self, path, name, sha=SOURCE, kind='commit'):
        self.gh(path, {'ref': name, 'object': {'type': kind, 'sha': sha}})

    def content(self, path, body, **kwargs):
        self.gh('/contents/' + path + '?ref=' + SOURCE, body, **kwargs)

    def image(self, name, digest, status=None):
        repository = 'fixture/' + name
        self.route(f'https://ghcr.io/token?service=ghcr.io&scope=repository%3A{repository.replace("/", "%2F")}%3Apull',
                   {'token': 'anonymous-fixture'})
        self.route(f'https://ghcr.io/v2/{repository}/manifests/{TAG}', method='HEAD',
                   status=status or (200 if digest else 404),
                   headers={'Docker-Content-Digest': digest} if digest else {})

    def refresh_assets(self, *, missing=(), archive_digest=ARCHIVE_DIGEST):
        build = json.dumps(self.build).encode()
        build_hash = hashlib.sha256(build).hexdigest()
        self.receipt['build_manifest_sha256'] = build_hash
        receipt = json.dumps(self.receipt).encode()
        payloads = {'build-manifest.json': build, 'release-images.json': receipt}
        self.assets = []
        for id_, (name, raw) in enumerate(payloads.items(), 2):
            if name in missing:
                continue
            self.assets.append({'name': name, 'id': id_, 'state': 'uploaded', 'size': len(raw),
                                'digest': 'sha256:' + hashlib.sha256(raw).hexdigest()})
            # Exercise the actual redirect handling and token confinement.
            self.gh(f'/releases/assets/{id_}', status=302, headers={'Location': f'{ASSET_CDN}/{id_}'})
            self.route(f'{ASSET_CDN}/{id_}', raw)
        if 'core-source.tar.gz' not in missing:
            self.assets.append({'name': 'core-source.tar.gz', 'id': 4, 'state': 'uploaded', 'size': 6,
                                'digest': archive_digest})
        self.gh(ASSETS, self.assets)

    def run(self, workflow, branch, *, status='completed', conclusion='success'):
        return {
            'id': 25, 'run_attempt': 2, 'head_sha': SOURCE, 'head_branch': branch,
            'path': '.github/workflows/' + workflow, 'event': 'push', 'head_repository': {'full_name': REPO},
            'repository': {'full_name': REPO}, 'status': status, 'conclusion': conclusion,
        }

    def runs(self, workflow, branch, records):
        self.gh(RUNS.format(workflow=workflow, branch=branch), {'total_count': len(records), 'workflow_runs': records})

    def prepared(self, *, expired=False):
        self.gh(TAG_REF, status=404)
        self.gh(RELEASE, status=404)
        self.image('main', None)
        self.runs(CANDIDATE, 'main', [self.run(CANDIDATE, 'main')])
        self.gh('/actions/runs/25/artifacts?per_page=25', {
            'total_count': 1, 'artifacts': [{'id': 3, 'name': 'sources-candidate-' + SOURCE + '-2', 'expired': expired,
                                             'size_in_bytes': 6, 'digest': 'sha256:' + 'f' * 64}],
        })

    def audit(self):
        return audit(self.http, TAG)


class VersionAuditTests(unittest.TestCase):
    def test_annotated_tag_main_only_and_credentials_stay_on_expected_hosts(self):
        fake = Fixture()
        fake.ref(TAG_REF, 'refs/tags/' + TAG, sha=OTHER, kind='tag')
        fake.gh('/git/tags/' + OTHER, {'object': {'type': 'commit', 'sha': SOURCE}})
        result = fake.audit()
        self.assertEqual(result, {'schema': 1, 'version': VERSION, 'tag': TAG, 'source_commit': SOURCE,
                                  'components': ['main'], 'missing_assets': [], 'missing_images': [],
                                  'candidate': 'recorded', 'state': 'consistent', 'reason': 'fixed_release_matches'})
        for verb, url, headers in fake.calls:
            if url.startswith(GH):
                self.assertNotIn('Authorization', headers)
                self.assertEqual(verb, 'GET')
            elif url.startswith(ASSET_CDN):
                self.assertNotIn('Authorization', headers)
            else:
                self.assertNotIn('portal', url)
                self.assertNotEqual(headers.get('Authorization'), 'Bearer github-fixture')
                if verb == 'HEAD':
                    self.assertEqual(headers.get('Authorization'), 'Bearer anonymous-fixture')
        self.assertFalse(any(url.endswith('/releases/assets/4') for _, url, _ in fake.calls))

    def test_both_components_and_manual_main_scope_for_unpinned_version(self):
        for scope, source_has_scopes in ((('main', 'portal'), False), (('main',), True)):
            with self.subTest(scope=scope):
                fake = Fixture(scope=scope, pinned=False, scoped_source=source_has_scopes)
                result = fake.audit()
                self.assertEqual('consistent', result['state'])
                self.assertEqual(list(scope), result['components'])
                self.assertEqual(len(scope), sum(verb == 'HEAD' for verb, _, _ in fake.calls))

    def test_prepared_checks_exact_candidate_without_downloading_it(self):
        fake = Fixture()
        fake.prepared()
        result = fake.audit()
        self.assertEqual(('prepared', 'ready', SOURCE), (result['state'], result['candidate'], result['source_commit']))
        self.assertFalse(any('/zip' in url for _, url, _ in fake.calls))
        actions = [headers for _, url, headers in fake.calls if '/actions/' in url]
        self.assertTrue(actions)
        self.assertTrue(all(headers.get('Authorization') == 'Bearer github-fixture' for headers in actions))

        fake = Fixture()
        fake.prepared(expired=True)
        result = fake.audit()
        self.assertEqual(('missing', 'expired'), (result['state'], result['candidate']))

    def test_active_exact_tag_workflow_distinguishes_incomplete_release(self):
        fake = Fixture()
        fake.refresh_assets(missing=('core-source.tar.gz',))
        row = fake.run(PUBLISH, TAG, status='in_progress', conclusion=None)
        fake.runs(PUBLISH, TAG, [row])
        self.assertEqual('publishing', fake.audit()['state'])

        fake = Fixture()
        fake.gh(RELEASE, status=404)
        fake.runs(PUBLISH, TAG, [dict(row, head_sha=OTHER)])
        self.assertEqual('unavailable', fake.audit()['state'])

    def test_missing_asset_and_missing_registry_tag_are_distinct(self):
        fake = Fixture()
        fake.refresh_assets(missing=('core-source.tar.gz',))
        result = fake.audit()
        self.assertEqual(('missing', ['core-source.tar.gz']), (result['state'], result['missing_assets']))
        fake = Fixture(scope=('main', 'portal'))
        fake.image('portal', None)
        result = fake.audit()
        self.assertEqual(('missing', ['portal']), (result['state'], result['missing_images']))

    def test_fixed_tag_and_manifest_drift_have_specific_findings(self):
        def changed_candidate(fake):
            fake.build['candidate']['sha'] = OTHER
            fake.refresh_assets()

        def changed_scope(fake):
            fake.content(fake.scopes_path, {'schema': 1, 'default': ['main', 'portal'],
                                            'releases': {VERSION: ['main', 'portal']}})

        for reason, change in (
            ('tagged_version_differs', lambda f: f.content('backend/cmd/server/VERSION', b'1.0.0')),
            ('release_has_no_fixed_tag', lambda f: f.gh(TAG_REF, status=404)),
            ('release_scope_differs', changed_scope),
            ('release_scope_differs', lambda f: f.content(f.scopes_path, b'', status=404)),
            ('manifest_asset_digest_differs', lambda f: f.route(ASSET_CDN + '/2', b'changed')),
            ('source_archive_digest_differs', lambda f: f.refresh_assets(archive_digest=PORTAL_DIGEST)),
            ('candidate_manifest_identity_differs', changed_candidate),
            ('fixed_image_digest_differs', lambda f: f.image('main', PORTAL_DIGEST)),
        ):
            with self.subTest(reason=reason):
                fake = Fixture()
                change(fake)
                result = fake.audit()
                self.assertEqual(('drift', reason), (result['state'], result['reason']))

    def test_github_limit_network_timeout_and_registry_denial_are_unavailable(self):
        for code in (403, 429, URLError(TimeoutError())):
            with self.subTest(code=code):
                fake = Fixture()
                fake.gh(ASSETS, status=code)
                result = fake.audit()
                self.assertEqual(('unavailable', 'github_query_failed', []),
                                 (result['state'], result['reason'], result['missing_assets']))
        fake = Fixture()
        fake.image('main', None, status=403)
        result = fake.audit()
        self.assertEqual(('unavailable', 'registry_query_failed', []),
                         (result['state'], result['reason'], result['missing_images']))

    def test_truncated_assets_and_unavailable_already_listed_asset_are_indeterminate(self):
        fake = Fixture()
        fake.gh(ASSETS, [], headers={'Link': '<page2>; rel="next"'})
        self.assertEqual('incomplete_release_asset_list', fake.audit()['reason'])
        fake = Fixture()
        fake.route(ASSET_CDN + '/2', status=404)
        result = fake.audit()
        self.assertEqual(('unavailable', []), (result['state'], result['missing_assets']))

    def test_manifest_size_and_request_count_are_bounded(self):
        fake = Fixture()
        fake.assets[0]['size'] = 10**7
        fake.gh(ASSETS, fake.assets)
        self.assertEqual('manifest_size_limit', fake.audit()['reason'])
        self.assertFalse(any('/releases/assets/' in url for _, url, _ in fake.calls))
        fake = Fixture()
        fake.route(ASSET_CDN + '/2', b'x' * (256 * 1024 + 1))
        self.assertEqual('response_size_limit', fake.audit()['reason'])
        fake = Fixture()
        with patch.object(transport, 'MAX_REQUESTS', 2):
            self.assertEqual('request_budget_exhausted', fake.audit()['reason'])
        self.assertEqual(2, len(fake.calls))

    def test_network_timeout_uses_remaining_budget_and_discards_late_reply(self):
        fake = Fixture()
        fake.http.deadline = 1.0
        fake.http.clock = lambda: 0.7

        def late_reply(request, *, timeout):
            self.assertAlmostEqual(0.3, timeout)
            fake.http.clock = lambda: 1.1
            return fake.open(request, timeout=timeout)

        fake.http.open_request = late_reply
        result = fake.audit()
        self.assertEqual(('unavailable', 'audit_deadline_exceeded'), (result['state'], result['reason']))
        self.assertEqual(1, len(fake.calls))

    def test_redirect_is_restricted_and_observation_is_bound_to_stable_tag(self):
        fake = Fixture()
        fake.gh('/releases/assets/2', status=302, headers={'Location': 'https://example.com/synthetic'})
        self.assertEqual('asset_redirect_unverified', fake.audit()['reason'])
        self.assertFalse(any('example.com' in url for _, url, _ in fake.calls))
        fake = Fixture()
        read_image = fake.http.image_digest

        def replaced_tag(*args):
            fake.ref(TAG_REF, 'refs/tags/' + TAG, sha=OTHER)
            return read_image(*args)

        with patch.object(fake.http, 'image_digest', side_effect=replaced_tag):
            self.assertEqual('tag_changed_during_audit', fake.audit()['reason'])

    def test_fixed_version_input_required(self):
        fake = Fixture()
        for version in ('latest', 'main', '0.2.157/extra', ''):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, 'explicit'):
                audit(fake.http, version)
        self.assertEqual([], fake.calls)


if __name__ == '__main__':
    unittest.main()
