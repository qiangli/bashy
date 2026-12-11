# Hosted starters across vendors

Sprint 837, story 4057. All six shipped starters run against the real bashy
console and outpost in one disposable, network-disabled container. A fake
satellite supplies an owner, a member in the `support` group, and an outsider.
One deterministic Go program stands in for codex, claude and agy. No model or
external service is contacted.

On the claimed Linux gate host, with candidate binaries in `HSE_BIN`:

```sh
cd tests/hosted-starters-e2e
HSE_GATE=1 HSE_BIN=DIR go run ./cmd/runner -evidence /fresh/evidence.log
```

`HSE_BIN` holds Linux builds of:

- `bashy` (`./cmd/bashy`), `outpost`, and `delegate` (`yoke ./delegate`);
- `scenario` and `codex` (this module's `cmd/scenario` and `cmd/codex`);
- `adapter-jq`, `adapter-sha256sum` (`optional/`), and `adapter-fetch` (`yoke/fetch`).

The runner mounts the same `codex` binary under all three vendor names; no
extra builds are needed. It checks the cached base image against
`tools/bashy-build/image.lock`, mounts binaries, source and the Go toolchain
read-only, and records their hashes, image identity and the raw scenario log.
It requires both a successful scenario exit and the exact line
`PASS hosted starters across vendors`.

Never run the scenario, containers or tests on a dev box. Permitted local
checks, from this module, are `GOWORK=off go vet ./...` and
`GOWORK=off go build ./...`. The conductor runs the end-to-end gate on the test
host; local build/vet success is not end-to-end evidence.

## What it checks

Each starter runs these named steps in order. An applicable cell means the
check is attempted, not that it has already passed.

| Starter | start | create | shape | share | today | Owner / member stub |
| --- | --- | --- | --- | --- | --- | --- |
| today | applicable | NOT_APPLICABLE: no source verb | applicable | NOT_APPLICABLE: personal page has no member facet | applicable | codex / — |
| artisan | applicable | applicable | applicable | applicable | applicable | claude / agy |
| professional | applicable | applicable | applicable | applicable | applicable | agy / codex |
| storefront | applicable | applicable | applicable | applicable | applicable | codex / claude |
| household | applicable | applicable | applicable | applicable | applicable | claude / agy |
| club | applicable | applicable | applicable | applicable | applicable | agy / codex |

| Step | Evidence required for PASS |
| --- | --- |
| start | `bashy STARTER install` from the shipped binary; registry type `shaped`, web shaping and the declared server; HTML served by the console; vendor stub reads owner data. Today also serves its personal `/data.json`. |
| create | `bashy STARTER source DIR`, then `bashy app add created-STARTER --type shaped --source DIR`; the newly named app serves HTML and its starter data to the owner. |
| shape | Owner wish through its vendor's real delegate recipe; candidate ID; explicit trusted verify with passing verdict; isolated preview serves the edited data; owner approval makes it live; undo restores the previous name/view. |
| share | Fake satellite admits the support-group member; a different vendor reads the member facet; owner grants shape scope through `bashy shape scope set`; member's vendor wish becomes a candidate; owner approves; member's vendor reads the live change. Outsider and anonymous reads and wishes must be refused. |
| today | Owner and member read the app's `/today.json` schema, app identity, facet and rows. Personal Today runs `bashy today --json` and checks `dhnt.today/v1`. |

Today's shipped `today.bsh` delegates to `runner/engine.bsh`. It installs a
personal shaped server but exposes no `source DIR` verb. A group Today is a
separately installed audience, not a member facet of the personal page; the
personal create/share rows therefore report the reasons above. Its shape row
is attempted normally, including verification: unsupported shaping fails.

The stubs change only the following data and any `cmd/server/*_test.go` files
that pin the old literal. They never edit `spec/`, verifier policy, or product
source. Owner and member edits use distinct names (`Hosted STARTER owner` and
`Hosted STARTER member`), so a stale owner edit cannot pass the member check.

| Starter | Data file under `cmd/server` | Fixed edit |
| --- | --- | --- |
| today | `view.json` | Set `heading` (undo compares the complete original view). |
| artisan | `studio.json` | Rename Sam Rivera. |
| professional | `practice.json` | Rename Alex Moreno. |
| storefront | `catalog.json` | Rename Ceramic planter. |
| household | `household.json` | Rename The Lane Street home. |
| club | `club.json` | Rename Riverside Morning Runners. |

The defaults setup row and each of the 30 lifecycle rows emit exactly one record:

```text
ROW starter=NAME step=STEP result=PASS|FAIL|NOT_APPLICABLE detail=ONE LINE
```

A failed assertion ends its row, not the matrix. Later rows still run; shared
infrastructure failure produces FAIL for every applicable row. A summary
table follows. Only zero failed rows produces the original pass line;
otherwise the final line is
`FAIL hosted starters across vendors: N row(s) failed`, with nonzero exit.
Raw command, HTTP and MCP responses remain in the evidence for diagnosis.
Product gaps remain failures; the harness does not patch starters or substitute
CLI shaping for the installed web server.

## First-install defaults

Before installing starters, `ROW starter=all step=defaults result=...` records
one named bootstrap step matching `selfInstallDefaults`: `bashy src fetch bashy`,
then `bashy --bashsharp BASHY_HOME/src/bashy/examples/defaults/bashy-defaults.bsh apply`.
The fresh home is not seeded from the mounted checkout. Although adapterembed
carries example scripts, the current installer uses a fetched source pin;
it does not materialize embedded defaults for this first-install step.
A failed offline fetch/apply remains a product FAIL with command output and
exit cause. All subsequent starter commands use the original
`bashy --bashsharp /bashy-src/examples/STARTER/STARTER.bsh` fallback, including
personal Today JSON, and applicable rows say
`ran from source: defaults step unavailable`. A successful defaults step uses
`bashy STARTER install` and `bashy STARTER source DIR` normally. The fallback
cannot turn the final result into PASS while defaults failed.

JSON requests retain the original console mount address
`/app/apps/STARTER/ENDPOINT` and identity/prefix headers, with explicit
`Accept: application/json`. This includes each hosted app's `/today.json`;
the starter tests require the caller's facet in that response. A missing app
falls through to the console SPA and can return HTTP 200 HTML at this address.
Vendor reads reject non-200 or non-JSON responses with status, content type and
the first 300 bytes. Today failures also include status and bounded body bytes.

## Setup that stands in for an installed host

- The mounted Go toolchain occupies the managed cache at
  `BASHY_BIN_CACHE/go/1.27.4`, with its completeness marker, so trusted checks
  can build offline.
- Prebuilt jq, fetch, sha256sum and delegate adapters occupy the adapter cache.
- Vendor tool records point at the three fixture executable names; ordinary
  delegate recipes and model bindings still resolve through bashy.
- The console's mount secret is recorded in outpost `service_sso.apps`, as
  when the console is installed as an outpost service.

Outpost and the console start once. Each installed starter gets one site MCP
server, reused by its rows; app servers are managed by the console. Readiness
and activation poll with deadlines; commands and HTTP calls have timeouts.
A five-minute scenario budget bounds those calls. If exhausted, remaining
applicable rows explicitly fail with that reason and the summary still prints.

### Setup and wait diagnostics

Install all six starters before console startup, retaining each install error
for that starter's `start` row. Wait for the fake satellite, outpost front and
admin listeners, grant fetch and console listener. Register the console mount
after console startup, then read its secret before exercising the rows.
A listening console does not establish that outpost has the mount registered.

Every readiness, activation and undo poll uses the scenario deadline and its
own shorter deadline. Only a successful probe logs `ok`; expiration names the
wait target and last probe error. Activation and undo HTTP requests inherit
the poll deadline. Command failures carry their exit error and captured output
into the row, including an `unknown app` response. No retry re-registers a
missing mount or converts a product failure into a passing row.

`cmd/scenario/wait_test.go` covers expired contexts, late probe success,
retained probe errors and readiness after retry. Run these tests on the test
host; dev-box validation is limited to `GOWORK=off go vet ./...` and
`GOWORK=off go build ./...` in this module.
