#!/usr/bin/env bash
# Named test groups over `go list ./...` (manifest: scripts/test-groups.txt).
#
#   test-groups.sh --list                 group -> packages
#   test-groups.sh --check                fail-closed: every root package (union
#                                         over linux/darwin/windows) has exactly
#                                         one home group; no unknown entries
#   test-groups.sh [--dry-run] run G...   run groups as parallel local lanes
#   test-groups.sh [--dry-run] shards G P run package P in group G as parallel
#                                         test-name shards from one test binary
#   test-groups.sh --parse-log FILE       extract test/status/seconds TSV
#   test-groups.sh --compare TSV_A TSV_B  compare two runs by test name & status
#   test-groups.sh --rebalance G P TSV [N] emit LPT-balanced @s1..@sN lines
#
# A manifest entry whose directory holds its own go.mod is a nested module: it
# is tested with `go -C <dir> test ./...` and the check requires that module to
# list packages, so packages may leave the root `go list ./...` when they move
# into their own module without failing the check.
#
# Optional shard lines (4 fields):
#   <group> <package> @<shard> <Test>|<Test>...
#   Shard @solo runs alone after parallel shards finish. Unlisted tests land
#   automatically in remainder shards (rest-1, rest-2, ...); the runner fails
#   closed if the shards do not cover the compiled binary's test list exactly.
#
# Cache: core/agentos/frontend/tooling/examples run without -count=1, so Go's
# content-keyed test cache reuses unchanged results; e2e always runs -count=1.
# Each group writes <out>/<group>.log and <out>/<group>.tsv with one row per
# package: group, package, ok|FAIL|notests, seconds, reuse|fresh.
#
# Environment:
#   BASHY_TEST_GROUP_TIMEOUT  go test -timeout per test binary (default 45m)
#   BASHY_TEST_GROUP_OUT      result directory (default bin/test-groups)
#   BASHY_TEST_GROUP_SERIAL=1 run the named groups one after another
#   BASHY_TEST_GROUPS_FILE    manifest override (tests of this script)
#   BASHY_TEST_SHARD=0        disable automatic sharding in `run`
#   BASHY_TEST_SHARD_JOBS     override concurrency cap for shards
#   BASHY_TEST_SHARD_MEM_MB   assumed memory budget per shard (default 1536)
#   BASHY_TEST_SHARD_BIN      reuse a prebuilt test binary instead of go test -c
#   BASHY_TEST_SHARD_REST_MAX max tests per remainder shard (default 200)
#   BASHY_TEST_SHARD_COUNT    override -test.count for shard runs (e.g. 1)
#   BASHY_TEST_SHARD_TIMEOUT  per-shard -test.timeout (default 15m)
set -euo pipefail

repo=$(CDPATH='' cd -P "$(dirname "$0")/.." && pwd)
cd "$repo"
export GOWORK=${GOWORK:-off}
manifest=${BASHY_TEST_GROUPS_FILE:-$repo/scripts/test-groups.txt}
known_groups='core agentos frontend tooling examples e2e'
timeout=${BASHY_TEST_GROUP_TIMEOUT:-45m}
out=${BASHY_TEST_GROUP_OUT:-$repo/bin/test-groups}
dry=0

die() { echo "test-groups: $*" >&2; exit 2; }
usage() { sed -n '2,25s/^# \{0,1\}//p' "$0"; }

[ -f "$manifest" ] || die "missing manifest $manifest"
modpath=""
ensure_modpath() {
  [ -n "$modpath" ] || modpath=$(go list -m)
}

# entries: group <TAB> ./pkg <TAB> tests-or-dash (comments, blanks and @shard lines dropped).
entries() {
  awk 'NF && $1 !~ /^#/ && $3 !~ /^@/ {
         if (NF > 3) { print "test-groups: too many fields: " $0 > "/dev/stderr"; exit 2 }
         printf "%s\t%s\t%s\n", $1, $2, (NF == 3 ? $3 : "-") }' "$manifest"
}
# shard_entries <group> <pkg>: shard <TAB> Test|Test|... for @shard lines.
shard_entries() {
  local want_g=$1 want_p=$2
  awk -v g="$want_g" -v p="$want_p" '
    NF && $1 !~ /^#/ && $3 ~ /^@/ && $1 == g && $2 == p {
      if (NF != 4) { print "test-groups: shard line needs 4 fields: " $0 > "/dev/stderr"; exit 2 }
      s = substr($3, 2)
      if (s == "" || s !~ /^[A-Za-z0-9._-]+$/) {
        print "test-groups: invalid shard name: " $3 > "/dev/stderr"; exit 2
      }
      print s "\t" $4
    }' "$manifest"
}
has_shards() {
  [ -n "$(shard_entries "$1" "$2")" ]
}
is_module() { [ "$1" != . ] && [ -f "$1/go.mod" ]; }
# root packages as ./rel, for the current GOOS or the union over several.
root_pkgs() {
  local os
  ensure_modpath
  for os in "$@"; do GOOS=$os go list ./...; done |
    sed "s|^$modpath\$|.|; s|^$modpath/|./|" | sort -u
}

check() {
  local tmp rc=0 g p t name
  tmp=$(mktemp -d)
  entries >"$tmp/entries"
  root_pkgs linux darwin windows >"$tmp/universe"
  while IFS=$'\t' read -r g p t; do
    case " $known_groups " in *" $g "*) ;; *) echo "unknown group: $g ($p)"; rc=1 ;; esac
    case "$p" in ./*|.) ;; *) echo "package must be ./relative: $p"; rc=1 ;; esac
    if [ "$t" != - ]; then
      [ "$g" = e2e ] || { echo "test list outside e2e: $g $p"; rc=1; }
      is_module "$p" && { echo "test list on a nested module: $p"; rc=1; }
      for name in ${t//|/ }; do
        grep -qs "^func $name(" "$p"/*_test.go || { echo "unknown test: $p $name"; rc=1; }
      done
    elif is_module "$p"; then
      [ -n "$(go -C "$p" list ./... 2>/dev/null)" ] || { echo "nested module lists no packages: $p"; rc=1; }
      echo "$p" >>"$tmp/modules"
    else
      grep -qxF "$p" "$tmp/universe" || { echo "unknown package: $p"; rc=1; }
    fi
  done <"$tmp/entries"
  awk -F'\t' '$3 == "-" { print $2 }' "$tmp/entries" | sort >"$tmp/homes"
  uniq -d "$tmp/homes" | sed 's/^/package in two groups: /' | grep . && rc=1
  comm -23 "$tmp/universe" <(sort -u "$tmp/homes") | sed 's/^/missing from every group: /' | grep . && rc=1
  # A split-out test list needs a home group that runs the rest of the package.
  awk -F'\t' '$3 != "-" { print $2 }' "$tmp/entries" | sort -u |
    comm -23 - <(awk -F'\t' '$3 == "-" && $1 != "e2e" { print $2 }' "$tmp/entries" | sort -u) |
    sed 's/^/e2e test list without a non-e2e home: /' | grep . && rc=1
  local roots mods=0
  roots=$(wc -l <"$tmp/universe" | tr -d ' ')
  [ -f "$tmp/modules" ] && mods=$(wc -l <"$tmp/modules" | tr -d ' ')
  rm -rf "$tmp"
  if [ "$rc" -ne 0 ]; then echo 'test-groups: --check FAIL' >&2; return 1; fi
  echo "test-groups: --check PASS ($roots root packages, $mods nested modules)"
}

list() {
  local g
  for g in $known_groups; do
    entries | awk -F'\t' -v g="$g" '$1 == g { n++; l = l "  " $2 ($3 == "-" ? "" : "  -run ^(" $3 ")$") "\n" }
      END { printf "%s (%d)\n%s", g, n, l }'
  done
}

# invoke <group> <dir-or-dot> <go test args...>: run (or print) one go test and
# append its per-package rows to <group>.tsv.
invoke() {
  local g=$1 dir=$2; shift 2
  local -a cmd=(go)
  [ "$dir" = . ] || cmd+=(-C "$dir")
  cmd+=(test -timeout "$timeout" "$@")
  if [ "$dry" = 1 ]; then
    if [ "$dir" = . ]; then printf '%s:' "$g"; else printf '%s: GOTOOLCHAIN=%s' "$g" "$root_tc"; fi
    printf ' %q' "${cmd[@]}"; echo; return 0
  fi
  local rc=0
  if [ "$dir" = . ]; then "${cmd[@]}" >"$out/$g.part" 2>&1 || rc=$?
  else GOTOOLCHAIN=$root_tc "${cmd[@]}" >"$out/$g.part" 2>&1 || rc=$?; fi
  cat "$out/$g.part" >>"$out/$g.log"
  awk -F'\t' -v g="$g" -v OFS='\t' '
    $1 ~ /^ok/   { r = ($3 ~ /cached/) ? "reuse" : "fresh"; s = ($3 ~ /cached/) ? 0 : $3; sub(/s$/, "", s); print g, $2, "ok", s, r }
    $1 ~ /^FAIL/ && NF >= 2 { p = $2; sub(/ .*/, "", p); s = $3; sub(/s$/, "", s); print g, p, "FAIL", (s == "" ? 0 : s), "fresh" }
    $1 ~ /^\?/   { print g, $2, "notests", 0, "-" }' "$out/$g.part" >>"$out/$g.tsv"
  rm -f "$out/$g.part"
  return "$rc"
}

run_group() {
  local g=$1 p t rc=0
  local -a plain=() count=()
  [ "$g" = e2e ] && count=(-count=1)
  local here log=; here=$(root_pkgs "$(go env GOOS)")
  [ "$dry" = 1 ] || log=$out/$g.log
  if [ "$dry" = 0 ]; then : >"$out/$g.log"; printf 'group\tpackage\tstatus\tseconds\tlabel\n' >"$out/$g.tsv"; fi
  while IFS=$'\t' read -r p t; do
    [ "$t" = - ] || continue
    if is_module "$p"; then invoke "$g" "$p" ${count[@]+"${count[@]}"} ./... || rc=1; continue; fi
    grep -qxF "$p" <<<"$here" || { echo "$g: skip $p (not built for $(go env GOOS))" >>"${log:-/dev/stderr}"; continue; }
    if [ "${BASHY_TEST_SHARD:-1}" != 0 ] && has_shards "$g" "$p"; then
      run_shards "$g" "$p" || rc=1
      continue
    fi
    # A package with tests split out to e2e runs alone with the matching -skip.
    t=$(entries | awk -F'\t' -v p="$p" '$1 == "e2e" && $2 == p && $3 != "-" { print $3 }')
    if [ -n "$t" ] && [ "$g" != e2e ]; then
      invoke "$g" . ${count[@]+"${count[@]}"} -skip "^(${t//$'\n'/|})\$" "$p" || rc=1
    else
      plain+=("$p")
    fi
  done < <(entries | awk -F'\t' -v g="$g" -v OFS='\t' '$1 == g { print $2, $3 }')
  if [ "${#plain[@]}" -gt 0 ]; then invoke "$g" . ${count[@]+"${count[@]}"} "${plain[@]}" || rc=1; fi
  if [ "$g" = e2e ]; then
    while IFS=$'\t' read -r p t; do
      grep -qxF "$p" <<<"$here" || continue
      invoke "$g" . -count=1 -run "^($t)\$" "$p" || rc=1
    done < <(entries | awk -F'\t' -v OFS='\t' '$1 == "e2e" && $3 != "-" { print $2, $3 }')
  fi
  return "$rc"
}

detect_cpus() {
  local c=''
  if command -v nproc >/dev/null 2>&1; then c=$(nproc 2>/dev/null || true); fi
  if [ -z "$c" ] && command -v sysctl >/dev/null 2>&1; then c=$(sysctl -n hw.ncpu 2>/dev/null || true); fi
  if [ -z "$c" ] && command -v getconf >/dev/null 2>&1; then c=$(getconf _NPROCESSORS_ONLN 2>/dev/null || true); fi
  case "$c" in ''|*[!0-9]*|0) c=4 ;; esac
  echo "$c"
}

detect_mem_mb() {
  local m=''
  if [ -r /proc/meminfo ]; then
    m=$(awk '/^MemAvailable:/ { print int($2/1024); exit }' /proc/meminfo)
    [ -n "$m" ] || m=$(awk '/^MemTotal:/ { print int($2/1024); exit }' /proc/meminfo)
  fi
  if [ -z "$m" ] && command -v sysctl >/dev/null 2>&1; then
    local bytes
    bytes=$(sysctl -n hw.memsize 2>/dev/null || true)
    case "$bytes" in ''|*[!0-9]*|0) ;; *) m=$((bytes / 1048576)) ;; esac
  fi
  case "$m" in ''|*[!0-9]*|0) m=8192 ;; esac
  echo "$m"
}

detect_jobs() {
  local cpus=$1 mem_mb=$2 per_mb=$3 cpu_cap mem_cap j
  if [ -n "${BASHY_TEST_SHARD_JOBS:-}" ]; then
    case "$BASHY_TEST_SHARD_JOBS" in ''|*[!0-9]*|0) die "invalid BASHY_TEST_SHARD_JOBS=$BASHY_TEST_SHARD_JOBS" ;; esac
    echo "$BASHY_TEST_SHARD_JOBS"
    return 0
  fi
  # Each agentos shard spawns child processes (go/bashy/agents), so give each
  # concurrent shard ~4 CPUs to avoid CPU/IO starvation and wall-clock flakes.
  cpu_cap=$((cpus / 4)); [ "$cpu_cap" -ge 1 ] || cpu_cap=1
  mem_cap=$((mem_mb / per_mb)); [ "$mem_cap" -ge 1 ] || mem_cap=1
  j=$cpu_cap
  [ "$mem_cap" -lt "$j" ] && j=$mem_cap
  echo "$j"
}

# parse_go_test_log <logfile>: emit top-level "test<TAB>status<TAB>seconds".
parse_go_test_log() {
  local file=$1
  [ -f "$file" ] || die "missing log file: $file"
  awk -F' ' '
    /^--- (PASS|FAIL|SKIP): Test[^ ]* \([0-9.]+s\)/ {
      st = $2; sub(/:$/, "", st)
      name = $3
      sec = $4; gsub(/[()s]/, "", sec)
      print name "\t" st "\t" sec
    }' "$file"
}

# compare_results <tsv-a> <tsv-b>: compare two test result TSVs by test name & status.
# Accepts either 3-col (test, status, seconds) or 4-col (shard, test, status, seconds).
compare_results() {
  local fa=$1 fb=$2 tmp rc=0
  [ -f "$fa" ] || die "missing TSV: $fa"
  [ -f "$fb" ] || die "missing TSV: $fb"
  tmp=$(mktemp -d)
  normalize_tsv() {
    awk -F'\t' '
      NR == 1 && ($1 == "test" || $1 == "shard") { next }
      NF == 3 { print $1 "\t" $2 }
      NF >= 4 { print $2 "\t" $3 }
    ' "$1" | sort -u
  }
  normalize_tsv "$fa" >"$tmp/a"
  normalize_tsv "$fb" >"$tmp/b"
  local na nb
  na=$(wc -l <"$tmp/a" | tr -d ' ')
  nb=$(wc -l <"$tmp/b" | tr -d ' ')
  if ! diff -u "$tmp/a" "$tmp/b" >"$tmp/diff"; then
    echo "compare: MISMATCH (a=$na tests, b=$nb tests)" >&2
    sed -n '1,120p' "$tmp/diff" >&2
    rc=1
  else
    local pa pb fa_c fb_c sa sb
    pa=$(awk -F'\t' '$2=="PASS"{c++} END{print c+0}' "$tmp/a")
    pb=$(awk -F'\t' '$2=="PASS"{c++} END{print c+0}' "$tmp/b")
    fa_c=$(awk -F'\t' '$2=="FAIL"{c++} END{print c+0}' "$tmp/a")
    fb_c=$(awk -F'\t' '$2=="FAIL"{c++} END{print c+0}' "$tmp/b")
    sa=$(awk -F'\t' '$2=="SKIP"{c++} END{print c+0}' "$tmp/a")
    sb=$(awk -F'\t' '$2=="SKIP"{c++} END{print c+0}' "$tmp/b")
    echo "compare: EXACT MATCH ($na tests; PASS=$pa FAIL=$fa_c SKIP=$sa vs PASS=$pb FAIL=$fb_c SKIP=$sb)"
  fi
  rm -rf "$tmp"
  return "$rc"
}

# rebalance_shards <group> <pkg> <timings.tsv> [num-shards]:
# Emit LPT-balanced "<group> <pkg> @s1..@sN <Test|...>" lines from measured timings.
# Input TSV may be 3-col (test, status, seconds) or 4-col (shard, test, status, seconds).
rebalance_shards() {
  local g=$1 p=$2 tsv=$3 n=${4:-12}
  [ -f "$tsv" ] || die "missing timings TSV: $tsv"
  case "$n" in ''|*[!0-9]*|0) die "invalid shard count: $n" ;; esac
  awk -F'\t' -v g="$g" -v p="$p" -v n="$n" '
    NR == 1 && ($1 == "test" || $1 == "shard") { next }
    {
      if (NF == 3) { name = $1; sec = $3 + 0 }
      else if (NF >= 4) { name = $2; sec = $4 + 0 }
      else next
      if (name !~ /^Test/) next
      if (!(name in dur) || sec > dur[name]) dur[name] = sec
    }
    END {
      # Only pin tests taking >= 1.0s (or top tests); fast tests stay in auto-balanced rest-N.
      m = 0
      for (name in dur) {
        if (dur[name] >= 1.0) {
          m++
          names[m] = name
          durs[m] = dur[name]
        }
      }
      # Simple selection sort descending by duration (m is small, typically < 300).
      for (i = 1; i <= m; i++) {
        best = i
        for (j = i + 1; j <= m; j++) {
          if (durs[j] > durs[best] || (durs[j] == durs[best] && names[j] < names[best])) best = j
        }
        if (best != i) {
          tn = names[i]; names[i] = names[best]; names[best] = tn
          td = durs[i];  durs[i]  = durs[best];  durs[best]  = td
        }
      }
      for (b = 1; b <= n; b++) load[b] = 0
      for (i = 1; i <= m; i++) {
        minb = 1
        for (b = 2; b <= n; b++) {
          if (load[b] < load[minb]) minb = b
        }
        load[minb] += durs[i]
        if (bucket[minb] == "") bucket[minb] = names[i]
        else bucket[minb] = bucket[minb] "|" names[i]
        bcount[minb]++
      }
      printf "# Balanced %d slow tests (>=1.0s) into %d shards for %s (%s)\n", m, n, g, p
      for (b = 1; b <= n; b++) {
        if (bucket[b] == "") continue
        printf "# s%d: %d tests, %.1fs\n", b, bcount[b], load[b]
        printf "%s %s @s%d %s\n", g, p, b, bucket[b]
      }
    }' "$tsv"
}

run_one_shard() {
  local s=$1 bin=$2 pkgdir=$3 sout=$4 stimeout=$5 scount=$6
  local sroot=$sout/tmp/$s
  local log=$sout/$s.log
  local tfile=$sout/$s.time
  local rcfile=$sout/$s.rc
  local regex start_s end_s rc=0

  mkdir -p "$sroot/home" "$sroot/tmp" "$sroot/gotmp" "$sroot/xdg-config" "$sroot/xdg-cache" "$sroot/xdg-data"
  regex="^($(paste -sd'|' "$sout/plan/$s.tests"))\$"

  local -a args=(-test.v "-test.timeout=$stimeout")
  [ -n "$scount" ] && args+=("-test.count=$scount")
  args+=("-test.run=$regex")

  start_s=$(date +%s)
  (
    cd "$pkgdir"
    HOME="$sroot/home" \
    TMPDIR="$sroot/tmp" \
    GOTMPDIR="$sroot/gotmp" \
    XDG_CONFIG_HOME="$sroot/xdg-config" \
    XDG_CACHE_HOME="$sroot/xdg-cache" \
    XDG_DATA_HOME="$sroot/xdg-data" \
    "$bin" "${args[@]}"
  ) >"$log" 2>&1 || rc=$?
  end_s=$(date +%s)

  echo "$((end_s - start_s))" >"$tfile"
  echo "$rc" >"$rcfile"
  if [ "$rc" -eq 0 ]; then
    rm -rf "$sroot"
  fi
  return "$rc"
}

run_shards() {
  local g=$1 p=$2
  local pkgdir=$repo/${p#./}
  [ -d "$pkgdir" ] || die "package directory not found: $pkgdir"
  local sout=$out/shards-$g-$(echo "${p#./}" | tr '/' '_')
  local bin=${BASHY_TEST_SHARD_BIN:-$sout/pkg.test}
  local stimeout=${BASHY_TEST_SHARD_TIMEOUT:-15m}
  local scount=${BASHY_TEST_SHARD_COUNT:-}
  local rest_max=${BASHY_TEST_SHARD_REST_MAX:-200}
  local per_mb=${BASHY_TEST_SHARD_MEM_MB:-1536}
  local cpus mem_mb jobs

  cpus=$(detect_cpus)
  mem_mb=$(detect_mem_mb)
  jobs=$(detect_jobs "$cpus" "$mem_mb" "$per_mb")

  rm -rf "$sout"
  mkdir -p "$sout/plan" "$sout/tmp"

  local t_build_start t_build_end build_s=0
  if [ -n "${BASHY_TEST_SHARD_BIN:-}" ]; then
    [ -x "$bin" ] || die "BASHY_TEST_SHARD_BIN is not executable: $bin"
    echo "shards: reusing test binary $bin"
  else
    t_build_start=$(date +%s)
    echo "shards: building $p test binary once -> $bin"
    go test -c -o "$bin" "$p" || return 1
    t_build_end=$(date +%s)
    build_s=$((t_build_end - t_build_start))
    echo "shards: built in ${build_s}s"
  fi

  # Extract the exact list of compiled top-level tests from the single binary.
  (cd "$pkgdir" && "$bin" -test.list '^Test') | awk '/^Test/ { print $1 }' | sort -u >"$sout/plan/all.tests"
  local total_tests
  total_tests=$(wc -l <"$sout/plan/all.tests" | tr -d ' ')
  [ "$total_tests" -gt 0 ] || die "no Test* functions listed by $bin"

  # Write explicit shard entries from the manifest.
  shard_entries "$g" "$p" >"$sout/plan/explicit.tsv"

  # Partition compiled tests across explicit shards + auto remainder shards.
  awk -F'\t' -v allfile="$sout/plan/all.tests" -v plandir="$sout/plan" -v rest_max="$rest_max" '
    BEGIN {
      while ((getline line < allfile) > 0) {
        if (line != "") { in_all[line] = 1; all_list[++n_all] = line }
      }
      close(allfile)
      n_absent = 0
      n_dup = 0
      n_shards = 0
    }
    NF == 2 {
      s = $1; tlist = $2
      mode = (s == "solo" || s ~ /^solo-/) ? "solo" : "parallel"
      if (!(s in seen_shard)) { seen_shard[s] = 1; shard_order[++n_shards] = s; shard_mode[s] = mode }
      m = split(tlist, arr, "|")
      for (i = 1; i <= m; i++) {
        t = arr[i]
        if (t == "") continue
        if (t in assigned) {
          print "test-groups: DUPLICATE test in shards: " t " (" assigned[t] " and " s ")" > "/dev/stderr"
          n_dup++
          continue
        }
        if (t in in_all) {
          assigned[t] = s
          print t >> (plandir "/" s ".tests")
          shard_count[s]++
        } else {
          n_absent++
        }
      }
    }
    END {
      if (n_dup > 0) exit 1
      # Remainder: every compiled test not explicitly assigned lands in rest-1, rest-2, ...
      ri = 0; rc = 0
      for (i = 1; i <= n_all; i++) {
        t = all_list[i]
        if (t in assigned) continue
        if (ri == 0 || rc >= rest_max) {
          ri++
          rc = 0
          rs = "rest-" ri
          shard_order[++n_shards] = rs
          shard_mode[rs] = "parallel"
        }
        assigned[t] = rs
        print t >> (plandir "/" rs ".tests")
        shard_count[rs]++
        rc++
      }
      orderfile = plandir "/order.tsv"
      for (i = 1; i <= n_shards; i++) {
        s = shard_order[i]
        if (shard_count[s] > 0) {
          print s "\t" shard_mode[s] "\t" shard_count[s] >> orderfile
        }
      }
      print n_absent > (plandir "/absent.count")
    }' "$sout/plan/explicit.tsv" || return 1

  # Fail-closed exact coverage check: union == all.tests AND no duplicates.
  : >"$sout/plan/covered.raw"
  local s mode cnt
  while IFS=$'\t' read -r s mode cnt; do
    cat "$sout/plan/$s.tests" >>"$sout/plan/covered.raw"
  done <"$sout/plan/order.tsv"
  sort "$sout/plan/covered.raw" >"$sout/plan/covered.sorted"
  local dup_c
  dup_c=$(uniq -d "$sout/plan/covered.sorted" | wc -l | tr -d ' ')
  if [ "$dup_c" -ne 0 ]; then
    echo "shards: FAIL duplicate tests across shards:" >&2
    uniq -d "$sout/plan/covered.sorted" >&2
    return 1
  fi
  if ! comm -3 "$sout/plan/all.tests" "$sout/plan/covered.sorted" >"$sout/plan/diff.tests" || [ -s "$sout/plan/diff.tests" ]; then
    echo "shards: FAIL partition does not match binary test list:" >&2
    sed -n '1,50p' "$sout/plan/diff.tests" >&2
    return 1
  fi
  local covered_count shard_total absent_count
  covered_count=$(wc -l <"$sout/plan/covered.sorted" | tr -d ' ')
  shard_total=$(wc -l <"$sout/plan/order.tsv" | tr -d ' ')
  absent_count=$(cat "$sout/plan/absent.count")
  echo "shards: $g $p -> $total_tests tests across $shard_total shards (coverage exact: $covered_count/$total_tests, os-absent explicit: $absent_count)"
  echo "shards: jobs=$jobs (cpus=$cpus, mem_mb=$mem_mb, per_shard_mb=$per_mb)"

  if [ "$dry" = 1 ]; then
    while IFS=$'\t' read -r s mode cnt; do
      printf '  %-10s %-8s %4d tests\n' "$s" "$mode" "$cnt"
    done <"$sout/plan/order.tsv"
    return 0
  fi

  local t_run_start t_run_end run_s
  t_run_start=$(date +%s)

  # Run parallel shards with portable bash 3.2 PID pool capped at $jobs.
  local -a par_shards=() solo_shards=()
  while IFS=$'\t' read -r s mode cnt; do
    if [ "$mode" = solo ]; then solo_shards+=("$s"); else par_shards+=("$s"); fi
  done <"$sout/plan/order.tsv"

  local -a active_pids=()
  local failed_shards=0
  reap_one() {
    local -a keep=()
    local pid
    for pid in ${active_pids[@]+"${active_pids[@]}"}; do
      if kill -0 "$pid" 2>/dev/null; then
        keep+=("$pid")
      else
        wait "$pid" || failed_shards=$((failed_shards + 1))
      fi
    done
    active_pids=(${keep[@]+"${keep[@]}"})
  }

  for s in ${par_shards[@]+"${par_shards[@]}"}; do
    while [ "${#active_pids[@]}" -ge "$jobs" ]; do
      reap_one
      [ "${#active_pids[@]}" -ge "$jobs" ] && sleep 0.2
    done
    run_one_shard "$s" "$bin" "$pkgdir" "$sout" "$stimeout" "$scount" &
    active_pids+=($!)
  done
  while [ "${#active_pids[@]}" -gt 0 ]; do
    reap_one
    [ "${#active_pids[@]}" -gt 0 ] && sleep 0.2
  done

  # Run solo shard(s) alone after all parallel shards finish.
  for s in ${solo_shards[@]+"${solo_shards[@]}"}; do
    echo "shards: running solo shard $s"
    run_one_shard "$s" "$bin" "$pkgdir" "$sout" "$stimeout" "$scount" || failed_shards=$((failed_shards + 1))
  done

  t_run_end=$(date +%s)
  run_s=$((t_run_end - t_run_start))

  # Collect per-test results from all shard logs.
  printf 'shard\ttest\tstatus\tseconds\n' >"$sout/results.tsv"
  : >"$sout/missing.tsv"
  : >"$sout/failures.tsv"
  local rc=0
  while IFS=$'\t' read -r s mode cnt; do
    local s_rc=0 s_sec=0
    [ -f "$sout/$s.rc" ] && s_rc=$(cat "$sout/$s.rc")
    [ -f "$sout/$s.time" ] && s_sec=$(cat "$sout/$s.time")
    parse_go_test_log "$sout/$s.log" | awk -v s="$s" '{ print s "\t" $0 }' >"$sout/$s.tsv"
    cat "$sout/$s.tsv" >>"$sout/results.tsv"
    awk -F'\t' '$3 == "FAIL" { print $1 "\t" $2 "\t" $4 }' "$sout/$s.tsv" >>"$sout/failures.tsv"
    # Verify every planned test produced a PASS/FAIL/SKIP line.
    awk -F'\t' '{ print $2 }' "$sout/$s.tsv" | sort -u >"$sout/$s.seen"
    sort -u "$sout/plan/$s.tests" >"$sout/$s.plan.sorted"
    comm -23 "$sout/$s.plan.sorted" "$sout/$s.seen" | awk -v s="$s" '{ print s "\t" $0 }' >>"$sout/missing.tsv"
    printf '  %-10s %-8s %4d tests  %4ss  rc=%s\n' "$s" "$mode" "$cnt" "$s_sec" "$s_rc"
    [ "$s_rc" -ne 0 ] && rc=1
  done <"$sout/plan/order.tsv"

  # Sort timings slowest-first for future rebalancing.
  awk -F'\t' 'NR > 1 { print $4 "\t" $1 "\t" $2 "\t" $3 }' "$sout/results.tsv" |
    sort -rn >"$sout/timings-by-sec.tsv"

  local pass_c fail_c skip_c miss_c
  pass_c=$(awk -F'\t' 'NR > 1 && $3 == "PASS" { c++ } END { print c+0 }' "$sout/results.tsv")
  fail_c=$(awk -F'\t' 'NR > 1 && $3 == "FAIL" { c++ } END { print c+0 }' "$sout/results.tsv")
  skip_c=$(awk -F'\t' 'NR > 1 && $3 == "SKIP" { c++ } END { print c+0 }' "$sout/results.tsv")
  miss_c=$(wc -l <"$sout/missing.tsv" | tr -d ' ')
  echo "shards: total=$total_tests PASS=$pass_c FAIL=$fail_c SKIP=$skip_c MISSING=$miss_c build=${build_s}s run=${run_s}s wall=$((build_s + run_s))s"
  echo "shards: results in $sout/results.tsv"

  if [ -s "$sout/failures.tsv" ]; then
    rc=1
    while IFS=$'\t' read -r fs fname fsec; do
      echo "FAIL [shard $fs] $fname (${fsec}s)"
      echo "  rerun: GOWORK=off go test -v -count=1 -run '^${fname}\$' $p"
    done <"$sout/failures.tsv"
  fi
  if [ -s "$sout/missing.tsv" ]; then
    rc=1
    while IFS=$'\t' read -r ms mname; do
      echo "MISSING [shard $ms] $mname (shard exited before reporting result)"
      echo "  rerun: GOWORK=off go test -v -count=1 -run '^${mname}\$' $p"
    done <"$sout/missing.tsv"
  fi
  return "$rc"
}

summary() {
  local g
  for g in "$@"; do
    awk -F'\t' -v g="$g" 'NR > 1 { n++; c[$3]++; if ($5 == "reuse") r++; if ($5 == "fresh") f++ }
      END { printf "%-9s %3d pkgs  ok=%d FAIL=%d notests=%d  reuse=%d fresh=%d\n", g, n, c["ok"], c["FAIL"], c["notests"], r, f }' "$out/$g.tsv"
  done
}

run() {
  local g rc=0
  [ "$#" -gt 0 ] || die 'run: name at least one group'
  for g in "$@"; do case " $known_groups " in *" $g "*) ;; *) die "unknown group: $g" ;; esac; done
  check >&2 || exit 1
  root_tc=$(awk '$1 == "toolchain" { print $2 }' go.mod); [ -n "$root_tc" ] || root_tc=$(go env GOVERSION)
  if [ "$dry" = 1 ]; then for g in "$@"; do run_group "$g"; done; return 0; fi
  mkdir -p "$out"
  local -a pids=()
  for g in "$@"; do
    if [ "${BASHY_TEST_GROUP_SERIAL:-0}" = 1 ]; then run_group "$g" || rc=1
    else run_group "$g" & pids+=($!); fi
  done
  for g in ${pids[@]+"${pids[@]}"}; do wait "$g" || rc=1; done
  summary "$@"
  echo "test-groups: results in $out"
  return "$rc"
}

case "${1:-}" in
  --list) list ;;
  --check) check ;;
  --parse-log) shift; [ "$#" -eq 1 ] || die '--parse-log requires FILE'; parse_go_test_log "$1" ;;
  --compare) shift; [ "$#" -eq 2 ] || die '--compare requires TSV_A TSV_B'; compare_results "$1" "$2" ;;
  --rebalance) shift; [ "$#" -ge 3 ] || die '--rebalance requires GROUP PKG TIMINGS_TSV [N]'; rebalance_shards "$@" ;;
  shards) shift; [ "$#" -eq 2 ] || die 'shards requires GROUP PKG'; run_shards "$1" "$2" ;;
  --dry-run)
    shift
    case "${1:-}" in
      run) shift; dry=1; run "$@" ;;
      shards) shift; [ "$#" -eq 2 ] || die '--dry-run shards requires GROUP PKG'; dry=1; run_shards "$1" "$2" ;;
      *) die '--dry-run applies to run or shards' ;;
    esac
    ;;
  run) shift; run "$@" ;;
  -h|--help) usage ;;
  *) usage >&2; exit 2 ;;
esac
