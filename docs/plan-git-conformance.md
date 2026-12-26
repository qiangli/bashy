# Git Conformance Plan (Sprint #980)

Manager & builder: `agy-2931f7c0`. Release supervisor: `pool-kjfsijgwvmotofsu` (Esme).
Status: **branches only** until the release is tagged and Esme lifts the freeze.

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
| 1 | `119e62b48fac` | Runner and baseline | `tools/gitconformance/run.sh` on Linux gate lane (`git 2.56.1`, SHA-256 verified, real-git control, shim call-log proof, per-test-name output). No product changes. | 2h (runner now, 1 lane run after tag) |
| 2 | `e750b562bfee` | Never start system `git`; one clear refusal message | Stand-in `git` first on `PATH` never executes for `ls-remote`, `log --format`, `diff --cached --name-only`, HTTPS credential fill; refusal message names option + never points to host `git`. | 1d |
| 3 | `31da2d121df8` | One clear refusal for unserved options | Reuses `e750b562bfee` refusal message; generated refusal list + per-verb test proving refusal changes no file. | 1d |
| 4 | `5513fabd9e25` | Commands that can delete work are green (release gate) | `reset`, `clean`, `rm`, `stash`, `checkout`, `worktree` (+ `switch`, `restore`, `merge`, `revert`) all PASS / listed REFUSED / listed N/A; plus the 11 `git-loss-check.sh` cases as a release gate. | 2–3d |
| 5 | `5a084343092b` | Everyday commands classified, common options implemented | `add`, `commit`, `status`, `diff`, `log`, `branch`, `tag`, `clone`, `fetch`, `pull`, `push`; implement common options (incl. `checkout -f`), refuse the rest, file large items. | 2–3d |

## Hard Limits & Safeguards

- **Gate lane only**: `run.sh` refuses to run git's test suite on macOS (`Darwin`).
- **Pinned, unmodified, never vendored**: `git-2.56.1.tar.gz`,
  SHA-256 `fd0c0495427dc9ac445fdced8e36bb5eb6f233a14da5db3c6dfd8dcfa7f85761`.
  GPL-2.0; fetched to a temp dir and removed on exit.
- **No silent fallback**: `bashy git` shim logs every invocation to `$CALL_LOG`
  and fails the run if any script records zero calls through `bashy git`.
- **Gate budget**: `<= 6 CPUs`, `<= 60 min`, ordinary user, no network,
  `gate-host` claim held before running, temp dir removed on exit.
