# Git Conformance Plan (Sprint #980)

Status: story 1 (runner and first list) is done. The other stories are open.

## Run it

On the Linux test lane, as an ordinary user:

    go build -o /tmp/gitconformance ./tools/gitconformance
    tools/gitconformance/run.sh --suite-archive git-2.56.1.tar.gz \
      --bashy-bin BASHY --report-bin /tmp/gitconformance --out NEW_DIR

`NEW_DIR/results.txt` has one line per test, `NEW_DIR/summary.txt` the totals.
`--phase safety` is the default; `everyday` and `all` run more scripts.

## First list, 2026-12-26 (safety phase)

98 scripts, 2,539 tests, about 4 minutes on 6 CPUs.

| Result | Tests | Meaning |
|---|---|---|
| PASS | 340 | same result as real git |
| REFUSED | 1525 | bashy said it does not support the option |
| AFTER | 233 | failed only after an earlier test in the script was refused |
| FAIL | 33 | a real difference |
| NO-RESULT | 339 | the script stopped before this test |
| SKIP | 69 | real git skips it here too |

None of the failures read so far loses work silently. The ones to fix first:

- `checkout HEAD` and `checkout @` detach the branch;
- `checkout HEAD -- PATH` in a subfolder is refused as "accepts 1 arg(s)";
- `checkout -b` can start a branch from a tree, not a commit;
- `add -A` fails when a folder became a file;
- `reset` fails on a branch with no commits yet;
- `reset --hard` inside `.git` succeeds; real git refuses;
- another worktree's refs are not found;
- "Switched to branch" and the ambiguous-name warning are missing.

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

## Stories, Order & Estimates

| Order | Story | Title | How Proven | Est. |
|---|---|---|---|---|
| 1 (done) | `119e62b48fac` | Runner and baseline | `tools/gitconformance/run.sh` on Linux gate lane (`git 2.56.1`, SHA-256 verified, real-git control, shim call-log proof, per-test-name output). No product changes. | 2h (runner now, 1 lane run after tag) |
| 2 | `e750b562bfee` | Never start system `git`; one clear refusal message | Stand-in `git` first on `PATH` never executes for `ls-remote`, `log --format`, `diff --cached --name-only`, HTTPS credential fill; refusal message names option + never points to host `git`. | 1d |
| 3 | `31da2d121df8` | One clear refusal for unserved options | Reuses `e750b562bfee` refusal message; generated refusal list + per-verb test proving refusal changes no file. | 1d |
| 4 | `5513fabd9e25` | Commands that can delete work are green (release gate) | `reset`, `clean`, `rm`, `stash`, `checkout`, `worktree` (+ `switch`, `restore`, `merge`, `revert`) all PASS / listed REFUSED / listed N/A; plus the 11 `git-loss-check.sh` cases as a release gate. | 2–3d |
| 5 | `5a084343092b` | Everyday commands classified, common options implemented | `add`, `commit`, `status`, `diff`, `log`, `branch`, `tag`, `clone`, `fetch`, `pull`, `push`; implement common options (incl. `checkout -f`), refuse the rest, file large items. | 2–3d |

## Hard Limits & Safeguards

- **Gate lane only**: `run.sh` refuses to run git's test suite on macOS (`Darwin`).
- **Pinned, unmodified, never vendored**: `git-2.56.1.tar.gz`,
  SHA-256 `fd0c0495427dc9ac445fdced8e36bb5eb6f233a14da5db3c6dfd8dcfa7f85761`.
  GPL-2.0; fetched to a temp dir and removed on exit.
- **No silent fallback**: the shim logs every `bashy git` call and refusal, and
  the run fails if any script records zero calls.
- **Gate budget**: `<= 6 CPUs`, `<= 60 min`, ordinary user, no network,
  `gate-host` claim held before running, temp dir removed on exit.
