"""Bounded public GitHub and GHCR reads for the release version audit."""
from dataclasses import dataclass
from email.message import Message
import json
from http.client import HTTPException
import re
import time
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

from verify_bundle import unique_fields

ORIGIN = 'https://api.github.com'
REGISTRY = 'https://ghcr.io'
ASSET_HOSTS = {'objects.githubusercontent.com', 'release-assets.githubusercontent.com'}
REDIRECT_CODES = {301, 302, 303, 307, 308}
API_BYTES = 1024 * 1024
MAX_REQUESTS = 32
REQUEST_SECONDS = 8
TOTAL_SECONDS = 90
DIGEST = re.compile(r'sha256:[a-f0-9]{64}')
MANIFEST_MEDIA_TYPES = ', '.join((
    'application/vnd.oci.image.index.v1+json',
    'application/vnd.docker.distribution.manifest.list.v2+json',
    'application/vnd.oci.image.manifest.v1+json',
    'application/vnd.docker.distribution.manifest.v2+json',
))


class Unavailable(Exception):
    """A complete, trustworthy observation could not be obtained."""


@dataclass(frozen=True)
class Reply:
    status: int
    headers: Message
    body: bytes = b''


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        # Do not forward GitHub credentials to an asset host (or any redirect).
        return None


def parse_json(value):
    return json.loads(value, object_pairs_hook=unique_fields)


class PublicReleaseAPI:
    def __init__(self, identity, token=None, *, open_request=None, clock=time.monotonic):
        self.repo = identity['repository']
        self.images = identity['images']
        self.token = token
        self.open_request = open_request or build_opener(NoRedirect()).open
        self.requests = 0
        self.clock = clock
        self.deadline = clock() + TOTAL_SECONDS

    def request(self, url, *, headers=None, limit=API_BYTES, head=False, service='github'):
        if self.requests >= MAX_REQUESTS:
            raise Unavailable('request_budget_exhausted')
        remaining = self.deadline - self.clock()
        if remaining <= 0:
            raise Unavailable('audit_deadline_exceeded')
        self.requests += 1
        req = Request(url, headers={'User-Agent': 'sources-release-version-audit', 'Cache-Control': 'no-cache',
                                    **(headers or {})}, method='HEAD' if head else 'GET')
        try:
            with self.open_request(req, timeout=min(REQUEST_SECONDS, remaining)) as response:
                body = response.read(limit + 1) if not head and response.status == 200 else b''
                if len(body) > limit:
                    raise Unavailable('response_size_limit')
                reply = Reply(response.status, response.headers, body)
        except HTTPError as err:
            # Never print API errors. Redirect URLs and raw text may be private.
            err.close()
            reply = Reply(err.code, err.headers)
        except (URLError, OSError, HTTPException) as err:
            raise Unavailable(service + '_query_failed') from err
        if self.clock() >= self.deadline:
            raise Unavailable('audit_deadline_exceeded')
        return reply

    @staticmethod
    def check(response, service='github', *, optional=False):
        if response.status == 200:
            return response
        if optional and response.status == 404:
            return None
        raise Unavailable(service + '_query_failed')

    def github(self, path='', *, optional=False, limit=API_BYTES, accept='application/vnd.github+json'):
        headers = {'Accept': accept}
        # Release lists and assets use anonymous reads so drafts and
        # other non-public release metadata cannot enter the observation.
        if self.token and path.startswith('/actions/'):
            headers['Authorization'] = 'Bearer ' + self.token
        return self.check(self.request(f'{ORIGIN}/repos/{self.repo}{path}', headers=headers, limit=limit),
                          optional=optional)

    def metadata(self, path='', *, optional=False):
        response = self.github(path, optional=optional)
        if response is None:
            return None
        try:
            value = parse_json(response.body)
        except ValueError as err:
            raise Unavailable('github_invalid_response') from err
        return response.headers, value

    def object(self, path='', *, optional=False):
        response = self.metadata(path, optional=optional)
        if response is None:
            return None
        _, body = response
        if not isinstance(body, dict):
            raise Unavailable('github_invalid_response')
        return body

    def contents(self, path, sha, *, limit, optional=False):
        query = urlencode({'ref': sha})
        response = self.github(f'/contents/{path}?{query}', optional=optional, limit=limit,
                               accept='application/vnd.github.raw+json')
        return None if response is None else response.body

    def asset_bytes(self, asset_id, limit):
        response = self.request(f'{ORIGIN}/repos/{self.repo}/releases/assets/{asset_id}',
                                headers={'Accept': 'application/octet-stream'}, limit=limit)
        if response.status in REDIRECT_CODES:
            location = response.headers.get('Location', '')
            try:
                parsed = urlsplit(location)
                if (parsed.scheme != 'https' or parsed.netloc not in ASSET_HOSTS
                        or parsed.fragment or not parsed.path):
                    raise ValueError
            except ValueError as err:
                raise Unavailable('asset_redirect_unverified') from err
            response = self.request(location, limit=limit)
        # Once an uploaded asset was enumerated, a failed GET is indeterminate
        # (including 404). It must never become a fresh asset absence finding.
        return self.check(response).body

    def image_digest(self, component, tag):
        name = self.images[component].removeprefix('ghcr.io/')
        query = urlencode({'service': 'ghcr.io', 'scope': f'repository:{name}:pull'})
        response = self.check(self.request(f'{REGISTRY}/token?{query}', limit=8192, service='registry'),
                              service='registry')
        try:
            token = parse_json(response.body)['token']
            if not isinstance(token, str) or not re.fullmatch(r'[A-Za-z0-9._~+/=-]+', token):
                raise ValueError
        except (KeyError, TypeError, ValueError) as err:
            raise Unavailable('registry_invalid_token') from err
        response = self.check(self.request(f'{REGISTRY}/v2/{name}/manifests/{tag}', head=True, service='registry',
                                           headers={'Accept': MANIFEST_MEDIA_TYPES, 'Authorization': 'Bearer ' + token}),
                              service='registry', optional=True)
        if response is None:
            return None
        digest = response.headers.get('Docker-Content-Digest', '')
        if not DIGEST.fullmatch(digest):
            raise Unavailable('registry_digest_unavailable')
        return digest
