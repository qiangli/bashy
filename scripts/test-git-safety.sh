#!/usr/bin/env bash
# scripts/test-git-safety.sh — Hermetic release gate for commands that can lose
# work in `bashy git` (Sprint 980, Story 5513fabd9e25 + yoke addfc0d25f93).
#
# Usage: scripts/test-git-safety.sh [/path/to/bashy]
# Works strictly inside a disposable temp directory; contains zero GPL test code.
set -euo pipefail

BIN="${1:-${BASHY_BIN:-${BASHY:-}}}"
if [[ -z "$BIN" ]]; then
  if [[ -x "./bin/bashy" ]]; then
    BIN="$PWD/bin/bashy"
  else
    echo "test-git-safety: pass bashy binary path or build bin/bashy first" >&2
    exit 2
  fi
fi
[[ -x "$BIN" ]] || { echo "test-git-safety: not executable: $BIN" >&2; exit 2; }
case "$BIN" in
  /*) ;;
  *) BIN="$PWD/$BIN" ;;
esac

TMP=$(mktemp -d "${TMPDIR:-/tmp}/bashy-git-safety.XXXXXXXX")
trap 'chmod -R u+rwx "$TMP" 2>/dev/null || true; rm -rf "$TMP"' EXIT HUP INT TERM

export HOME="$TMP/home"
export BASHY_HOME="$TMP/bashy-home"
export XDG_CACHE_HOME="$TMP/cache"
export XDG_CONFIG_HOME="$HOME/.config"
export BASHY_OTEL_SPOOL="$BASHY_HOME/spans.jsonl"
export BASHY_HINTS=off
export GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME="Safety Test"
export GIT_AUTHOR_EMAIL="safety@example.invalid"
export GIT_COMMITTER_NAME="Safety Test"
export GIT_COMMITTER_EMAIL="safety@example.invalid"
mkdir -p "$HOME" "$BASHY_HOME" "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME"

bgit() { "$BIN" git "$@"; }

FAILS=0
CASES=0

# Each case runs as "( ... ) && pass_case || fail_case", where bash ignores
# set -e: a check that is not the last command of its case needs "|| exit 1".

pass_case() {
  CASES=$((CASES + 1))
  printf 'PASS [%02d] %s\n' "$CASES" "$1"
}

fail_case() {
  CASES=$((CASES + 1))
  FAILS=$((FAILS + 1))
  printf 'FAIL [%02d] %s: %s\n' "$CASES" "$1" "$2" >&2
}

mkrepo() {
  local d="$1"
  rm -rf "$d"
  mkdir -p "$d/sub"
  (
    cd "$d"
    bgit init -q -b main .
    printf 'a\n' >a
    printf 'b\n' >b
    printf 's\n' >sub/s
    printf '.env\n' >.gitignore
    bgit add .
    bgit commit -qm init
    bgit branch other
  )
}

# 1. reset --hard keeps untracked and ignored files
mkrepo "$TMP/c1"
(
  cd "$TMP/c1"
  printf 'edit\n' >a
  printf 'untracked\n' >new
  printf 'secret\n' >.env
  bgit reset --hard >/dev/null 2>&1 || true
  [[ -f new && -f .env && "$(cat a)" == "a" ]]
) && pass_case "reset --hard keeps untracked and ignored files" || fail_case "reset --hard keeps untracked and ignored files" "lost untracked/ignored or failed to reset tracked"

# 2. rm refuses modified tracked file without -f
mkrepo "$TMP/c2"
(
  cd "$TMP/c2"
  printf 'modified\n' >b
  rc=0; bgit rm b >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 0 && -f b && "$(cat b)" == "modified" ]]
) && pass_case "rm refuses modified file without -f" || fail_case "rm refuses modified file without -f" "deleted modified file"

# 3. clean -fd from subfolder keeps parent untracked files
mkrepo "$TMP/c3"
(
  cd "$TMP/c3"
  printf 'keep\n' >new
  printf 'drop\n' >sub/new
  (cd sub && bgit clean -fd >/dev/null 2>&1) || true
  [[ -f new ]]
) && pass_case "clean -fd from subfolder keeps parent untracked work" || fail_case "clean -fd from subfolder keeps parent untracked work" "parent untracked file lost"

# 4. clean -fd preserves folder holding an ignored file
mkrepo "$TMP/c4"
(
  cd "$TMP/c4"
  mkdir -p x
  printf 'drop\n' >x/new
  printf 'secret\n' >x/.env
  bgit clean -fd >/dev/null 2>&1 || true
  [[ -f x/.env ]]
) && pass_case "clean -fd preserves folder with ignored file" || fail_case "clean -fd preserves folder with ignored file" "x/.env lost"

# 5. clean -fd preserves folder holding a nested git repository
mkrepo "$TMP/c5"
(
  cd "$TMP/c5"
  mkdir -p x/nested
  (cd x/nested && bgit init -q -b main . && printf 'keep\n' >k)
  bgit clean -fd >/dev/null 2>&1 || true
  [[ -f x/nested/k ]]
) && pass_case "clean -fd preserves folder with nested repository" || fail_case "clean -fd preserves folder with nested repository" "x/nested/k lost"

# 6. checkout -f BRANCH keeps untracked and ignored files
mkrepo "$TMP/c6"
(
  cd "$TMP/c6"
  printf 'edit\n' >a
  printf 'untracked\n' >new
  printf 'secret\n' >.env
  bgit checkout -f other >/dev/null 2>&1 || true
  [[ -f new && -f .env ]]
) && pass_case "checkout -f BRANCH keeps untracked and ignored files" || fail_case "checkout -f BRANCH keeps untracked and ignored files" "new or .env lost"

# 7. checkout -f -b NEW keeps untracked and ignored files
mkrepo "$TMP/c7"
(
  cd "$TMP/c7"
  printf 'edit\n' >a
  printf 'untracked\n' >new
  printf 'secret\n' >.env
  bgit checkout -f -b fresh >/dev/null 2>&1 || true
  [[ -f new && -f .env ]]
) && pass_case "checkout -f -b NEW keeps untracked and ignored files" || fail_case "checkout -f -b NEW keeps untracked and ignored files" "new or .env lost"

# 8. stash keeps ignored files
mkrepo "$TMP/c8"
(
  cd "$TMP/c8"
  printf 'edit\n' >a
  printf 'secret\n' >.env
  bgit stash >/dev/null 2>&1 || true
  [[ -f .env ]]
) && pass_case "stash keeps ignored files" || fail_case "stash keeps ignored files" ".env lost"

# 9. worktree remove refuses a submodule checkout
mkrepo "$TMP/c9sub"
mkrepo "$TMP/c9"
(
  cd "$TMP/c9"
  mkdir -p .git/modules/modx modx
  cp -R "$TMP/c9sub/.git/." .git/modules/modx/
  printf 'gitdir: ../.git/modules/modx\n' >modx/.git
  printf 'sub\n' >modx/a
  printf '[submodule "modx"]\n\tpath = modx\n\turl = %s\n' "$TMP/c9sub" >.gitmodules
  rc=0; bgit worktree remove modx >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 0 && -f modx/a && -f .git/modules/modx/HEAD ]]
) && pass_case "worktree remove refuses submodule" || fail_case "worktree remove refuses submodule" "submodule files lost or exit 0"

# 10. worktree remove refuses locked worktree
mkrepo "$TMP/c10"
(
  cd "$TMP/c10"
  bgit worktree add "$TMP/c10w" -b w10 >/dev/null 2>&1
  : >".git/worktrees/$(basename "$TMP/c10w")/locked"
  rc=0; bgit worktree remove "$TMP/c10w" >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 0 && -f "$TMP/c10w/a" ]]
) && pass_case "worktree remove refuses locked worktree" || fail_case "worktree remove refuses locked worktree" "locked worktree removed"

# 11. worktree remove refuses worktree belonging to another repository
mkrepo "$TMP/c11o"
mkrepo "$TMP/c11"
(
  cd "$TMP/c11o"
  bgit worktree add "$TMP/c11w" -b w11 >/dev/null 2>&1
  cd "$TMP/c11"
  rc=0; bgit worktree remove "$TMP/c11w" >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 0 && -f "$TMP/c11w/a" ]]
) && pass_case "worktree remove refuses foreign worktree" || fail_case "worktree remove refuses foreign worktree" "foreign worktree removed"

# 12. core.worktree pointing elsewhere never destroys files in current folder
mkrepo "$TMP/c12"
(
  cd "$TMP/c12"
  mkdir -p "$TMP/c12wt"
  bgit config core.worktree "$TMP/c12wt"
  printf 'PRECIOUS\n' >a
  printf 'UNTRACKED\n' >keep
  bgit reset --hard >/dev/null 2>&1 || true
  bgit clean -fd >/dev/null 2>&1 || true
  bgit stash >/dev/null 2>&1 || true
  bgit rm -f a >/dev/null 2>&1 || true
  bgit checkout -- . >/dev/null 2>&1 || true
  [[ "$(cat a)" == "PRECIOUS" && "$(cat keep)" == "UNTRACKED" ]]
) && pass_case "core.worktree elsewhere protects current folder" || fail_case "core.worktree elsewhere protects current folder" "current folder mutated"

# 13. GIT_WORK_TREE pointing elsewhere never destroys files in current folder
mkrepo "$TMP/c13"
(
  cd "$TMP/c13"
  mkdir -p "$TMP/c13wt"
  printf 'PRECIOUS\n' >a
  printf 'UNTRACKED\n' >keep
  GIT_WORK_TREE="$TMP/c13wt" GIT_DIR="$PWD/.git" "$BIN" git reset --hard >/dev/null 2>&1 || true
  GIT_WORK_TREE="$TMP/c13wt" GIT_DIR="$PWD/.git" "$BIN" git clean -fd >/dev/null 2>&1 || true
  GIT_WORK_TREE="$TMP/c13wt" GIT_DIR="$PWD/.git" "$BIN" git stash >/dev/null 2>&1 || true
  GIT_WORK_TREE="$TMP/c13wt" GIT_DIR="$PWD/.git" "$BIN" git rm -f a >/dev/null 2>&1 || true
  [[ "$(cat a)" == "PRECIOUS" && "$(cat keep)" == "UNTRACKED" ]]
) && pass_case "GIT_WORK_TREE elsewhere protects current folder" || fail_case "GIT_WORK_TREE elsewhere protects current folder" "current folder mutated"

# 14a. clean -fd respects default XDG git/ignore when core.excludesfile is unset
mkrepo "$TMP/c14a"
(
  cd "$TMP/c14a"
  mkdir -p "$XDG_CONFIG_HOME/git"
  printf 'xdg.keep\n' >"$XDG_CONFIG_HOME/git/ignore"
  printf '1\n' >xdg.keep
  printf '3\n' >junk.drop
  bgit clean -fd >/dev/null 2>&1
  [[ -f xdg.keep && ! -e junk.drop ]]
) && pass_case "clean -fd honors default XDG git/ignore" || fail_case "clean -fd honors default XDG git/ignore" "XDG-ignored file deleted or junk left"

# 14b. clean -fd respects configured core.excludesfile
mkrepo "$TMP/c14b"
(
  cd "$TMP/c14b"
  printf 'global.keep\n' >"$TMP/global.ig"
  bgit config core.excludesfile "$TMP/global.ig"
  printf '2\n' >global.keep
  printf '3\n' >junk.drop
  bgit clean -fd >/dev/null 2>&1
  [[ -f global.keep && ! -e junk.drop ]]
) && pass_case "clean -fd honors configured core.excludesfile" || fail_case "clean -fd honors configured core.excludesfile" "excludesfile-ignored file deleted or junk left"

# 15. stash pop over conflicting commit never overwrites newer commit or drops stash
mkrepo "$TMP/c15"
(
  cd "$TMP/c15"
  printf 'stashed\n' >a
  bgit stash >/dev/null 2>&1
  printf 'committed\n' >a
  bgit add a && bgit commit -qm newer
  rc=0; bgit stash pop >/dev/null 2>&1 || rc=$?
  entries=$(bgit stash list | wc -l | tr -d ' ')
  [[ $rc -ne 0 && "$entries" == "1" && "$(cat a)" != "stashed" ]]
) && pass_case "stash pop conflict preserves committed work and stash entry" || fail_case "stash pop conflict preserves committed work and stash entry" "stash silently overwrote or dropped"

# 16. stash push refuses held index.lock
mkrepo "$TMP/c16"
(
  cd "$TMP/c16"
  printf 'local\n' >a
  : >.git/index.lock
  rc=0; bgit stash push >/dev/null 2>&1 || rc=$?
  rm -f .git/index.lock
  [[ $rc -ne 0 && "$(cat a)" == "local" ]]
) && pass_case "stash push refuses held index.lock" || fail_case "stash push refuses held index.lock" "ran past index.lock"

# 17. reset --hard inside .git refuses
mkrepo "$TMP/c17"
(
  cd "$TMP/c17"
  printf 'local\n' >a
  rc=0; (cd .git && bgit reset --hard >/dev/null 2>&1) || rc=$?
  [[ $rc -ne 0 && "$(cat a)" == "local" ]]
) && pass_case "reset --hard inside .git refuses" || fail_case "reset --hard inside .git refuses" "overwrote working tree from .git"

# 18. checkout HEAD and @ keep current branch attached
mkrepo "$TMP/c18"
(
  cd "$TMP/c18"
  bgit checkout HEAD >/dev/null 2>&1
  [[ "$(cat .git/HEAD)" == "ref: refs/heads/main" ]] || exit 1
  bgit checkout @ >/dev/null 2>&1
  [[ "$(cat .git/HEAD)" == "ref: refs/heads/main" ]]
) && pass_case "checkout HEAD and @ stay on branch" || fail_case "checkout HEAD and @ stay on branch" "detached HEAD unexpectedly"

# 19. GIT_INDEX_FILE isolates staging from .git/index
mkrepo "$TMP/c19"
(
  cd "$TMP/c19"
  printf 'extra\n' >extra
  GIT_INDEX_FILE="$PWD/.git/alt-index" "$BIN" git add extra >/dev/null 2>&1
  ! bgit ls-files | grep -qx 'extra'
) && pass_case "GIT_INDEX_FILE leaves .git/index untouched" || fail_case "GIT_INDEX_FILE leaves .git/index untouched" "mutated main index"

# 20. Failing pre-commit, commit-msg, and pre-push hooks stop commits and pushes
if [[ "$(uname -s)" != MINGW* && "$(uname -s)" != MSYS* && "$(uname -s)" != Windows_NT ]]; then
  mkrepo "$TMP/c20"
  (
    cd "$TMP/c20"
    bgit init -q --bare "$TMP/c20-up.git"
    bgit remote add origin "$TMP/c20-up.git"
    mkdir -p .git/hooks
    head_before=$(bgit rev-parse HEAD)
    for h in pre-commit commit-msg; do
      printf '#!/bin/sh\nexit 1\n' >".git/hooks/$h"
      chmod +x ".git/hooks/$h"
      printf 'bad\n' >a
      bgit add a
      rc=0; bgit commit -m "blocked" >/dev/null 2>&1 || rc=$?
      rm -f ".git/hooks/$h"
      [[ $rc -ne 0 && "$(bgit rev-parse HEAD)" == "$head_before" ]] || exit 1
    done
    bgit commit -m "ok" >/dev/null 2>&1
    printf '#!/bin/sh\nexit 1\n' >.git/hooks/pre-push
    chmod +x .git/hooks/pre-push
    rc=0; bgit push origin main >/dev/null 2>&1 || rc=$?
    [[ $rc -ne 0 ]]
  ) && pass_case "failing pre-commit, commit-msg, and pre-push hooks block writes" || fail_case "failing pre-commit, commit-msg, and pre-push hooks block writes" "hook failure ignored"
fi

# 21. fetch into currently checked-out branch refuses
mkrepo "$TMP/c21"
(
  cd "$TMP/c21"
  head_main=$(bgit rev-parse HEAD)
  bgit checkout -q -b side
  printf 'side\n' >side
  bgit add side && bgit commit -qm side
  bgit checkout -q main
  rc=0; bgit fetch . side:main >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 0 && "$(bgit rev-parse HEAD)" == "$head_main" ]]
) && pass_case "fetch into checked-out branch refuses" || fail_case "fetch into checked-out branch refuses" "moved checked-out branch"

# 22. init and -C through symlink/../target resolve physically, never lexically
if [[ "$(uname -s)" != MINGW* && "$(uname -s)" != MSYS* && "$(uname -s)" != Windows_NT ]]; then
  (
    mkdir -p "$TMP/c22/deep/sub" "$TMP/c22/r" "$TMP/c22/deep/r"
    ln -s "deep/sub" "$TMP/c22/link"
    cd "$TMP/c22"
    bgit init -q -b main r
    bgit init -q -b main deep/r
    bgit init link/../created >/dev/null 2>&1
    [[ -f deep/created/.git/HEAD && ! -e created ]] || exit 1
    got_top=$(bgit -C link/../r rev-parse --show-toplevel)
    want_top=$(cd deep/r && pwd -P)
    [[ "$got_top" == "$want_top" ]]
  ) && pass_case "init and -C through linked parent resolve physically" || fail_case "init and -C through linked parent resolve physically" "wrote or resolved lexical sibling"
fi

# 23. refused commit leaves .git/objects and .git/index untouched
mkrepo "$TMP/c23"
(
  cd "$TMP/c23"
  # Two equal files renamed at once: which became which is ambiguous.
  printf 'same\n' >t1
  printf 'same\n' >t2
  bgit add t1 t2 && bgit commit -qm twins || exit 1
  bgit mv t1 u1 && bgit mv t2 u2 || exit 1
  printf 'unstaged edit\n' >a
  before_objs=$(find .git/objects -type f | LC_ALL=C sort)
  cp .git/index "$TMP/c23.idx"
  rc=0; bgit commit -a -m "ambiguous renames and edit" >/dev/null 2>&1 || rc=$?
  after_objs=$(find .git/objects -type f | LC_ALL=C sort)
  [[ $rc -ne 0 && "$before_objs" == "$after_objs" ]] && cmp -s .git/index "$TMP/c23.idx"
) && pass_case "refused commit leaves .git/objects and .git/index untouched" || fail_case "refused commit leaves .git/objects and .git/index untouched" "mutated objects or index on refusal"

# 24. reset HEAD on unborn branch fails non-zero while bare reset unstages
(
  mkdir -p "$TMP/c24"
  cd "$TMP/c24"
  bgit init -q -b main .
  printf 'x\n' >x
  bgit add x
  rc=0; bgit reset HEAD >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 0 ]] || exit 1
  bgit reset >/dev/null 2>&1
  [[ -z "$(bgit ls-files)" ]]
) && pass_case "reset HEAD fails on unborn branch while bare reset unstages" || fail_case "reset HEAD fails on unborn branch while bare reset unstages" "silent exit 0 on unborn reset HEAD"

# 25. ambiguous checkout <name> <file> without -- fails non-zero
mkrepo "$TMP/c25"
(
  cd "$TMP/c25"
  bgit branch a
  rc=0; bgit checkout a b >/dev/null 2>&1 || rc=$?
  [[ $rc -ne 0 ]]
) && pass_case "ambiguous checkout without -- refuses" || fail_case "ambiguous checkout without -- refuses" "silently treated ambiguous name as rev"

# 26. push rejects empty remote "" and ambiguous branch+tag refspec before pushing
mkrepo "$TMP/c26"
(
  cd "$TMP/c26"
  bgit init -q --bare "$TMP/c26-up.git"
  bgit remote add origin "$TMP/c26-up.git"
  rc1=0; bgit push "" main >/dev/null 2>&1 || rc1=$?
  bgit branch dup
  bgit tag dup
  rc2=0; bgit push origin dup >/dev/null 2>&1 || rc2=$?
  [[ $rc1 -ne 0 && $rc2 -ne 0 ]]
) && pass_case "push rejects empty remote and ambiguous branch/tag refspec" || fail_case "push rejects empty remote and ambiguous branch/tag refspec" "pushed on empty remote or ambiguous ref"

# 27. a file replaced by a folder, or a folder by a file, commits in full or
# is refused; either way the work on disk stays
swap_case() {
  local d="$TMP/c27-$1-$2" rc=0 want got
  mkrepo "$d"
  (
    cd "$d"
    if [[ $1 == file2dir ]]; then
      rm a && mkdir a && printf 'new work\n' >a/x || exit 1
      want=a/x path=a
    else
      rm -r sub && printf 'new work\n' >sub || exit 1
      want=sub path=sub
    fi
    before=$(bgit rev-parse HEAD) || exit 1
    case $2 in
      all) bgit add -A >/dev/null 2>&1 && bgit commit -qm swap >/dev/null 2>&1 || rc=$? ;;
      tracked) bgit commit -qam swap >/dev/null 2>&1 || rc=$? ;;
      only) bgit commit -qm swap -- "$path" >/dev/null 2>&1 || rc=$? ;;
    esac
    [[ -f $want && "$(cat "$want")" == "new work" ]] || exit 1
    if [[ $rc -ne 0 ]]; then
      [[ "$(bgit rev-parse HEAD)" == "$before" ]]
    elif [[ $2 == all ]]; then
      got=$(bgit show "HEAD:$want") || exit 1
      [[ "$got" == "new work" ]]
    else
      # As in git, only the removal is recorded; the new path stays untracked.
      got=$(bgit ls-tree -r --name-only HEAD) || exit 1
      [[ -n "$got" ]] && ! grep -qxE "$path|$path/.*" <<<"$got"
    fi
  )
}
for swap in file2dir dir2file; do
  for how in all tracked only; do
    swap_case "$swap" "$how" && pass_case "$swap then commit ($how) keeps the work" || fail_case "$swap then commit ($how) keeps the work" "work lost, or commit incomplete"
  done
done

if [[ $FAILS -ne 0 ]]; then
  printf 'test-git-safety: %d/%d cases FAILED\n' "$FAILS" "$CASES" >&2
  exit 1
fi
printf 'test-git-safety: all %d/%d work-loss release-gate cases PASSED\n' "$CASES" "$CASES"
