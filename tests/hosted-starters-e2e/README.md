# Hosted starters across vendors

Sprint 837, story 4057. All six shipped starters run against the real bashy
console and outpost in one disposable, network-disabled container. A fake
satellite supplies an owner, two members in the `support` group, and an outsider.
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
- `adapter-jq`, `adapter-sha256sum`: module directory `bashy/optional`, packages `./jq`, `./sha256sum`;
- `adapter-fetch`, `adapter-schedule`, `adapter-profile`, `adapter-chat`,
  `adapter-meet`, `adapter-inbox`, `adapter-todo`, `adapter-sprint`,
  `adapter-share`, `adapter-paired-host`: module directory `bashy/yoke`,
  packages `./fetch`, `./schedule`, `./profile`, `./chat`, `./meet`, `./inbox`,
  `./todo`, `./sprint`, `./share`, `./paired-host`, respectively.

Build adapters with `GOWORK=off CGO_ENABLED=0 go build -o "$HSE_BIN/adapter-NAME" ./NAME`
from the indicated module directory on the gate host. Build `bashy` from module
`bashy`, package `./cmd/bashy`; `outpost` from module `outpost`, package
`./cmd/outpost`; `delegate` from module `bashy/yoke`, package `./delegate`.
The runner's `-h` prints the same complete inventory. An unset `HSE_BIN` or any
missing/non-executable file fails before image inspection, with the full list.

The five shared starter scripts call jq, fetch, sha256sum, app and feedback.
App and feedback are native commands. Today's `runner/engine.bsh` additionally
calls schedule, profile, chat, meet, inbox, todo, sprint, share and paired-host,
whose adapters are preinstalled here. Approve and feed are native; `apps` is a
registered script supplied by defaults.
These caches represent an installed host; no product error handling is changed.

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
ROW starter=NAME step=STEP result=PASS|FAIL|NOT_APPLICABLE dur=SECONDSs detail=ONE LINE
```

A failed assertion ends its row, not the matrix, except that a verified shape
candidate continues through preview, approve, live read, undo and restoration
as separately recorded sub-results. Any failed sub-result keeps the row FAIL. Later rows still run; shared
infrastructure failure produces FAIL for every applicable row. A summary
table follows. Only zero failed rows produces the original pass line;
otherwise the final line is
`FAIL hosted starters across vendors: N row(s) failed`, with nonzero exit.
Raw command, HTTP and MCP responses remain in the evidence for diagnosis.
Product gaps remain failures; the harness does not patch starters or substitute
CLI shaping for the installed web server.

## First-install defaults

Before installing starters, `ROW starter=all step=defaults result=...` runs
`bashy bashy-defaults apply` in the fresh home, offline, using the binary's
embedded defaults. No source fetch is seeded and no mounted-source shortcut
runs the defaults script. PASS requires exit 0 and successful
`bashy commands show NAME` for all six starters: today, artisan, professional,
storefront, household and club. The detail includes the defaults output line
`N registered, M skipped (missing scripts or registration failures)`.

When defaults passes, all later starter calls use the registered commands:
`bashy STARTER install`, `bashy STARTER source DIR` and `bashy today --json`,
including Today diagnostics. These rows do not say "ran from source".
A failed apply or missing registration remains a FAIL with command output and
exit cause. Subsequent starter commands use the original
`bashy --bashsharp /bashy-src/examples/STARTER/STARTER.bsh` fallback, including
personal Today JSON, and applicable rows say
`ran from source: defaults step unavailable`. The fallback cannot turn the
final result into PASS while defaults failed.

The `/bashy-src` mount remains available to the verifier and the starters'
checks; it is not used to run starter scripts when defaults passed.

JSON requests retain the original console mount address
`/app/apps/STARTER/ENDPOINT` and identity/prefix headers, with explicit
`Accept: application/json`. This includes each hosted app's `/today.json`;
the starter tests require the caller's facet in that response. A missing app
falls through to the console SPA and can return HTTP 200 HTML at this address.
Vendor reads reject non-200 or non-JSON responses with status, content type and
the first 300 bytes. Today failures also include status and bounded body bytes.

## Typical team

Sprint 840, story 4058. After the six-starter table, the scenario runs
one team block on the app A creates in `club/create`. It uses the existing
console, outpost, fake satellite and `support` group. A uses the Claude stub,
B uses Codex and C uses agy. D is the existing outsider and sends both probes
through the Codex stub. Each participant's stub issues their CLI or HTTP calls.
The site MCP delegates candidate edits to the named vendor binding.

Each row emits one `TEAM team/<row> PASS|REFUSED|RED A=claude B=codex C=agy D=codex <detail>` line. A designed
refusal recorded as `REFUSED` includes the product's cause and recovery
instructions. `RED` includes the failed assertion and the observed output
when available, and fails the scenario.

| Row | Required evidence |
| --- | --- |
| `team/1-setup` | A exports the club source and registers the app in the existing creation step. A grants B and C shape scope through `support`, selects owner approval and all three read the original club data. The row cites `form-a-team-space`. |
| `team/2a-wish-B` | B's Codex wish produces a candidate. A lists and approves its ID via Claude. A, B and C each read the updated club about field. |
| `team/2b-wish-C` | C's agy wish produces a candidate. A lists and approves its ID via Claude. A, B and C each read the updated club contact field. |
| `team/2c-owner-shapes` | A creates and approves the owner candidate via Claude. A, B and C each read the updated dues note. |
| `team/3-parallel` | Both wish IDs share a base before A approves either. The first edit goes live. PASS requires a verified redo of C's wish on B's live revision and all three readers seeing both edits after activation. REFUSED requires the product's stale-base cause and fix and a read confirming B's edit is still live. A lost edit is RED. |
| `team/5a-outsider` | Both D's JSON read and site MCP wish return HTTP 401 or 403. Both response bodies are retained as evidence for the authorization check. |
| `team/5b-edit-scope` | A retains B's shape scope and lowers C to edit. C's agy wish returns a request ID with kind `request`. |
| `team/6-owner-offline` | The owner's host goes offline as a whole: stop A's console and the team app's site MCP (tracked from `serve()`), keep the front running, then restart both and wait for both to be ready. B and C each read club data and file a wish. PASS requires a refusal with a stated cause for all four probes (the 502 incident JSON naming `upstream unavailable` counts; an empty body or bare status text does not). After recovery, club data for A, B and C must equal the pre-outage snapshot and every candidate present before must still be present and unchanged; anything new filed during the outage is listed in the detail, not a failure. |
| `team/7-data-without-view` | Summarize captured CLI and HTTP replies from rows 1–6 for A, B and C. PASS requires every reply to be JSON: CLI replies must parse as JSON; an MCP reply is JSON when its body is JSON-RPC, either `application/json` or `text/event-stream` whose `data:` lines are JSON-RPC objects (a JSON-RPC error or an `isError` result with text content still counts as data, not HTML). `text/html`, or any body starting with `<!doctype` or `<html`, is non-JSON. The row reports per-person counts and lists any non-JSON replies with their observed status, media type and body. |
| `team/9-nothing-rendered` | Count tool results, candidates, requests and club data returned to B, C and D from the same record. Any rendered HTML reply is RED and appears in the detail. |

## Setup that stands in for an installed host

- The mounted Go toolchain occupies the managed cache at both the installed
  default (`$HOME/.cache/bashy/bin/go/1.27.5`) and `BASHY_BIN_CACHE/go/1.27.5`,
  with its completeness marker, so trusted checks can build offline. The
  console starts shaped servers with a scrubbed environment (no
  `BASHY_BIN_CACHE`), so the today server finds the toolchain only at the
  default, as on a real install.
- Prebuilt adapters from the inventory above occupy their normal cache namespaces.
- Vendor tool records point at the three fixture executable names; ordinary
  delegate recipes and model bindings still resolve through bashy.
- The console's mount secret is recorded in outpost `service_sso.apps`, as
  when the console is installed as an outpost service.

Outpost and the console start once. Each installed starter gets one site MCP
server, reused by its rows; app servers are managed by the console. Readiness
and activation poll with deadlines; commands and HTTP calls have timeouts.
A twelve-minute scenario budget and matching runner limit bound those calls.
Each ROW includes elapsed seconds; TIMING lines cover commands, MCP calls,
HTTP requests and waits, and SUBSTEP lines time the shape sub-results.
Live/undo polls stop on the first HTTP 4xx refusal; preview requests run once.
If the scenario budget is exhausted, remaining applicable rows explicitly fail
with that reason. The runner requires the final PASS marker as well as exit 0.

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

## Delegate recipe contracts and diagnostics

The fixture changes only `cli.binary` in each vendor tool record. The built-in
recipes resolve to `/tools/codex`, `/tools/claude` and `/tools/agy` and retain
their model and subscription checks. Before rows, both dry-run resolution and
a real, non-editing `HSE_PROBE VENDOR` must pass for each binding. A failed
probe is retained in that vendor's shape/share row detail, not silently skipped.
Owner and member still use different vendor identities in every share row.

| Binding | Login probe | Task form / working directory |
| --- | --- | --- |
| `codex:gpt6-sol` | `login status` plus subscription lane `-c` args; exact `Logged in using ChatGPT` on stderr | `exec --skip-git-repo-check ... --model MODEL PROMPT`; process cwd is candidate; fixture also accepts `-C`/`--cd` |
| `claude:opus5` | `auth status --json` with settings lane args; JSON `loggedIn:true`, `authMethod:oauth_token` | `--dangerously-skip-permissions --model MODEL -p ... PROMPT`; process cwd is candidate |
| `agy:gemini3.8-flash` | `models`; tab-separated model ID/name | `--dangerously-skip-permissions --print-timeout 40m --model MODEL -p PROMPT`; allocated workspace recipe can add `--new-project --add-dir DIR`; fixture accepts its plan-mode PWD probe |

The data-driven stub had changed Codex's exact login response to a fixture
label, which fails the recipe's anchored matcher before editing. The response
is restored, and the final prompt operand's `<<<REQUEST` block is parsed as in
the original stub. Claude also requires a subscription token before its login
probe: the test delegate recorder supplies a fixed, non-secret offline token
for the fake executable. No real credential or vendor service is used.
All three recipes support the executable override. The fourth host run identified
AGY's exit 2 as the retired `agy-gemini3.1` binding. Every AGY probe and wish
now uses its named replacement, `agy:gemini3.8-flash`; the stub's `models`
answer advertises the catalog model ID `gemini-3.8-flash-high`.

The fixture executable also acts as a delegate stream recorder at the normal
adapter cache path. It invokes the mounted, unmodified `/tools/delegate`,
preserving arguments, cwd, stdout and exit status. It tees the full JSON
result and stderr into `/tmp/hse-delegate.log`; stub errors are also appended
there, including errors swallowed by an auth probe. Each shaping call prints
its new diagnostics into the evidence and includes them in failing row detail.
This is necessary because `shape.BashyDelegate` currently reports only the
agent and exit code when a valid result envelope describes failure. Assertions
now state the expected response and received response instead of claiming a
failed wish succeeded.

## Preview and Today failure evidence

The preview result is printed in full. The owner requests the exact returned
loopback console URL and the starter's JSON endpoint below it. Direct loopback
requests carry a same-origin Origin and no cloud/forwarding identity headers:
the console's local-operator rule selects the OS-owner principal, the same line
selected by owner site MCP for these console-served apps. Redirects are recorded
as responses rather than followed. Both root HTML and edited JSON must pass.

`preview-through-mount` separately records the root and JSON requests through
`/app/apps`, including status and full body. Its FAIL is informational and does
not fail the shape row. This preserves the observed mount 404 for the product
question of remote member preview access. Neither route is polled. Approval,
live read, undo and restoration still run after a preview failure.

Every `shape_verify` and `shape_show` response is logged as raw MCP bytes before
extracting its result. After failed verification, the harness calls `shape_show`.
For Today it also runs `bashy shape show today ID --json --user PRINCIPAL` and
`bashy shape verify today ID --user PRINCIPAL` locally, using the principal saved
from that candidate's wish response. Both CLI calls retain output and errors;
neither replaces the original verification verdict.

A failing Today `/data.json` response is retained with its status and body.
The scenario then runs `bashy today --json` from the shipped source script
and retains its output or error. The Today server itself invokes registered
`bashy today`, so when defaults failed its registration is inspected too.
A named missing `apps` source command, or missing server `today` registration,
(including the exact `no command "today"` refusal)
is marked “consequence of the defaults row”. Other failures are not attributed
merely because defaults failed. The summary counts marked FAIL rows once each,
within the total FAIL count; source fallback alone is not a consequence.

## Member's copy

After the team block, B's Codex stub takes a copy of A's `created-club`
through A's outpost front. B uses a separate Bashy home, a local console
and a fake pairing. The club declares upstream data, so B's server reads
and writes A's records with B's member credential. The transcript records
CLI exit codes, stdout and stderr as JSON. App registration is checked
through `app show --json` and the console's JSON app list. HTTP probes use
`fetch --json`, and shape commands emit their own JSON results.

| Row | Required evidence |
| --- | --- |
| `copy/1-take` | One `app add` from B's Codex stub registers a shaped copy with A's upstream route. B's console lists it. The outsider's separate take exits nonzero with an access cause and a fix. |
| `copy/2-run-owner-data` | A creates an event. B reads it in the HTML and `club.json`. An RSVP through B returns a `dhnt.order/v1` receipt whose ID appears in A's RSVP records. B's app data directory has no record files. |
| `copy/3-shape-local` | B wishes, verifies and approves an about-text change. B sees it in HTML and JSON. A and C retain their views, A retains its records, and A's candidate queue remains identical. The same outcome is emitted as `TEAM team/8-own-view`. |
| `copy/4-pull-unchanged` | This runs before row 3. After A approves a new version, B's `shape pull --json` reports `moved` from B's previous revision to an update from A's approved revision. B serves the new view. |
| `copy/5-pull-reapplied` | A approves a new page heading. B's pull reports `reapplied` against A's approved revision, the candidate has a passing trusted verdict, and B serves both the local about text and A's heading. |
| `copy/6-pull-refused` | A changes the same about field. B's pull reports `refused` and exits nonzero with the conflict cause and a fix. B's active revision and working page remain intact. |
| `copy/7-automatic` | B's console polls every three seconds. After A approves a new heading and restores the base about text, B serves the new heading and its local about text from a new active revision, or the console records a cause and fix for that owner revision and keeps B's working page. B issues only read probes during the update. |
| `copy/8-detached-refused` | The wish of row 3, from a stub without a terminal, exits nonzero and says how to go on. B's active revision stays. In the other rows each stub has a terminal of its own, as an assistant that a person opened. |

Each row emits `COPY copy/ROW PASS|REFUSED|RED DETAIL`. An expected conflict
with cause, fix and a working copy is `REFUSED`. A missing observation or
unexpected result is `RED` and counts toward the gate failure.
