#!/usr/bin/env python3
"""Seal verified draft assets and compare GitHub metadata or native QA files."""
import hashlib
import json
import os
import pathlib
import sys


def seal(directory, subjects):
    # The asset set and checksums have already been verified against the receipt.
    assets = {}
    for line in subjects.read_text(encoding='utf-8').splitlines():
        digest, name = line.split('  ', 1)
        assets[name] = {
            'size': (directory / name).stat().st_size,
            'digest': 'sha256:' + digest.lower(),
        }
    print(json.dumps(assets, separators=(',', ':')))


def verify_remote(listing, assets):
    remote = json.loads(listing.read_text(encoding='utf-8'))
    if not assets or len(remote) != len(assets) or {a['name'] for a in remote} != assets.keys():
        sys.exit('remote draft asset set differs from reviewed local bytes')
    for entry in remote:
        expected = assets[entry['name']]
        if (entry.get('state') != 'uploaded' or entry.get('size') != expected['size']
                or entry.get('digest') != expected['digest']):
            sys.exit('remote draft asset changed or lacks a server digest: ' + entry['name'])
    print('remote draft asset digests: PASS')


def verify_files(directory, assets, names):
    if not names or {path.name for path in directory.iterdir()} != set(names):
        sys.exit('native signing QA asset set differs from requested files')
    for name in names:
        path = directory / name
        expected = assets[name]
        with path.open('rb') as stream:
            hasher = hashlib.sha256()
            for chunk in iter(lambda: stream.read(1024 * 1024), b''):
                hasher.update(chunk)
            digest = hasher.hexdigest()
        if path.stat().st_size != expected['size'] or 'sha256:' + digest != expected['digest']:
            sys.exit('native signing QA asset differs from reviewed local bytes: ' + name)
    print('native signing QA asset digests: PASS')


if __name__ == '__main__':
    mode, path, *args = sys.argv[1:]
    path = pathlib.Path(path)
    if mode == 'seal':
        seal(path, pathlib.Path(args[0]))
    elif mode == 'verify':
        verify_remote(path, json.loads(os.environ['REVIEWED_ASSETS']))
    elif mode == 'verify-files':
        verify_files(path, json.loads(os.environ['REVIEWED_ASSETS']), args)
    else:
        sys.exit('expected seal, verify, or verify-files')
