# Group shaping end-to-end gate

The gate exercises group shaping through the mounted site MCP in one disposable
container. The runner checks the locked base image against the repository's
`base_digest` and runs its image ID through `bashy oci` with networking disabled.
The fake satellite serves the host grant copy and a static page on loopback.
The outpost daemon fetches the grants and signs each request to the mounted
website and MCP. The test client supplies the synthetic front's user and mount
headers. Outpost generates its own app signing key.

## Agent binding

The site MCP passes the wish's `agent` field to `shape.BashyDelegate`.
It invokes `bashy delegate --agent codex:gpt6-sol` in the candidate checkout.
The built-in Codex recipe normally selects a managed binary. In the container's
empty home, the harness sets just `cli.binary` to the `codex` fixture found
on `PATH`. A delegate dry run checks the resolved executable. The stub answers
the recipe's login-status probe. One fixed edit changes the website title and
selects the published greeting on the fake upstream. The other changes only
the title, producing a distinct revision on the same base. The real delegate,
verifier and approval path run with synthetic accounts.

## With a real agent (opt-in)

The stub is the regular test. `GROUP_SHAPING_REAL_AGENT=1` lets the real Codex
make the edits of the two wishes; every other step and every check stays the
same. The container keeps no network and gets no sign-in. Its `codex` fixture
hands the prompt and a copy of the candidate to the runner through `/relay`.
The runner starts Codex on the gate host in that copy, with Codex's own
`workspace-write` sandbox in place of the recipe's bypass flag, and hands the
files back. The incident repair stays the stub's fixed edit.

It needs `codex` on the gate host (or `GROUP_SHAPING_CODEX`), signed in with a
subscription. Any other sign-in is refused before the run, so no credits are
spent. One run makes two short edits of one small file. The log records the
command line, the output and the exit code of both.

## Run on a claimed gate lane

Claim the gate lane with `bashy claim` before running. Use a Linux candidate
build of Bashy, outpost and Bashy's delegate adapter. From matching Bashy and
outpost sibling checkouts on the lane, for example:

```sh
export GROUP_SHAPING_BIN="$(mktemp -d)"
GOWORK=off CGO_ENABLED=0 go -C bashy build -o "$GROUP_SHAPING_BIN/bashy" ./cmd/bashy
GOWORK=off CGO_ENABLED=0 go -C outpost build -o "$GROUP_SHAPING_BIN/outpost" ./cmd/outpost
GOWORK=off CGO_ENABLED=0 go -C bashy/yoke build -o "$GROUP_SHAPING_BIN/delegate" ./delegate
```

Set `GROUP_SHAPING_PYTHON` to a relocatable Linux Python installation with
`bin/python3` and its standard library. The gate host needs Python 3.11+, the
matching Go toolchain on PATH, Git, and `bashy oci` with the locked base image
cached. The lane is x86-64 with glibc in `/lib64` and `/lib/x86_64-linux-gnu`:
the base has no C library, so Python and Git use the lane's. These tools, the
libraries and the website template are mounted read-only. The image's unprivileged user owns the
disposable home. Each attempt creates a new container.

```sh
cd bashy
export GROUP_SHAPING_GATE=1
export GROUP_SHAPING_EVIDENCE=/path/to/private-evidence/phase2-run1.log
bashy dag test-group-shaping-e2e
export GROUP_SHAPING_EVIDENCE=/path/to/private-evidence/phase2-run2.log
bashy dag test-group-shaping-e2e
```

The owner grants the company circle edit scope and the contractor circle shape
scope. Both test members belong to support, the group admitted by the mount.
The gate checks their scopes in the panel and exercises the following flow.

- C wishes, verifies and previews through MCP. The owner approves C's revision.
  The mounted HTML, panel title and version endpoint follow that revision.
  The owner's history credits C.
- A files a code wish. The owner's queue contains the request with no work
  directory. A can preview C's candidate, but cannot verify or approve it.
  C cannot approve.
- The mount challenges a member outside support, an unrelated account and
  an anonymous caller when they try to shape.
- The owner tries to approve a second candidate from the old base. The refusal
  must name both the base and the active revision.
- C pulls the approved source through the mounted MCP, edits the returned
  `site.json` in a local temporary directory and pushes a unified diff with
  the pulled revision. The owner's website verifier checks the candidate.
  After owner approval, history credits C and the mounted site serves the
  edited greeting. Replaying the push reports both the stale and active revisions.
- The edit-only member, the unrelated account and the anonymous caller each
  attempt both pull and push. The sandbox checks the member's scope refusal
  and the mount's authentication challenges. M1 unit tests cover the private
  satellite's token exchange.

Each attempt writes a fresh raw log with the image identity, executable hashes,
service output, MCP replies, verifier evidence, owner queue and history. Keep
both passing logs on the gate lane.
