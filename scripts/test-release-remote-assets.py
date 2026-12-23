#!/usr/bin/env python3
import hashlib
import json
import os
import pathlib
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[1]
SCRIPT = ROOT / 'scripts/verify-release-remote-assets.py'


class RemoteAssetTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        work = pathlib.Path(temp.name)
        self.dist = work / 'dist'
        self.dist.mkdir()
        checksums = work / 'subjects.sha256'
        files = {'native': b'reviewed', 'other': b'other platform'}
        files['checksums.txt'] = ''.join(
            f'{hashlib.sha256(data).hexdigest()}  {name}\n'
            for name, data in files.items()
        ).encode()
        for name, data in files.items():
            (self.dist / name).write_bytes(data)
        checksums.write_text(''.join(
            f'{hashlib.sha256(data).hexdigest()}  {name}\n'
            for name, data in files.items()
        ), encoding='utf-8')
        self.sealed = subprocess.check_output(['python3', str(SCRIPT), 'seal', str(self.dist), str(checksums)], text=True)
        self.assets = [
            {'name': name, 'state': 'uploaded', **metadata}
            for name, metadata in json.loads(self.sealed).items()
        ]
        self.assertEqual({entry['name'] for entry in self.assets}, set(files))
        self.listing = work / 'assets.json'
        self.native = work / 'native'
        self.native.mkdir()
        (self.native / 'native').write_bytes(files['native'])

    def run_verifier(self, *args):
        result = subprocess.run(
            ['python3', str(SCRIPT), *map(str, args)],
            env={**os.environ, 'REVIEWED_ASSETS': self.sealed},
            capture_output=True, text=True,
        )
        return result.returncode, result.stdout + result.stderr

    def test_server_digest_seal_rejects_changes_or_missing_digest(self):
        def verify():
            self.listing.write_text(json.dumps(self.assets), encoding='utf-8')
            return self.run_verifier('verify', self.listing)
        self.assertEqual(verify()[0], 0)
        for key, wrong in [('state', 'new'), ('size', 9), ('digest', None), ('digest', 'sha256:' + '0' * 64)]:
            with self.subTest(key=key, wrong=wrong):
                original = self.assets[0][key]
                self.assets[0][key] = wrong
                code, output = verify()
                self.assertNotEqual(code, 0)
                self.assertIn('remote draft asset changed', output)
                self.assets[0][key] = original
        # Duplicate names can hide a missing asset even when the count agrees.
        self.assets[-1] = dict(self.assets[0])
        code, output = verify()
        self.assertNotEqual(code, 0)
        self.assertIn('remote draft asset set differs', output)

    def test_native_qa_requires_only_the_requested_reviewed_bytes(self):
        def verify():
            return self.run_verifier('verify-files', self.native, 'native')
        self.assertEqual(verify()[0], 0)
        extra = self.native / 'other'
        extra.write_bytes(b'other platform')
        code, output = verify()
        self.assertNotEqual(code, 0)
        self.assertIn('native signing QA asset set differs', output)
        extra.unlink()
        (self.native / 'native').write_bytes(b'modified')
        code, output = verify()
        self.assertNotEqual(code, 0)
        self.assertIn('native signing QA asset differs from reviewed local bytes', output)
        (self.native / 'native').unlink()
        self.assertNotEqual(verify()[0], 0)


if __name__ == '__main__':
    unittest.main()
