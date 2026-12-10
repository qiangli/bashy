#!/bin/bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d "${TMPDIR:-/tmp}/bashy-signing-test.XXXXXX")
trap 'rm -rf "$work"' EXIT
printf '{"signed":false}\n' > "$work/darwin-arm64.json"
printf '{"signed":false}\n' > "$work/windows.json"
[[ $(python3 "$root/scripts/release-signing-status.py" "$work") == 'Signing: darwin.signed=false windows.signed=false' ]]
printf '{"signed":true}\n' > "$work/darwin-arm64.json"
[[ $(python3 "$root/scripts/release-signing-status.py" "$work") == 'Signing: darwin.signed=true windows.signed=false' ]]
printf 'Signing: darwin.signed=false windows.signed=false\n' > "$work/notes"
[[ $(python3 "$root/scripts/release-signing-status.py" read-note "$work/notes" windows) == false ]]
if python3 "$root/scripts/release-signing-status.py" read-note /dev/null darwin >/dev/null 2>&1; then echo 'missing release note accepted' >&2; exit 1; fi
# Windows runners decode text with cp1252 unless told otherwise: rc.48/rc.49
# signature-qa died with UnicodeDecodeError on UTF-8 notes (em-dash, curly
# quotes). read-note must decode as UTF-8 regardless of the platform codec.
# LC_ALL=C with UTF-8 mode and locale coercion off deterministically reproduces
# a non-UTF-8 platform default (PYTHONIOENCODING alone does not affect
# read_text's default codec).
printf 'Notes \xe2\x80\x94 with \xe2\x80\x9ccurly\xe2\x80\x9d quotes\nSigning: darwin.signed=true windows.signed=false\n' > "$work/notes-utf8"
[[ $(env PYTHONUTF8=0 LC_ALL=C PYTHONCOERCECLOCALE=0 python3 "$root/scripts/release-signing-status.py" read-note "$work/notes-utf8" darwin) == true ]]
[[ $(env PYTHONUTF8=0 LC_ALL=C PYTHONCOERCECLOCALE=0 python3 "$root/scripts/release-signing-status.py" read-note "$work/notes-utf8" windows) == false ]]
# A credential-free candidate emits one notice per platform and records false.
env -u APPLE_DEVELOPER_ID_P12_BASE64 -u APPLE_DEVELOPER_ID_P12_PASSWORD \
    -u APPLE_NOTARY_KEY_ID -u APPLE_NOTARY_ISSUER_ID -u APPLE_NOTARY_KEY_P8 \
    "$root/scripts/sign-darwin-release.sh" "$work" "$work/darwin.json" > "$work/darwin.log"
[[ $(grep -c '^UNSIGNED:' "$work/darwin.log") == 1 ]]
[[ $(cat "$work/darwin.json") == '{"signed":false}' ]]
env -u AZURE_CLIENT_ID -u AZURE_TENANT_ID -u AZURE_SUBSCRIPTION_ID \
    -u ARTIFACT_SIGNING_ENDPOINT -u ARTIFACT_SIGNING_ACCOUNT -u ARTIFACT_SIGNING_PROFILE \
    GITHUB_OUTPUT="$work/output" "$root/scripts/check-windows-signing-config.sh" "$work/windows.json" > "$work/windows.log"
[[ $(grep -c '^UNSIGNED:' "$work/windows.log") == 1 ]]
[[ $(cat "$work/windows.json") == '{"signed":false}' ]]
[[ $(cat "$work/output") == 'signed=false' ]]
echo 'release signing manifest and credential-free path: PASS'
