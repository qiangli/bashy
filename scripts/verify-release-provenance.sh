#!/bin/bash
# Require a GitHub-signed SLSA provenance claim for the exact artifact bytes,
# source tag/commit and this repository's release workflow.
set -euo pipefail
[[ ( $# == 1 || $# == 2 ) && -f $1 ]] || { echo "usage: $0 ARTIFACT [SUBJECT_CHECKSUMS]" >&2; exit 2; }
: "${REPO:?}" "${TAG:?}" "${COMMIT:?}"
verify=(gh attestation verify "$1" -R "$REPO"
  --signer-workflow "$REPO/.github/workflows/release.yml" \
  --source-ref "refs/tags/$TAG" --source-digest "$COMMIT" \
  --deny-self-hosted-runners)
if [[ $# == 2 ]]; then
  # One verified statement must cover the exact reviewed name/digest pairs.
  "${verify[@]}" --format json | jq -e --rawfile checksums "$2" '
    ($checksums | split("\n") | map(select(length > 0) |
      capture("^(?<sha256>[a-fA-F0-9]{64})  (?<name>.+)$") |
      {name, digest: {sha256}}) | sort_by(.name)) as $expected |
    any(.[]; (.verificationResult.statement.subject | sort_by(.name)) == $expected)
  ' >/dev/null || { echo 'no verified statement covers every reviewed release asset' >&2; exit 1; }
else
  "${verify[@]}" >/dev/null || exit $?
fi
echo "release provenance: PASS $(basename "$1")"
