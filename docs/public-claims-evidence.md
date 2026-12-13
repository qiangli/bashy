# Public claims and their evidence

**Current certification status:** S561 engineering is closed. The frozen
candidate has Profile B 493/493 and Profile D 9,270 PASS-group outcomes out of
9,337, with 4 FAIL, 54 UNRESOLVED and 9 INSPECT (67 non-passes), no regression.
[S561 results](s561/a4-licensed-results.md) retain the exact identities;
[S571](https://github.com/dhnt/bashy/blob/main/docs/plan-s571-posix-certification-readiness.md) owns authority/manual resolution and submission readiness.
No full clean pass, certification award or release approval is claimed.

Sprint 379 B6 (Story 1515, `34ea7be6eeec`), reviewed 2026-10-09.

The audit plan is to compare public wording with the pinned source and committed
reports, correct current claims, label historical snapshots, and check the claims
with the existing release-package and command-catalog tests. This is a source
and documentation audit, not a new release-candidate conformance run.

## Job control

Unix process groups, stopped-state tracking and controlling-terminal handoff
have shipped. Evidence: [job-carrier.md](job-carrier.md),
[`internal/cli/carrier_unix.go`](../internal/cli/carrier_unix.go),
[`internal/cli/carrier_unix_test.go`](../internal/cli/carrier_unix_test.go), and
[`internal/cli/jobcontrol_autoMonitor_vsc_unix_test.go`](../internal/cli/jobcontrol_autoMonitor_vsc_unix_test.go).

Windows does not provide Unix process-group/TTY job control; its basic job
carrier provides process identity but no live signal proxy (`os/exec` rejects
`ExtraFiles`). This is the precise carrier boundary described in
[job-carrier.md](job-carrier.md) and
[`internal/cli/carrier_windows.go`](../internal/cli/carrier_windows.go), not a
claim that Windows has no jobs or process identity.

## Yash: no current assertion percentage claimed

[`yash-chunks.json`](../yash-chunks.json), `measurement`, records a 2026-07-20
run of 50 shell-only POSIX fixtures against yash source
`7070575eec5accee71cbaa0f46accd970c9e8888`: 50 completed, zero failed, skipped or
timed out. Job-control/signal/TTY fixtures are excluded from that corpus.
[report-yash-dks-bpath.md](report-yash-dks-bpath.md) explains that the historical
runner could report fixture completion even when individual assertions failed.
Do not convert 50/50 into an assertion conformance rate.

The older [panel report](cross-shell-conformance-baseline.md) records
1763/1826 and 1777/1838 assertions in different environments, with percentages
truncated to whole numbers. Those dated results, earlier baselines and later
case-specific bug reports do not yield one current RC percentage. The old
README claim of an assertion rate above 99 percent had no matching committed
measurement. Current public summaries therefore link evidence without a rate.
Historical reports keep their measured counts and versions, explicitly labeled
as snapshots; changing them would falsify the evidence.

**Recheck on RC:** on the approved Linux test host or CI, using a checkout of
that RC, run `bashy dag dag.md yash` (the target runs
`scripts/yash-posix-suite.sh`). Preserve the candidate commit, testee digest,
yash revision, each panel's OK/ERROR denominator, exclusions and full logs.
The host-installed `bashy` is only the DAG driver; the script builds `cmd/bash`
from the checkout. This does not run the excluded interactive fixtures.

## External commands: count the declared set

At the pinned dependencies in [`go.mod`](../go.mod), the visible shipped
external catalog has **49 names** across platforms with agent-mode provisioners
enabled. This excludes aliases, experimental entries and the operator's
registered commands. The source is `classSectionsOn(true, "any")` in
[`internal/agentos/commands_sections.go`](../internal/agentos/commands_sections.go),
which derives its entries from `liveAtlas`. The
`TestDocumentedExternalCount` unit test compares this set with the public count
in [command-atlas.md](command-atlas.md), and logs its complete membership.

Two narrower registries must not be confused with that count:

- The pinned Yoke `external/registry.Names()` has **6** entries:
  `doctl gcloud gitea ollama rg tofu`. This is the declarative managed-CLI
  registry, not every external/provisioner implementation or public origin.
- The agent-mode catalog lists **10** POSIX-named entries with an external
  origin: `ar ctags ex localedef lp m4 man nm strip vi`. The other 39
  external names are outside that POSIX subset. This catalog is not the
  certification route: the base profile under certification evaluation is pure Go with zero
  external providers (`lp`, `m4`, `man` and `localedef` route to Go applets);
  see [posix-command-coverage.md](posix-command-coverage.md).

Reproduce the source count with:

```sh
go test ./internal/agentos -run '^TestDocumentedExternalCount$' -count=1 -v
```

**Recheck on RC:** `BASHY_AGENTIC=1 "$RC_BASHY" commands --view external --os any --json`
records the candidate's external view; count its visible records, excluding
hidden aliases and experimental entries. Repeat the unit command above in the
RC checkout so a pin change cannot silently preserve a stale published count.
`RC_BASHY` denotes the executable extracted from that candidate's archive.

## Build linkage and versions

The local [release builder](../tools/release/dist.go) sets `CGO_ENABLED=0` and
builds `cmd/bashy` through [`build-bashy-artifact.sh`](../scripts/build-bashy-artifact.sh).
The [native Darwin builder](../scripts/build-native-darwin-release.sh) also
builds **`cmd/bashy` with `CGO_ENABLED=0`**. It compiles separate C launchers
for the standalone `bash` and `sh` products and packages them alongside their
Go executables. The [publish workflow](../.github/workflows/release.yml)
verifies and publishes the reviewed artifacts.

A POSIX shell must remember signals its parent ignored, but the Go runtime
replaces most inherited `SIG_IGN` dispositions before `main`. Its `initsig`
first records each one in `runtime.fwdSig`. The product build
([`tools/productgo`](../tools/productgo/main.go), run by
[`scripts/go-product.sh`](../scripts/go-product.sh)) overlays the runtime so
inherited ignores stay ignored, and adds an accessor that returns that snapshot.
[`inherited_ignore_runtime.go`](../cmd/bashy/inherited_ignore_runtime.go)
reads it in pure Go under the `bashy_runtime_snapshot` build tag, which only
the product build sets. Darwin previously linked a pre-Go C constructor for
this, because Mach-O executables are always position-independent and macOS
has no `/proc/self/mem`, so the Linux ELF symbol reader cannot work there.

[`tools/elfaudit/main.go`](../tools/elfaudit/main.go) rejects a Darwin `bashy`
built without the product runtime snapshot, and a Linux `bashy` without the
`runtime.fwdSig` ELF symbol that non-product builds fall back to. Both paths
read the snapshot from the Go runtime. FIPS selects the Go cryptographic
module and does not change linkage.

The Linux `bashy` is not fully static even with `CGO_ENABLED=0`: the locale
gate loads glibc dynamically through purego. The `bashy self image` artifact is
built without it.

The module declares **`go 1.27.0` / `toolchain go1.27.5`** in
[`go.mod`](../go.mod). Bash compatibility remains **5.3**, with the
`5.3.0(1)-bashy-<tag>` release stamp specified by the release scripts.
[`internal/cli/version.go`](../internal/cli/version.go) uses
`5.3.0(1)-bashy` for an unstamped development build. Do not hard-code a latest
Bashy product version into public examples: use the release badge/tag and
`bashy --version`. Versioned release notes and captured test transcripts are
historical records, not current toolchain requirements.

**Recheck on RC:** run `"$RC_BASHY" --version`, `go version -m "$RC_BASHY"`,
`go run ./tools/elfaudit --bashy-signal "$RC_BASHY"`, and
`go run ./tools/bashysignalprobe "$RC_BASHY"` on the native approved test host.
Use `otool -L "$RC_BASHY"` on macOS to record the actual dylib dependency list;
source inspection alone does not establish that list. These artifact checks
must precede a claim about the RC's build settings or inherited-signal behavior.
