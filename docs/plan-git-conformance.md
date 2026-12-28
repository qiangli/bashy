# Git Conformance Plan (Sprint #980)

Status: story 1 (runner and baseline) is complete; safety work-loss cases are
wired into the release gate (`test-git-safety`), and `test-git-conformance`
provides the Linux gate-lane DAG target.

## Run it

Hermetic work-loss release gate (any OS, no GPL suite required):

    bashy dag test-git-safety

Full Git 2.56.1 conformance runner (Linux test lane only, as an ordinary user,
with no system `git` on `PATH` and `GIT_CONFORMANCE_ARCHIVE` pointing to the
verified `git-2.56.1.tar.gz` archive):

    GIT_CONFORMANCE_ARCHIVE=/path/to/git-2.56.1.tar.gz \
      GIT_CONFORMANCE_OUT=/tmp/git-conf-out \
      bashy dag test-git-conformance

Or invoke `tools/gitconformance/run.sh` directly inside an isolated container:

    go build -o /tmp/gitconformance ./tools/gitconformance
    tools/gitconformance/run.sh --suite-archive git-2.56.1.tar.gz \
      --bashy-bin BASHY --report-bin /tmp/gitconformance --out NEW_DIR

`NEW_DIR/results.txt` has one line per test, `NEW_DIR/summary.txt` the totals.
`--phase safety` is the default; `everyday` and `all` run more scripts.

## Baseline, v1.0.0-rc.63 (2026-12-27, Linux gate lane)

Measured against `git-2.56.1.tar.gz` on the isolated Linux container lane (no
host `git` in the container, 6 CPUs):

| Outcome | Safety (98 scripts / 2,539 tests) | Everyday (291 scripts / 7,585 tests) | Meaning |
|---|---:|---:|---|
| `PASS` | 242 | 503 | passes with `bashy git`, as with real git |
| `PASS-REFUSED` | 135 | 209 | passes only because `bashy git` refused a negative test |
| `SILENT` | 5 | 49 | last `bashy git` call exited 0 (or `diff` 1), then check failed |
| `ERROR` | 18 | 108 | last `bashy git` call failed with non-refusal error |
| `FAIL` | 6 | 46 | failed without a direct `bashy git` exit record |
| `REFUSED` | 1,694 | 4,540 | clear refusal of an unserved option or verb |
| `REFUSED-CHANGED` | 42 | 122 | refused, with request-file write before `XDG_CACHE_HOME`/`.bashy` exclusion |
| `AFTER-SILENT` | 47 | 219 | as `SILENT`, after an earlier refusal in the same script |
| `AFTER` | 234 | 996 | failed after an earlier refusal in the same script |
| `NO-RESULT` | 47 | 467 | script stopped at an earlier refusal before reaching this test |
| `SKIP` | 69 | 326 | skipped or failing with real git on this lane as well |

Two everyday scripts were skipped wholesale because Python was omitted in the
isolated container lane.

Proven silent-wrong classes identified from the `rc.63` baseline and closed by
Sprint 980 / 961 repairs (`core.worktree`, `GIT_WORK_TREE`, `clean -fd` global
and local ignore protection, `stash pop` conflict preservation, `stash push`
with `index.lock`, `reset --hard` inside `.git`, `checkout HEAD`/`@` branch
preservation, `GIT_INDEX_FILE` isolation, non-fast-forward and checked-out
branch `fetch` refusal, repository hooks, and symlinked repository paths) are
guarded by `scripts/test-git-safety.sh` in the `test-git-safety` release gate.

## Goal & Rule

No `bashy git` command gives a silently wrong result. Every test of a served
command is classified by **test name** (never by count) as:

- **PASS**,
- **REFUSED** (non-zero exit, nothing changed, names the option and any bashy
  spelling, never points to a system `git`; listed with its reason), or
- **NOT APPLICABLE** (test requires a command `bashy git` does not serve, listed
  by name).

Anything else is a defect. Silent data loss is **p0**.

## Step 1 Baseline Already Run (installed rc.61)

Ran `git-loss-check.sh` against installed `rc.61` (`01af0d7d31438eeb44cb532eb751bb490e33ee03`)
and `/usr/bin/git` control on macOS (isolated temp dir):

- **11 / 11 SAFE** (0 LOST, no p0).
- Only exit-code differences vs `/usr/bin/git`:
  - `checkout -f BRANCH`: `SAFE (rc=1)` vs control `rc=0`
  - `checkout -f -b NEW`: `SAFE (rc=1)` vs control `rc=0`
- All other 9 cases match `/usr/bin/git` exit codes exactly.

## Hard Limits & Safeguards

- **Gate lane only**: `run.sh` refuses to run git's test suite outside Linux and
  refuses any conformance run when another `git` binary is on `PATH`.
- **Pinned, unmodified, never vendored**: `git-2.56.1.tar.gz`,
  SHA-256 `fd0c0495427dc9ac445fdced8e36bb5eb6f233a14da5db3c6dfd8dcfa7f85761`.
  GPL-2.0; fetched to a temp dir and removed on exit.
- **No silent fallback**: the control git binaries are replaced by traps, the
  shim logs every tested `bashy git` call after setup probes, and the reporter
  fails any script that records zero calls, hits a trap, or produces empty TAP
  without a setup refusal.
- **Gate budget**: `<= 6 CPUs`, `<= 60 min`, ordinary user, no network,
  `gate-host` claim held before running, temp dir removed on exit.
