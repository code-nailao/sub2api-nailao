#!/usr/bin/env python3
"""Verify the exact CI input set. Publication receipts belong outside this root."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from sources_baseline import load_baseline


def sha256(path):
    with Path(path).open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def unique_fields(pairs):
    fields = dict(pairs)
    if len(fields) != len(pairs):
        raise ValueError('duplicate bundle manifest field')
    return fields


def verify_file_set(root, files, manifest_name):
    root = Path(root)
    actual = set()
    pending = [root]
    while pending:
        with os.scandir(pending.pop()) as entries:
            for entry in entries:
                if entry.is_symlink():
                    raise ValueError('bundle symlink')
                path = Path(entry.path)
                if entry.is_dir(follow_symlinks=False):
                    pending.append(path)
                elif entry.is_file(follow_symlinks=False):
                    actual.add(path.relative_to(root).as_posix())
                else:
                    raise ValueError('non-regular bundle input')
    if actual != set(files) | {manifest_name}:
        raise ValueError('bundle file set differs from manifest')
    for relative, digest in files.items():
        path = PurePosixPath(relative)
        if path.is_absolute() or '..' in path.parts or path.as_posix() != relative:
            raise ValueError('invalid bundle path')
        if not re.fullmatch('[a-f0-9]{64}', digest) or sha256(root/relative) != digest:
            raise ValueError('bundle bytes changed: '+relative)


def verify(root, expected, *, version=None):
    root = Path(root).absolute()
    # macOS /var and /tmp are system symlinks: resolve ancestors, but reject a
    # symlink at the supplied bundle root or anywhere inside the input tree.
    if root.is_symlink():
        raise ValueError('bundle root symlink')
    root = root.resolve()
    # Check the manifest itself before reading it, even on the fast failure path.
    manifest = root / 'build-manifest.json'
    if manifest.is_symlink():
        raise ValueError('bundle symlink')
    if not manifest.is_file():
        raise ValueError('non-regular bundle manifest')
    m = json.loads(manifest.read_text(), object_pairs_hook=unique_fields)
    if not isinstance(m, dict) or not re.fullmatch('[a-f0-9]{40}', expected) or m.get('source_commit') != expected:
        raise ValueError('source identity mismatch')
    if version is not None and (not re.fullmatch(r'[0-9]+\.[0-9]+\.[0-9]+', version) or m.get('version') != version):
        raise ValueError('bundle version mismatch')
    baseline = load_baseline()
    if (m.get('platform') != baseline['platform'] or m.get('upstream_commit') != baseline['commit']
            or m.get('upstream') != baseline):
        raise ValueError('platform/upstream mismatch')
    required = {'main/sub2api', 'main/Dockerfile', 'portal/sources-portal',
                'portal/Dockerfile', 'portal/homeweb/index.html', 'core-source.tar.gz'}
    if not isinstance(m.get('files'), dict) or not required.issubset(m['files']):
        raise ValueError('incomplete build bundle')
    verify_file_set(root, m['files'], 'build-manifest.json')
    print('BUNDLE_VERIFIED source='+expected+' files='+str(len(m['files'])))
    return m


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('directory')
    parser.add_argument('--sha', required=True)
    parser.add_argument('--version', help='Expected exact VERSION for local preflight')
    args = parser.parse_args()
    verify(args.directory, args.sha, version=args.version)
