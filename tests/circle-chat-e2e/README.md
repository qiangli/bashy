# Circle chat sandbox gate

Run from the Bashy checkout in the umbrella with sibling Yoke and Outpost
checkouts at Bashy's pins. Use the candidate's Go toolchain, a populated Go
module cache, and Git on PATH. The gate builds Bashy, Outpost, and the CLI
adapters from those inputs with module downloads disabled. The circle path
uses disposable Outpost pairing records. It needs no running Outpost daemon.

## Linux Podman gate

Provide a locally preloaded glibc-based image with Git, curl, and sleep
available. Use a fresh absolute evidence filename for each run.

```sh
export CIRCLE_CHAT_IMAGE='preloaded-test-image'
export CIRCLE_CHAT_EVIDENCE="$PWD/circle-chat-evidence.json"
bashy dag --file tests/circle-chat-e2e/dag.md
```

The two internal Podman networks share a single control container. Its
`cloudboxfake` profiles and invitation fixture are the same ones used by
`tests/contact-card-e2e`. Each owner has its own state and reaches the same
bare Git repository via a shared volume. The membership repair uses an
initially unseated fake identity in another isolated home on B's container.
The harness answers the storage request through `bashy ask answer` as a
fixture agent acting for the owner. It accepts the fake invitation through
the recipient's CLI. The runner removes its own containers and networks.

The JSON evidence records the Bashy, Yoke, and Outpost commits and the result
of each case. It records `BASHY_CIRCLE_STORAGE_TEST_LOCAL=1` after the storage
tool emits both the log and verification field for that override. The gate
uses no provider credential or live account.

`late_joiner_three_accounts_one_room` uses the fixture's third account. A and
B open the room first; the third account joins the circle later through the
existing membership-repair case. The case checks that all three accounts can
read and post in that original room. A red result records Sprint 803 Step 2
item 1: the room's roster is fixed at open and `meet` has no join verb.

## Native Windows and macOS

The `native` target runs the same seven cases with a loopback fake control
plane, isolated process environments and a temporary bare Git repository.
It requires native Bashy, Git and Go on PATH and a populated module cache.

macOS:

```sh
export CIRCLE_CHAT_EVIDENCE="$PWD/circle-chat-native.json"
bashy dag --file tests/circle-chat-e2e/dag.md native
```

Windows PowerShell:

```powershell
$env:CIRCLE_CHAT_EVIDENCE = Join-Path $PWD 'circle-chat-native.json'
bashy dag --file tests/circle-chat-e2e/dag.md native
```

## Three-vendor smoke

Select three distinct named bindings from different vendor tools in the
preloaded image. The image must make the vendor CLIs and their offline test
backends usable from fresh homes on internal networks. It receives no host
credential files or provider environment. This target runs a live Bashy
binding probe in each container and fails by binding name on a failed or
skipped probe.

```sh
export CIRCLE_CHAT_VENDORS='codex-binding claude-binding muse-binding'
export CIRCLE_CHAT_EVIDENCE="$PWD/circle-chat-vendor-evidence.json"
bashy dag --file tests/circle-chat-e2e/dag.md vendor-smoke
```

The target skips when `CIRCLE_CHAT_VENDORS` is unset or empty. It starts
one headless Bashy turn per binding. Each turn sends a chat line, posts a
line in the same board, and reads its inbox. The third sandbox is a second
outpost for owner B. The harness checks both other transcripts for each
board line and both other inboxes for delivery according to the chat
recipient. Smoke evidence records all three binding names.

## Compile and unit checks

These commands leave the sandbox and native scenarios dormant.

```sh
bashy dag --file tests/circle-chat-e2e/dag.md --check
go vet ./tests/circle-chat-e2e
go test ./tests/circle-chat-e2e -run '^(TestFixtureProfilesAndOwnerHomes|TestRoomIDFromOpenOutput)$'
```
