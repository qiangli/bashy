#!/usr/bin/env python3
"""Public release-claim contract tests.

The Linux package contract (nFPM formats, private payloads, postinstall, the
package-contents check) moved with the packager to tools/release/packages_test.go.
"""

import pathlib
import re
import unittest


ROOT = pathlib.Path(__file__).resolve().parents[1]


class PublicReleaseClaimsTest(unittest.TestCase):
    def test_readme_describes_cgo_free_darwin_bashy_release(self):
        readme = (ROOT / "README.md").read_text()
        darwin = (ROOT / "scripts/build-native-darwin-release.sh").read_text()
        self.assertRegex(
            darwin,
            r"(?m)^CGO_ENABLED=0 GOOS=darwin [^\n]*scripts/go-product\.sh build [^\n]* \./cmd/bashy$",
        )
        self.assertNotIn("one static binary — no CGo", readme)
        self.assertRegex(
            readme,
            r"macOS \(Darwin\) `bashy` release build uses\s+`CGO_ENABLED=0`",
        )

    def test_current_yash_claims_link_evidence_instead_of_a_percentage(self):
        for name in ("README.md", "docs/TODO.md", "docs/conformance-statement.md",
                     "docs/bashy-v1.0.0-readiness.md", "docs/verify-conformance-subcommands.md"):
            with self.subTest(file=name):
                text = (ROOT / name).read_text()
                self.assertIn("yash-chunks.json", text)
                self.assertNotRegex(text, r"(?i)yash[^\n]*[0-9]+\s*%")

    def test_current_job_control_claims_do_not_repeat_retired_unix_limits(self):
        retired = ("some interactive job-control behavior remains incomplete",
                   "notifications are non-functional", "can't own the controlling")
        for name in ("README.md", "docs/conformance-statement.md",
                     "docs/vsc-pcts-readiness.md", "docs/bashy-v1.0.0-readiness.md"):
            with self.subTest(file=name):
                text = (ROOT / name).read_text()
                for claim in retired:
                    self.assertNotIn(claim, text)
                self.assertIn("ExtraFiles", text)

    def test_transpile_toolchain_claim_matches_module(self):
        module = (ROOT / "go.mod").read_text()
        doc = (ROOT / "docs/transpile.md").read_text()
        version = re.search(r"(?m)^go (\S+)$", module).group(1)
        toolchain = re.search(r"(?m)^toolchain (\S+)$", module).group(1)
        self.assertIn(f"`go {version}`", doc)
        self.assertIn(f"`toolchain {toolchain}`", doc)
        self.assertNotIn("Go 1.26.5 compatibility floor", doc)


if __name__ == "__main__":
    unittest.main()
