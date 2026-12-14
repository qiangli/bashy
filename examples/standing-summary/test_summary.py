"""Run python3 -B examples/standing-summary/test_summary.py with bashy on PATH."""

import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


class StandingSummary(unittest.TestCase):
    def test_group_by_key_across_models(self):
        script = Path(__file__).with_name("standing-summary.bsh")
        with tempfile.TemporaryDirectory() as tmp:
            verifier = Path(tmp, "verify")
            verifier.write_text("""#!/bin/sh
set -eu
[ "$*" = 'standing verify --json --owner a --seat writer --known pins records' ]
cat records
exit "$STATUS"
""")
            verifier.chmod(0o700)

            def summary(records, status=0):
                Path(tmp, "records").write_text(json.dumps({"records": records}))
                return subprocess.run(
                    [os.environ.get("BASHY_BIN", "bashy"), "--bashsharp", script.resolve(),
                     "--owner", "a", "--seat", "writer", "--known", "pins", "records"],
                    cwd=tmp, capture_output=True, text=True,
                    env=dict(os.environ, BASHY_BIN=str(verifier), STATUS=str(status)),
                )

            subject = dict(owner="a", pubkey="one", known=True)
            reader = dict(owner="b", pubkey="two", known=False)
            unknown = dict(owner="b", pubkey="other", known=False)
            review = dict(id="1", owner="a", peer="b", seat="writer", vendor="v", model="first",
                          source="review", artifact="change", score=9)
            run = dict(review, id="2", model="second", source="benchmark", score=7)
            records = [dict(work=review, signers=[reader, subject]),
                       dict(work=run, signers=[unknown, subject])]
            result = summary(records)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(json.loads(result.stdout), {"signers": [
                dict(subject, records=[review, run]), dict(unknown, records=[run]),
                dict(reader, records=[review])]})
            self.assertEqual(json.loads(summary([]).stdout), {"signers": []})
            failed = summary(records, status=1)
            self.assertNotEqual(failed.returncode, 0)
            self.assertEqual(failed.stdout, "")


if __name__ == "__main__":
    unittest.main()
