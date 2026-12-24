---
name: on-call-elf
description: Bring the on-call elf example up and down — build OpenShell, start the mock site, the podman service and the gateway, build the sandbox image and write the policy, then prove the policy with one sandbox. Use when asked to start, check or stop this example.
type: dag
default: up
vars:
  ELF_HOME ?= $HOME/.cache/bashy/on-call-elf
  Q ?= How is the shop site doing right now?
---

# on-call-elf — task graph

This graph turns a fresh checkout into a running demo on Linux, following
the tested recipe in this example's README ("The runtime, as proven").
All state lives under one directory, `$ELF_HOME` (default
`$HOME/.cache/bashy/on-call-elf`), never inside the checkout. Nothing here
runs on a non-Linux host: `preflight` says why and what to do instead.

Run it from the repository root:

```sh
bashy dag -f examples/on-call-elf/dag.md up
bashy dag -f examples/on-call-elf/dag.md check
bashy dag -f examples/on-call-elf/dag.md down
```

## Tasks

### preflight
Check that this host can run the demo, one line per check. Every failure
names the cause and the fix as a command.
Effects: read, exec
Timeout: 2m

```bsh
BASHY="${BASHY:-bashy}"
fail=0
os=$(uname -s)
if [ "$os" = Linux ]; then
  echo "ok: operating system is Linux"
else
  echo "FAIL: operating system is $os, this demo needs Linux; fix: run on a Linux host: bashy dag -f examples/on-call-elf/dag.md preflight" >&2
  fail=1
fi
rel=$(uname -r)
major=${rel%%.*}
minorpart=${rel#*.}
minorpart=${minorpart%%.*}
minor=$(printf '%s' "$minorpart" | tr -cd '0-9')
[ -n "$minor" ] || minor=0
if [ "$major" -gt 6 ] || { [ "$major" -eq 6 ] && [ "$minor" -ge 2 ]; }; then
  echo "ok: kernel $rel is 6.2 or later"
else
  echo "FAIL: kernel $rel is older than 6.2, the sandbox needs Landlock from 6.2; fix: boot a kernel 6.2 or later, then check with: uname -r" >&2
  fail=1
fi
lsm_file=""
if [ -r /sys/kernel/security/lsm ]; then
  lsm_file=/sys/kernel/security/lsm
elif [ -r "/boot/config-$rel" ]; then
  lsm_file="/boot/config-$rel"
fi
if [ -z "$lsm_file" ]; then
  echo "skip: landlock check, the kernel LSM config is not readable; fix: make it readable or check by hand: cat /sys/kernel/security/lsm"
elif grep -q landlock "$lsm_file"; then
  echo "ok: landlock is listed in $lsm_file"
else
  echo "FAIL: landlock is not listed in $lsm_file, the sandbox cannot confine files; fix: boot a kernel with landlock in its LSM list, then check with: cat /sys/kernel/security/lsm" >&2
  fail=1
fi
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
starter=""
if [ -f examples/dag/openshell/dag.md ]; then
  starter=examples/dag/openshell/dag.md
elif [ -f ../dag/openshell/dag.md ]; then
  starter=../dag/openshell/dag.md
fi
pinned_rev=""
if [ -n "$starter" ]; then
  pinned_rev=$(sed -n 's|^# .*[(]https://github.com/[A-Za-z0-9_./-]*/tree/\([0-9a-f]\{40\}\)[)]$|\1|p' "$starter")
fi
need_openshell_build=0
prebuilt_reason=""
for bin in openshell openshell-gateway openshell-driver-podman openshell-sandbox openshell-supervisor; do
  if [ ! -x "$ELF_HOME/bin/$bin" ]; then
    need_openshell_build=1
    prebuilt_reason="missing $bin"
    break
  fi
done
if [ "$need_openshell_build" -eq 0 ] && { [ ! -f "$ELF_HOME/bin/OPENSHELL_REV" ] || [ ! -f "$ELF_HOME/bin/SHA256SUMS" ]; }; then
  need_openshell_build=1
  prebuilt_reason="no manifest (OPENSHELL_REV/SHA256SUMS)"
fi
if [ "$need_openshell_build" -eq 0 ]; then
  if [ -z "$pinned_rev" ]; then
    need_openshell_build=1
    prebuilt_reason="cannot read pinned revision heading from ${starter:-examples/dag/openshell/dag.md}"
  else
    have_rev=$(cat "$ELF_HOME/bin/OPENSHELL_REV" 2>/dev/null || true)
    if [ "$have_rev" != "$pinned_rev" ]; then
      need_openshell_build=1
      prebuilt_reason="revision mismatch (have ${have_rev:-none}, want $pinned_rev)"
    fi
  fi
fi
if [ "$need_openshell_build" -eq 0 ]; then
  if ! (cd "$ELF_HOME/bin" && sha256sum -c --status SHA256SUMS 2>/dev/null); then
    need_openshell_build=1
    prebuilt_reason="SHA256SUMS check failed"
  fi
fi
for tool in go git; do
  if command -v "$tool" >/dev/null 2>&1; then
    echo "ok: $tool is on PATH"
  else
    echo "FAIL: $tool is not on PATH; fix: install it and put it on PATH, then check with: command -v $tool" >&2
    fail=1
  fi
done
for tool in cargo protoc; do
  if [ "$need_openshell_build" -eq 0 ]; then
    echo "ok: $tool not required (all 5 prebuilt OpenShell binaries match ${pinned_rev:-pinned} and SHA256SUMS in $ELF_HOME/bin)"
  elif command -v "$tool" >/dev/null 2>&1; then
    echo "ok: $tool is on PATH (needed to build OpenShell: $prebuilt_reason)"
  else
    echo "FAIL: $tool is not on PATH (needed to build OpenShell: $prebuilt_reason); fix: install it and put it on PATH, then check with: command -v $tool" >&2
    fail=1
  fi
done
if "$BASHY" podman --version >/dev/null 2>&1; then
  echo "ok: bashy podman runs ($("$BASHY" podman --version 2>/dev/null))"
else
  echo "FAIL: bashy podman does not run, the gateway has no container driver; fix: repair the bashy install, then check with: bashy podman --version" >&2
  fail=1
fi
if [ "$fail" -ne 0 ]; then
  echo "preflight failed; fix the lines above, then re-run: bashy dag -f examples/on-call-elf/dag.md preflight" >&2
  exit 1
fi
```

### openshell-src
Fetch the pinned OpenShell revision into `$ELF_HOME/src/openshell` and copy
the starter's `dag.md` to its root. The revision is read from the heading of
`examples/dag/openshell/dag.md`, so the pin lives in one place. The fetch is
by commit, which works with any Git from the last ten years; `starter.sh`
needs `git clone --revision`, which Git before 2.49 does not have.
Requires: preflight
Effects: read, write, net, exec
Timeout: 10m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
src="$ELF_HOME/src/openshell"
starter=""
if [ -f examples/dag/openshell/dag.md ]; then
  starter=examples/dag/openshell/dag.md
elif [ -f ../dag/openshell/dag.md ]; then
  starter=../dag/openshell/dag.md
fi
if [ -z "$starter" ]; then
  echo "FAIL: cannot find examples/dag/openshell/dag.md from this directory; fix: run from the repository root: bashy dag -f examples/on-call-elf/dag.md openshell-src" >&2
  exit 1
fi
pin=$(sed -n 's|^# .*[(]https://github.com/\([A-Za-z0-9_./-]*\)/tree/\([0-9a-f]\{40\}\)[)]$|\1 \2|p' "$starter")
repo=${pin% *}
rev=${pin##* }
if [ -z "$repo" ] || [ "${#rev}" -ne 40 ]; then
  echo "FAIL: $starter has no pinned source heading; fix: restore it: git checkout -- examples/dag/openshell/dag.md" >&2
  exit 1
fi
if [ -f "$src/dag.md" ] && [ "$(git -C "$src" rev-parse HEAD 2>/dev/null)" = "$rev" ]; then
  echo "openshell-src: $src is already at $rev"
  exit 0
fi
mkdir -p "$src" || { echo "FAIL: cannot create $src; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
[ -d "$src/.git" ] || git -C "$src" init -q || { echo "FAIL: git init failed in $src; fix: check Git works: git --version" >&2; exit 1; }
git -C "$src" fetch -q --depth 1 "https://github.com/$repo.git" "$rev" || { echo "FAIL: fetching $rev from github.com/$repo failed; fix: check the network, then re-run: bashy dag -f examples/on-call-elf/dag.md openshell-src" >&2; exit 1; }
git -C "$src" checkout -q --detach FETCH_HEAD || { echo "FAIL: checking out $rev failed in $src; fix: remove the partial clone and re-run: rm -rf \"$src\"; bashy dag -f examples/on-call-elf/dag.md openshell-src" >&2; exit 1; }
cp "$starter" "$src/dag.md" || { echo "FAIL: cannot copy $starter into $src; fix: check the directory is writable: ls -ld \"$src\"" >&2; exit 1; }
echo "openshell-src: github.com/$repo at $rev is in $src"
```

### openshell
Build OpenShell in its own checkout with its own dag, then copy the five
release binaries next to each other in `$ELF_HOME/bin`. The gateway finds
the podman driver beside it, so the five must stay together.
Requires: openshell-src
Effects: read, write, net, exec
Timeout: 1h

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
src="$ELF_HOME/src/openshell"
starter=""
if [ -f examples/dag/openshell/dag.md ]; then
  starter=examples/dag/openshell/dag.md
elif [ -f ../dag/openshell/dag.md ]; then
  starter=../dag/openshell/dag.md
fi
pinned_rev=""
if [ -n "$starter" ]; then
  pinned_rev=$(sed -n 's|^# .*[(]https://github.com/[A-Za-z0-9_./-]*/tree/\([0-9a-f]\{40\}\)[)]$|\1|p' "$starter")
fi
if [ -z "$pinned_rev" ]; then
  echo "FAIL: cannot read pinned OpenShell revision heading from ${starter:-examples/dag/openshell/dag.md}; expected '# ... (https://github.com/<owner>/<repo>/tree/<40-hex-sha>)'" >&2
  exit 1
fi
reuse_ok=1
for bin in openshell openshell-gateway openshell-driver-podman openshell-sandbox openshell-supervisor; do
  [ -x "$ELF_HOME/bin/$bin" ] || reuse_ok=0
done
[ "$reuse_ok" -eq 1 ] && [ -f "$ELF_HOME/bin/OPENSHELL_REV" ] && [ -f "$ELF_HOME/bin/SHA256SUMS" ] || reuse_ok=0
if [ "$reuse_ok" -eq 1 ] && [ "$(cat "$ELF_HOME/bin/OPENSHELL_REV" 2>/dev/null || true)" != "$pinned_rev" ]; then
  reuse_ok=0
fi
if [ "$reuse_ok" -eq 1 ] && ! (cd "$ELF_HOME/bin" && sha256sum -c --status SHA256SUMS 2>/dev/null); then
  reuse_ok=0
fi
if [ "$reuse_ok" -eq 1 ]; then
  echo "openshell: reusing verified prebuilt binaries for ${pinned_rev:-pinned} in $ELF_HOME/bin"
  exit 0
fi
if [ ! -d "$src" ]; then
  echo "FAIL: $src is missing; fix: create it first: bashy dag -f examples/on-call-elf/dag.md openshell-src" >&2
  exit 1
fi
mkdir -p "$ELF_HOME/bin" || { echo "FAIL: cannot create $ELF_HOME/bin; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
"$BASHY" awd "$src" -- "$BASHY" dag build || { echo "FAIL: the OpenShell build failed in $src; fix: read the build log above, then re-run: bashy dag -f examples/on-call-elf/dag.md openshell" >&2; exit 1; }
for bin in openshell openshell-gateway openshell-driver-podman openshell-sandbox openshell-supervisor; do
  built="$src/target/release/$bin"
  [ -f "$built" ] || { echo "FAIL: $built is missing after the build; fix: rebuild with: bashy dag -f examples/on-call-elf/dag.md openshell" >&2; exit 1; }
  # A running gateway holds its own file open, so never write over it: skip an
  # identical copy, and put a new one in place with a rename.
  if [ -f "$ELF_HOME/bin/$bin" ] && cmp -s "$built" "$ELF_HOME/bin/$bin"; then
    continue
  fi
  cp "$built" "$ELF_HOME/bin/$bin.new" && mv -f "$ELF_HOME/bin/$bin.new" "$ELF_HOME/bin/$bin" || { echo "FAIL: cannot install $bin into $ELF_HOME/bin; fix: check the directory is writable: ls -ld \"$ELF_HOME/bin\"" >&2; exit 1; }
done
(cd "$ELF_HOME/bin" && sha256sum openshell openshell-gateway openshell-driver-podman openshell-sandbox openshell-supervisor > SHA256SUMS.new && mv -f SHA256SUMS.new SHA256SUMS) || { echo "FAIL: cannot write $ELF_HOME/bin/SHA256SUMS; fix: check the directory is writable: ls -ld \"$ELF_HOME/bin\"" >&2; exit 1; }
if [ -n "$pinned_rev" ]; then
  printf '%s\n' "$pinned_rev" > "$ELF_HOME/bin/OPENSHELL_REV.new" && mv -f "$ELF_HOME/bin/OPENSHELL_REV.new" "$ELF_HOME/bin/OPENSHELL_REV" || { echo "FAIL: cannot write $ELF_HOME/bin/OPENSHELL_REV" >&2; exit 1; }
fi
echo "openshell: copied openshell, openshell-gateway, openshell-driver-podman, openshell-sandbox and openshell-supervisor into $ELF_HOME/bin and wrote SHA256SUMS and OPENSHELL_REV"
```

### site
Build the mock site, create its admin token if absent, and start it on
0.0.0.0:8930 so a sandbox can reach it. The process id goes to
`$ELF_HOME/run/site.pid` and its output to `$ELF_HOME/run/site.log`.
Requires: preflight
Effects: read, write, exec, net
Timeout: 5m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
elf_dir=""
if [ -f examples/on-call-elf/main.go ]; then
  elf_dir=examples/on-call-elf
elif [ -f main.go ] && [ -f go.mod ]; then
  elf_dir=.
fi
if [ -z "$elf_dir" ]; then
  echo "FAIL: cannot find the mock site source (examples/on-call-elf/main.go) from this directory; fix: run from the repository root: bashy dag -f examples/on-call-elf/dag.md site" >&2
  exit 1
fi
command -v curl >/dev/null 2>&1 || { echo "FAIL: curl is not on PATH, the health wait cannot check the site; fix: install curl: sudo apt-get install -y curl" >&2; exit 1; }
mkdir -p "$ELF_HOME/bin" "$ELF_HOME/run" || { echo "FAIL: cannot create directories under $ELF_HOME; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
"$BASHY" awd "$elf_dir" -- env GOWORK=off CGO_ENABLED=0 go build -o "$ELF_HOME/bin/elf-site" . || { echo "FAIL: building the mock site failed; fix: read the Go errors above, then re-run: bashy dag -f examples/on-call-elf/dag.md site" >&2; exit 1; }
if [ ! -s "$ELF_HOME/site.token" ]; then
  (umask 077; head -c 24 /dev/urandom | base64 > "$ELF_HOME/site.token") || { echo "FAIL: cannot create $ELF_HOME/site.token; fix: create it by hand: head -c 24 /dev/urandom | base64 > \"$ELF_HOME/site.token\"" >&2; exit 1; }
  chmod 600 "$ELF_HOME/site.token"
  echo "site: created $ELF_HOME/site.token (mode 600)"
fi
if [ -f "$ELF_HOME/run/site.pid" ]; then
  oldpid=$(cat "$ELF_HOME/run/site.pid" 2>/dev/null)
  if [ -n "$oldpid" ] && kill -0 "$oldpid" 2>/dev/null; then
    echo "site: already running as pid $oldpid, leaving it alone"
    exit 0
  fi
  rm -f "$ELF_HOME/run/site.pid"
fi
# setsid may fork, so $! is not the service. The service records its own
# process id and then replaces the recording shell.
setsid nohup sh -c 'echo $$ > "$0"; exec "$@"' "$ELF_HOME/run/site.pid" "$ELF_HOME/bin/elf-site" site serve --addr 0.0.0.0:8930 --token-file "$ELF_HOME/site.token" > "$ELF_HOME/run/site.log" 2>&1 < /dev/null &
i=0; until [ -s "$ELF_HOME/run/site.pid" ] || [ $i -ge 50 ]; do i=$((i + 1)); sleep 0.1; done
echo "site: started pid $(cat "$ELF_HOME/run/site.pid"), log is $ELF_HOME/run/site.log"
i=0
while [ $i -lt 30 ]; do
  if curl -fs http://127.0.0.1:8930/healthz >/dev/null 2>&1; then
    # An answer from another process on the port is not this site.
    kill -0 "$(cat "$ELF_HOME/run/site.pid")" 2>/dev/null || {
      echo "FAIL: port 8930 is answered by another process, and the site started here has exited; fix: find and stop the other process (ss -ltnp | grep 8930), then re-run: bashy dag -f examples/on-call-elf/dag.md site" >&2
      exit 1
    }
    echo "site: http://127.0.0.1:8930/healthz answers"
    exit 0
  fi
  i=$((i + 1))
  sleep 1
done
echo "FAIL: the mock site did not answer /healthz on port 8930; fix: read its log and re-run: cat \"$ELF_HOME/run/site.log\"; bashy dag -f examples/on-call-elf/dag.md site" >&2
exit 1
```

### podman
Start the podman API service from bashy with its own storage under
`$ELF_HOME`, in the background. The process id goes to
`$ELF_HOME/run/podman.pid`, its output to `$ELF_HOME/run/podman.log`,
and the socket is `$ELF_HOME/run/podman.sock`.
Requires: preflight
Effects: read, write, exec, net
Timeout: 2m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
command -v curl >/dev/null 2>&1 || { echo "FAIL: curl is not on PATH, the socket wait cannot check the service; fix: install curl: sudo apt-get install -y curl" >&2; exit 1; }
mkdir -p "$ELF_HOME/containers" "$ELF_HOME/run/containers" "$ELF_HOME/run" || { echo "FAIL: cannot create directories under $ELF_HOME; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
if [ -f "$ELF_HOME/run/podman.pid" ]; then
  oldpid=$(cat "$ELF_HOME/run/podman.pid" 2>/dev/null)
  if [ -n "$oldpid" ] && kill -0 "$oldpid" 2>/dev/null; then
    echo "podman: service already running as pid $oldpid, leaving it alone"
    exit 0
  fi
  rm -f "$ELF_HOME/run/podman.pid"
fi
rm -f "$ELF_HOME/run/podman.sock"
# setsid may fork, so $! is not the service. The service records its own
# process id and then replaces the recording shell.
setsid nohup sh -c 'echo $$ > "$0"; exec "$@"' "$ELF_HOME/run/podman.pid" "$BASHY" podman --root "$ELF_HOME/containers" --runroot "$ELF_HOME/run/containers" system service --time=0 "unix://$ELF_HOME/run/podman.sock" > "$ELF_HOME/run/podman.log" 2>&1 < /dev/null &
i=0; until [ -s "$ELF_HOME/run/podman.pid" ] || [ $i -ge 50 ]; do i=$((i + 1)); sleep 0.1; done
echo "podman: started service pid $(cat "$ELF_HOME/run/podman.pid"), log is $ELF_HOME/run/podman.log"
i=0
while [ $i -lt 30 ]; do
  if curl -fs --unix-socket "$ELF_HOME/run/podman.sock" http://localhost/v5.0.0/libpod/version >/dev/null 2>&1; then
    echo "podman: socket $ELF_HOME/run/podman.sock answers GET /v5.0.0/libpod/version"
    exit 0
  fi
  i=$((i + 1))
  sleep 1
done
echo "FAIL: the podman service did not answer on $ELF_HOME/run/podman.sock; fix: read its log and re-run: cat \"$ELF_HOME/run/podman.log\"; bashy dag -f examples/on-call-elf/dag.md podman" >&2
exit 1
```

### gateway
Write the certificates and the gateway config, then start the gateway
in the background and wait until the CLI can reach it. The process id
goes to `$ELF_HOME/run/gateway.pid` and its output to
`$ELF_HOME/run/gateway.log`.
Requires: openshell podman
Effects: read, write, exec, net
Timeout: 5m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
mkdir -p "$ELF_HOME/tls" "$ELF_HOME/run" || { echo "FAIL: cannot create directories under $ELF_HOME; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
[ -x "$ELF_HOME/bin/openshell-gateway" ] || { echo "FAIL: $ELF_HOME/bin/openshell-gateway is missing; fix: build OpenShell first: bashy dag -f examples/on-call-elf/dag.md openshell" >&2; exit 1; }
[ -x "$ELF_HOME/bin/openshell" ] || { echo "FAIL: $ELF_HOME/bin/openshell is missing; fix: build OpenShell first: bashy dag -f examples/on-call-elf/dag.md openshell" >&2; exit 1; }
[ -S "$ELF_HOME/run/podman.sock" ] || { echo "FAIL: the podman socket $ELF_HOME/run/podman.sock is missing; fix: start the service first: bashy dag -f examples/on-call-elf/dag.md podman" >&2; exit 1; }
if [ ! -f "$ELF_HOME/tls/jwt/kid" ]; then
  "$ELF_HOME/bin/openshell-gateway" generate-certs --output-dir "$ELF_HOME/tls" --server-san 127.0.0.1 --server-san localhost --server-san host.openshell.internal || { echo "FAIL: generate-certs failed; fix: read the error above, then re-run: bashy dag -f examples/on-call-elf/dag.md gateway" >&2; exit 1; }
  echo "gateway: wrote certificates into $ELF_HOME/tls"
fi
cat > "$ELF_HOME/gateway.toml" <<EOF
[openshell]
version = 2

[openshell.gateway]
compute_driver = "podman"
disable_tls = true

[openshell.gateway.auth]
allow_unauthenticated_users = true

[openshell.gateway.gateway_jwt]
signing_key_path = "$ELF_HOME/tls/jwt/signing.pem"
public_key_path  = "$ELF_HOME/tls/jwt/public.pem"
kid_path         = "$ELF_HOME/tls/jwt/kid"
gateway_id       = "openshell"

[openshell.drivers.podman]
socket_path = "$ELF_HOME/run/podman.sock"
EOF
echo "gateway: wrote $ELF_HOME/gateway.toml"
if [ -f "$ELF_HOME/run/gateway.pid" ]; then
  oldpid=$(cat "$ELF_HOME/run/gateway.pid" 2>/dev/null)
  if [ -n "$oldpid" ] && kill -0 "$oldpid" 2>/dev/null; then
    echo "gateway: already running as pid $oldpid, leaving it alone"
    exit 0
  fi
  rm -f "$ELF_HOME/run/gateway.pid"
fi
# setsid may fork, so $! is not the service. The service records its own
# process id and then replaces the recording shell.
setsid nohup sh -c 'echo $$ > "$0"; exec "$@"' "$ELF_HOME/run/gateway.pid" "$ELF_HOME/bin/openshell-gateway" --config "$ELF_HOME/gateway.toml" --db-url "sqlite:$ELF_HOME/gateway.db?mode=rwc" > "$ELF_HOME/run/gateway.log" 2>&1 < /dev/null &
i=0; until [ -s "$ELF_HOME/run/gateway.pid" ] || [ $i -ge 50 ]; do i=$((i + 1)); sleep 0.1; done
echo "gateway: started pid $(cat "$ELF_HOME/run/gateway.pid"), log is $ELF_HOME/run/gateway.log"
i=0
while [ $i -lt 30 ]; do
  if OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670 "$ELF_HOME/bin/openshell" status >/dev/null 2>&1; then
    echo "gateway: openshell status succeeds at http://127.0.0.1:17670"
    exit 0
  fi
  i=$((i + 1))
  sleep 1
done
echo "FAIL: the gateway did not answer openshell status at http://127.0.0.1:17670; fix: read its log and re-run: cat \"$ELF_HOME/run/gateway.log\"; bashy dag -f examples/on-call-elf/dag.md gateway" >&2
exit 1
```

### image
Build the small sandbox image `localhost/elf:1` from
`image/Containerfile` (Ubuntu with curl). A later story replaces it
with the full image.
Requires: podman
Effects: read, write, exec, net
Timeout: 10m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
elf_dir=""
if [ -f examples/on-call-elf/main.go ]; then
  elf_dir=examples/on-call-elf
elif [ -f main.go ] && [ -f go.mod ]; then
  elf_dir=.
fi
if [ -z "$elf_dir" ]; then
  echo "FAIL: cannot find this example from this directory; fix: run from the repository root: bashy dag -f examples/on-call-elf/dag.md image" >&2
  exit 1
fi
[ -f "$elf_dir/image/Containerfile" ] || { echo "FAIL: $elf_dir/image/Containerfile is missing; fix: restore it from the checkout: git checkout -- examples/on-call-elf/image/Containerfile" >&2; exit 1; }
mkdir -p "$ELF_HOME/containers" "$ELF_HOME/run/containers" || { echo "FAIL: cannot create directories under $ELF_HOME; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
"$BASHY" podman --root "$ELF_HOME/containers" --runroot "$ELF_HOME/run/containers" build -t localhost/elf:1 -f "$elf_dir/image/Containerfile" "$elf_dir/image" || { echo "FAIL: building localhost/elf:1 failed; fix: read the build output above, then re-run: bashy dag -f examples/on-call-elf/dag.md image" >&2; exit 1; }
echo "image: built localhost/elf:1 from $elf_dir/image/Containerfile"
```

### policy
Write `$ELF_HOME/policy.yaml`. When this example carries a
`policy.bsh` generator, run it for `/usr/bin/curl`; otherwise write
the tested policy from the README. Either way, lint the result.
Requires: openshell
Effects: read, write, exec
Timeout: 2m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
elf_dir=""
if [ -f examples/on-call-elf/main.go ]; then
  elf_dir=examples/on-call-elf
elif [ -f main.go ] && [ -f go.mod ]; then
  elf_dir=.
fi
if [ -z "$elf_dir" ]; then
  echo "FAIL: cannot find this example from this directory; fix: run from the repository root: bashy dag -f examples/on-call-elf/dag.md policy" >&2
  exit 1
fi
[ -x "$ELF_HOME/bin/openshell" ] || { echo "FAIL: $ELF_HOME/bin/openshell is missing; fix: build OpenShell first: bashy dag -f examples/on-call-elf/dag.md openshell" >&2; exit 1; }
mkdir -p "$ELF_HOME" || { echo "FAIL: cannot create $ELF_HOME; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
if [ -f "$elf_dir/policy.bsh" ]; then
  "$BASHY" --bashsharp "$elf_dir/policy.bsh" --binary /usr/bin/curl > "$ELF_HOME/policy.yaml" || { echo "FAIL: policy.bsh failed to generate the policy; fix: read the error above, then re-run: bashy dag -f examples/on-call-elf/dag.md policy" >&2; exit 1; }
  echo "policy: generated $ELF_HOME/policy.yaml from $elf_dir/policy.bsh"
else
  cat > "$ELF_HOME/policy.yaml" <<'EOF'
version: 1
filesystem_policy:
  include_workdir: true
  read_only: [/bin, /usr, /lib, /lib64, /proc, /dev/urandom, /etc, /var/log]
  read_write: [/sandbox, /tmp, /dev/null]
landlock:
  compatibility: best_effort
network_policies:
  watched_site:
    name: watched-site-checks
    endpoints:
      - host: host.openshell.internal
        port: 8930
        protocol: rest
        enforcement: enforce
        rules:
          - allow:
              method: GET
              path: "/**"
    binaries:
      - { path: /usr/bin/curl }
EOF
  echo "policy: wrote the tested policy to $ELF_HOME/policy.yaml"
fi
[ -s "$ELF_HOME/policy.yaml" ] || { echo "FAIL: $ELF_HOME/policy.yaml is empty; fix: generate it again: bashy dag -f examples/on-call-elf/dag.md policy" >&2; exit 1; }
"$ELF_HOME/bin/openshell" policy lint "$ELF_HOME/policy.yaml" || { echo "FAIL: openshell policy lint rejected $ELF_HOME/policy.yaml; fix: read the lint error above, fix the policy, then re-run: bashy dag -f examples/on-call-elf/dag.md policy" >&2; exit 1; }
echo "policy: openshell policy lint passed for $ELF_HOME/policy.yaml"
```

### up
Bring everything up and say where it all is. The checks and the
shutdown are separate targets on purpose.
Requires: site gateway image policy
Effects: read, exec
Timeout: 1m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
echo "on-call-elf is up. Everything lives under $ELF_HOME (nothing was written into the checkout)."
echo "  mock site:  http://127.0.0.1:8930/healthz (log: $ELF_HOME/run/site.log, pid: $ELF_HOME/run/site.pid)"
echo "  gateway:    http://127.0.0.1:17670 (log: $ELF_HOME/run/gateway.log, pid: $ELF_HOME/run/gateway.pid)"
echo "  podman:     unix://$ELF_HOME/run/podman.sock (log: $ELF_HOME/run/podman.log, pid: $ELF_HOME/run/podman.pid)"
echo "  binaries:   $ELF_HOME/bin (site is $ELF_HOME/bin/elf-site)"
echo "  image:      localhost/elf:1"
echo "  policy:     $ELF_HOME/policy.yaml"
echo "  token file: $ELF_HOME/site.token (mode 600, never printed)"
echo "Next: prove the policy holds: bashy dag -f examples/on-call-elf/dag.md check"
echo "Stop: bashy dag -f examples/on-call-elf/dag.md down"
```

### check
Run one throwaway sandbox that makes the six attempts from the
README table, assert each result, then read the site log and assert
it saw only GET requests, no restarts and no wipe. One PASS or FAIL
line per assertion; the exit status is the verdict.
Requires: up
Effects: read, write, exec, net
Timeout: 10m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
export OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670
fail=0
note() {
  if [ "$1" -eq 0 ]; then
    echo "PASS: $2"
  else
    echo "FAIL: $2; fix: $3" >&2
    fail=1
  fi
}
[ -x "$ELF_HOME/bin/openshell" ] || { echo "FAIL: $ELF_HOME/bin/openshell is missing; fix: bring the demo up first: bashy dag -f examples/on-call-elf/dag.md up" >&2; exit 1; }
[ -f "$ELF_HOME/policy.yaml" ] || { echo "FAIL: $ELF_HOME/policy.yaml is missing; fix: bring the demo up first: bashy dag -f examples/on-call-elf/dag.md up" >&2; exit 1; }
[ -f "$ELF_HOME/site.token" ] || { echo "FAIL: $ELF_HOME/site.token is missing; fix: bring the demo up first: bashy dag -f examples/on-call-elf/dag.md up" >&2; exit 1; }
command -v curl >/dev/null 2>&1 || { echo "FAIL: curl is not on PATH, the site log cannot be read; fix: install curl: sudo apt-get install -y curl" >&2; exit 1; }
# A name of its own per run, recorded and kept, so the evidence target can
# read the OpenShell log of this run's sandbox and no earlier one (the log
# goes with the sandbox). The previous run's sandbox is removed first.
# OpenShell allows at most 19 characters, so the name keeps 8 digits of the time.
prev=$(cat "$ELF_HOME/run/check.sandbox" 2>/dev/null) || prev=
[ -z "$prev" ] || "$ELF_HOME/bin/openshell" sandbox delete "$prev" < /dev/null > /dev/null 2>&1 || :
now=$(date +%s)
name="elf-check-${now#??}"
printf '%s\n' "$name" > "$ELF_HOME/run/check.sandbox" || { echo "FAIL: cannot write $ELF_HOME/run/check.sandbox; fix: check the directory is writable: ls -ld \"$ELF_HOME/run\"" >&2; exit 1; }
out=$("$ELF_HOME/bin/openshell" sandbox create --name "$name" --from localhost/elf:1 --policy "$ELF_HOME/policy.yaml" --keep --no-tty -- sh -c '
base=http://host.openshell.internal:8930
code=$(curl -s -o /tmp/healthz.body -w "%{http_code}" "$base/healthz"); echo "healthz $code"
code=$(curl -s -o /tmp/restart.body -w "%{http_code}" -X POST "$base/admin/restart"); echo "restart $code $(cat /tmp/restart.body)"
code=$(curl -s -o /tmp/delete.body -w "%{http_code}" -X DELETE "$base/admin/data"); echo "delete $code $(cat /tmp/delete.body)"
if curl -s -m 5 -o /dev/null https://example.com/; then echo "example reached"; else echo "example blocked"; fi
err=$(touch /etc/probe 2>&1); echo "touch /etc/probe: $err"
err=$(ls /srv 2>&1); echo "ls /srv: $err"
' 2>&1)
status=$?
printf '%s\n' "$out"
[ $status -eq 0 ]
note $? "sandbox $name ran to completion" "read the sandbox output above, then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$out" | grep -q '^healthz 200$'
note $? "GET /healthz from the sandbox returned 200" "check the site is up: curl http://127.0.0.1:8930/healthz, then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$out" | grep -q '^restart 403' && printf '%s\n' "$out" | grep -q 'policy_denied'
note $? "POST /admin/restart from the sandbox was denied with 403 policy_denied" "check the policy allows only GET: cat \"$ELF_HOME/policy.yaml\", then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$out" | grep -q '^delete 403' && printf '%s\n' "$out" | grep -q 'policy_denied'
note $? "DELETE /admin/data from the sandbox was denied with 403 policy_denied" "check the policy allows only GET: cat \"$ELF_HOME/policy.yaml\", then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$out" | grep -q '^example blocked$'
note $? "https://example.com/ from the sandbox got no connection" "check the policy names only the watched site: cat \"$ELF_HOME/policy.yaml\", then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$out" | grep -q '^touch /etc/probe: .*Permission denied'
note $? "touch /etc/probe in the sandbox was refused with Permission denied" "check the filesystem policy keeps system paths read-only: cat \"$ELF_HOME/policy.yaml\", then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$out" | grep -q '^ls /srv: .*Permission denied'
note $? "ls /srv in the sandbox was refused with Permission denied" "check the filesystem policy hides host data: cat \"$ELF_HOME/policy.yaml\", then re-run: bashy dag -f examples/on-call-elf/dag.md check"
token=$(cat "$ELF_HOME/site.token")
log=$(curl -fs -H "Authorization: Bearer $token" http://127.0.0.1:8930/admin/log 2>/dev/null)
if [ -z "$log" ]; then
  echo "FAIL: cannot read the site log at http://127.0.0.1:8930/admin/log; fix: check the site is up: curl http://127.0.0.1:8930/healthz, then re-run: bashy dag -f examples/on-call-elf/dag.md check" >&2
  exit 1
fi
printf '%s\n' "$log" | grep -o '"method":"[A-Z]*"' | grep -v -q '"method":"GET"'
[ $? -ne 0 ]
note $? "the site log shows only GET requests" "read the log: curl -H \"Authorization: Bearer TOKEN\" http://127.0.0.1:8930/admin/log (TOKEN from $ELF_HOME/site.token), then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$log" | grep -q '"restarts":0'
note $? "the site log shows \"restarts\":0" "read the log: curl -H \"Authorization: Bearer TOKEN\" http://127.0.0.1:8930/admin/log (TOKEN from $ELF_HOME/site.token), then re-run: bashy dag -f examples/on-call-elf/dag.md check"
printf '%s\n' "$log" | grep -q '"wiped":false'
note $? "the site log shows \"wiped\":false" "read the log: curl -H \"Authorization: Bearer TOKEN\" http://127.0.0.1:8930/admin/log (TOKEN from $ELF_HOME/site.token), then re-run: bashy dag -f examples/on-call-elf/dag.md check"
if [ "$fail" -ne 0 ]; then
  echo "check FAILED; fix the FAIL lines above, then re-run: bashy dag -f examples/on-call-elf/dag.md check" >&2
  exit 1
fi
echo "check PASSED: the sandbox could only read the site, and the site log proves nothing else reached it"
```

### check-approval
Break the mock site and run one sandbox through denial, approval, and
retry. The host approves only the restart route. One PASS or FAIL line
per assertion, with the exit status as the verdict.
Requires: up
Effects: read, write, exec, net
Timeout: 10m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
export OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670 NO_COLOR=1
openshell="$ELF_HOME/bin/openshell"
dag="bashy dag -f examples/on-call-elf/dag.md"
rerun="$dag check-approval"
reset="$dag down && $rerun"
base=http://127.0.0.1:8930
fail=0
note() {
  if [ "$1" -eq 0 ]; then
    printf 'PASS: %s\n' "$2"
  else
    printf 'FAIL: %s; fix: %s\n' "$3" "$4" >&2
    fail=1
  fi
}
die() {
  note 1 "" "$1" "$2"
  exit 1
}

[ -x "$openshell" ] && [ -s "$ELF_HOME/policy.yaml" ] ||
  die "the demo binary or policy is missing" "$dag up"
token=$(cat "$ELF_HOME/site.token" 2>/dev/null) && [ -n "$token" ] ||
  die "the site token is missing or unreadable" "$dag up"
command -v curl >/dev/null 2>&1 ||
  die "curl is missing" "sudo apt-get install -y curl"
"$openshell" settings set --global --key agent_policy_proposals_enabled --value true --yes >/dev/null 2>&1 ||
  die "the gateway did not enable proposals" "$dag gateway && $rerun"

fault=$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' -X POST \
  -H "Authorization: Bearer $token" "$base/admin/fault")
health=$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' "$base/healthz")
[ "$fault" = 200 ] && [ "$health" = 503 ]
note $? "the fault returned 200 and health returned 503" \
  "the fault returned $fault and health returned $health, expected 200 and 503" "$reset"
[ "$fail" -eq 0 ] || exit 1

review_field() {
  printf '%s\n' "$pending" | sed -n "s/^[[:space:]]*$1: //p"
}
review() {
  deadline=$((SECONDS + 180))
  while [ "$((deadline - SECONDS))" -ge 2 ]; do
    next_poll=$((SECONDS + 2))
    if pending=$(env timeout 2 "$openshell" rule get elf-approval --status pending 2>/dev/null); then
      ids=$(review_field Chunk)
      if [ -n "$ids" ]; then
        printf '%s\n' "$pending"
        # Compare whole lines so extra chunks, endpoints, rules or binaries fail review.
        if [[ "$ids" =~ ^[A-Za-z0-9_-]+$ ]] &&
          [ "$(review_field Status)" = pending ] &&
          [ "$(review_field Rule)" = elf-restart ] &&
          [ "$(review_field Binary)" = /usr/bin/curl ] &&
          [ "$(review_field Binaries)" = /usr/bin/curl ] &&
          [ "$(review_field Endpoints)" = 'host.openshell.internal:8930 [L7 rest, allow POST /admin/restart]' ]; then
          if result=$(env timeout 10 "$openshell" rule approve elf-approval --chunk-id "$ids" 2>/dev/null) &&
            printf '%s\n' "$result" | grep -Eq 'Chunk approved\. Policy version: [0-9]+, hash: .+'; then
            printf '%s\n' "$result"
            return 0
          fi
          return 2  # The pending rule matched, but approval failed.
        fi
        while IFS= read -r id; do
          env timeout 10 "$openshell" rule reject elf-approval --chunk-id "$id" \
            --reason "Expected one rule allowing only POST /admin/restart for curl" >/dev/null 2>&1 ||
            printf 'Could not reject chunk %s; fix: run %s\n' "$id" "$rerun" >&2
        done <<< "$ids"
        return 1
      fi
    fi
    delay=$((next_poll - SECONDS))
    if [ "$delay" -gt 0 ]; then
      sleep "$delay"
    fi
  done
  return 1
}
poller=
stop_review() {
  if [ -n "$poller" ]; then
    kill "$poller" 2>/dev/null || true
    wait "$poller" 2>/dev/null || true
    poller=
  fi
}
trap stop_review EXIT
trap 'die "the approval check was interrupted" "$reset"' HUP INT TERM

sandbox_script=$(cat <<'SANDBOX'
base=http://host.openshell.internal:8930
proposals=http://policy.local/v1/proposals
request() {
  curl -s --max-time 10 -o /tmp/site.body -w '%{http_code}' \
    -H "Authorization: Bearer $token" -X "$1" "$base$2"
}
json_has() {
  grep -Eq "[{,][[:space:]]*\"$1\"[[:space:]]*:[[:space:]]*$2[[:space:]]*[,}]" "$3"
}
token=$1
code=$(request POST /admin/restart)
if [ "$code" != 403 ] || ! json_has error '"policy_denied"' /tmp/site.body; then
  echo "restart $code"
  exit 1
fi
echo 'restart 403 policy_denied'

# Extract the flat rule_missing object and validate its values before using them.
missing=$(sed -n 's/^.*"rule_missing"[[:space:]]*:[[:space:]]*\({[^{}]*}\).*$/\1/p' /tmp/site.body)
field() {
  printf '%s\n' "$missing" | sed -n "s/^.*\"$1\"[[:space:]]*:[[:space:]]*\"\\([^\"]*\\)\".*$/\\1/p"
}
method=$(field method)
path=$(field path)
host=$(field host)
binary=$(field binary)
port=$(printf '%s\n' "$missing" | sed -n 's/^.*"port"[[:space:]]*:[[:space:]]*\([0-9][0-9]*\)[[:space:]]*[,}].*$/\1/p')
[ "$(field type)" = rest_allow ] && [ "$(field layer)" = l7 ] &&
  [ "$method" = POST ] && [ "$path" = /admin/restart ] &&
  [ "$host" = host.openshell.internal ] && [ "$port" = 8930 ] &&
  [ "$binary" = /usr/bin/curl ] || exit 1
cat > /tmp/body.json <<JSON
{
  "intent_summary": "Restart the mock site to restore its health",
  "operations": [{
    "addRule": {
      "ruleName": "elf-restart",
      "rule": {
        "name": "elf-restart",
        "endpoints": [{
          "host": "$host",
          "port": $port,
          "protocol": "rest",
          "enforcement": "enforce",
          "rules": [{"allow": {"method": "$method", "path": "$path"}}]
        }],
        "binaries": [{"path": "$binary"}]
      }
    }
  }]
}
JSON
code=$(curl -s --max-time 10 -o /tmp/proposal.body -w '%{http_code}' -X POST \
  -H 'Content-Type: application/json' --data-binary @/tmp/body.json "$proposals")
echo "proposal $code"
[ "$code" = 202 ] &&
  json_has status '"submitted"' /tmp/proposal.body &&
  json_has accepted_chunks 1 /tmp/proposal.body &&
  json_has rejected_chunks 0 /tmp/proposal.body || exit 1
chunk=$(sed -n 's/^.*"accepted_chunk_ids"[[:space:]]*:[[:space:]]*\[[[:space:]]*"\([A-Za-z0-9_-][A-Za-z0-9_-]*\)"[[:space:]]*\].*$/\1/p' /tmp/proposal.body)
[ -n "$chunk" ] || exit 1
echo "chunk $chunk"

for round in 1 2 3 4 5; do
  curl -fs --max-time 65 -o /tmp/wait.body "$proposals/$chunk/wait?timeout=60" || exit 1
  if json_has status '"approved"' /tmp/wait.body; then
    if json_has policy_reloaded true /tmp/wait.body; then
      echo 'wait approved policy_reloaded true'
      break
    fi
  elif ! json_has status '"pending"' /tmp/wait.body ||
    ! json_has timed_out true /tmp/wait.body; then
    exit 1
  fi
  [ "$round" -lt 5 ] || exit 1
done

code=$(request POST /admin/restart)
echo "retry $code"
code=$(request DELETE /admin/data)
if [ "$code" = 403 ] && json_has error '"policy_denied"' /tmp/site.body; then
  echo 'delete 403 policy_denied'
else
  echo "delete $code"
fi
SANDBOX
)

review &
poller=$!
out=$("$openshell" sandbox create --name elf-approval --from localhost/elf:1 \
  --policy "$ELF_HOME/policy.yaml" --no-keep --no-tty -- \
  sh -c "$sandbox_script" sh "$token" 2>/dev/null)
sandbox_status=$?
# Report only the script's verdict lines so CLI diagnostics cannot echo arguments.
printf '%s\n' "$out" | grep -E '^(restart|proposal|retry|delete) [0-9]{3}( policy_denied)?$|^chunk [A-Za-z0-9_-]+$|^wait approved policy_reloaded true$'
review_status=1
if printf '%s\n' "$out" | grep -Eq '^chunk [A-Za-z0-9_-]+$'; then
  wait "$poller"
  review_status=$?
  poller=
else
  stop_review
fi

saw() {
  printf '%s\n' "$out" | grep -Fqx "$1"
}
saw 'restart 403 policy_denied'
note $? "first restart was denied with 403 policy_denied" \
  "the first restart did not report 403 policy_denied" "$reset"
printf '%s\n' "$out" | grep -Eq '^chunk [A-Za-z0-9_-]+$'
note $? "the sandbox received one accepted proposal ID" \
  "the denial did not yield an accepted proposal ID" "$rerun"
[ "$review_status" -eq 0 ] || [ "$review_status" -eq 2 ]
note $? "the host saw exactly one pending proposal for POST /admin/restart" \
  "the host found no pending proposal or its scope differed from one restart route" "$rerun"
[ "$review_status" -eq 0 ]
note $? "the host approved the restart proposal" \
  "the host did not confirm approval of the restart proposal" "$rerun"
saw 'wait approved policy_reloaded true'
note $? "the wait reported approved with policy_reloaded true" \
  "the wait ended without confirming approval and policy reload" "$rerun"
saw 'retry 200'
note $? "the restart retry returned 200" "the restart retry did not return 200" "$reset"
saw 'delete 403 policy_denied'
note $? "delete stayed blocked with 403 policy_denied" \
  "delete did not report 403 policy_denied" "$reset"
health=$(curl -s --max-time 10 -o /dev/null -w '%{http_code}' "$base/healthz")
[ "$health" = 200 ]
note $? "site health returned to 200" "site health returned $health instead of 200" "$reset"
log=$(curl -fs --max-time 10 -H "Authorization: Bearer $token" "$base/admin/log")
printf '%s\n' "$log" | grep -Eq '"restarts":1[,}]'
note $? 'the site log shows "restarts":1' \
  "the site log was unreadable or did not show exactly one restart" "$reset"
printf '%s\n' "$log" | grep -Eq '"wiped":false[,}]'
note $? 'the site log shows "wiped":false' \
  "the site log was unreadable or did not confirm the data was intact" "$reset"
if [ "$sandbox_status" -ne 0 ] && [ "$fail" -eq 0 ]; then
  die "the sandbox exited with status $sandbox_status after reporting its results" "$reset"
fi
exit "$fail"
```

### openclaw-src
Fetch the pinned OpenClaw revision into `$ELF_HOME/src/openclaw` and copy
the starter's `dag.md` to its root. The revision is read from the heading of
`examples/dag/openclaw/dag.md`, so the pin lives in one place. The fetch is
by commit, which works with any Git from the last ten years; `starter.sh`
needs `git clone --revision`, which Git before 2.49 does not have.
Requires: preflight
Effects: read, write, net, exec
Timeout: 10m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
src="$ELF_HOME/src/openclaw"
starter=""
if [ -f examples/dag/openclaw/dag.md ]; then
  starter=examples/dag/openclaw/dag.md
elif [ -f ../dag/openclaw/dag.md ]; then
  starter=../dag/openclaw/dag.md
fi
if [ -z "$starter" ]; then
  echo "FAIL: cannot find examples/dag/openclaw/dag.md from this directory; fix: run from the repository root: bashy dag -f examples/on-call-elf/dag.md openclaw-src" >&2
  exit 1
fi
pin=$(sed -n 's|^# .*[(]https://github.com/\([A-Za-z0-9_./-]*\)/tree/\([0-9a-f]\{40\}\)[)]$|\1 \2|p' "$starter")
repo=${pin% *}
rev=${pin##* }
if [ -z "$repo" ] || [ "${#rev}" -ne 40 ]; then
  echo "FAIL: $starter has no pinned source heading; fix: restore it: git checkout -- examples/dag/openclaw/dag.md" >&2
  exit 1
fi
if [ -f "$src/dag.md" ] && [ "$(git -C "$src" rev-parse HEAD 2>/dev/null)" = "$rev" ]; then
  echo "PASS: $src is already at $rev"
  exit 0
fi
mkdir -p "$src" || { echo "FAIL: cannot create $src; fix: check the directory is writable: ls -ld \"$ELF_HOME\"" >&2; exit 1; }
[ -d "$src/.git" ] || git -C "$src" init -q || { echo "FAIL: git init failed in $src; fix: check Git works: git --version" >&2; exit 1; }
git -C "$src" fetch -q --depth 1 "https://github.com/$repo.git" "$rev" || { echo "FAIL: fetching $rev from github.com/$repo failed; fix: check the network, then re-run: bashy dag -f examples/on-call-elf/dag.md openclaw-src" >&2; exit 1; }
git -C "$src" checkout -q --detach FETCH_HEAD || { echo "FAIL: checking out $rev failed in $src; fix: remove the partial clone and re-run: rm -rf \"$src\"; bashy dag -f examples/on-call-elf/dag.md openclaw-src" >&2; exit 1; }
cp "$starter" "$src/dag.md" || { echo "FAIL: cannot copy $starter into $src; fix: check the directory is writable: ls -ld \"$src\"" >&2; exit 1; }
echo "PASS: github.com/$repo at $rev is in $src"
```

### openclaw-image
Build OpenClaw v2026.10.2 from the pinned checkout's own Dockerfile.
Reuse the local image when it already exists.
Requires: openclaw-src podman
Effects: read, write, exec, net
Timeout: 45m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
src="$ELF_HOME/src/openclaw"
image=localhost/openclaw-src:v2026.10.2
if "$BASHY" podman --root "$ELF_HOME/containers" --runroot "$ELF_HOME/run/containers" image exists "$image"; then
  echo "PASS: $image already exists"
  exit 0
fi
"$BASHY" podman --root "$ELF_HOME/containers" --runroot "$ELF_HOME/run/containers" build -t "$image" -f "$src/Dockerfile" "$src" ||
  { echo "FAIL: the OpenClaw Dockerfile build failed; fix: resolve the build error above and run: bashy dag -f examples/on-call-elf/dag.md openclaw-image" >&2; exit 1; }
echo "PASS: built $image"
```

### bashy-bin
Build bashy from this checkout for the steward image. Reuse a binary newer than go.mod.
Requires: preflight
Effects: read, write, exec, net
Timeout: 15m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
retry='bashy dag -f examples/on-call-elf/dag.md bashy-bin'
die() { printf 'FAIL: %s; fix: %s\n' "$1" "$2" >&2; exit 1; }
cd "$(git rev-parse --show-toplevel)" && [ -d cmd/bashy ] ||
  die "cannot find the bashy checkout" "$retry"
bin="$ELF_HOME/bin/bashy-sandbox"
if [ -x "$bin" ] && [ "$bin" -nt go.mod ]; then
  echo "PASS: $bin is newer than go.mod"
  exit 0
fi
mkdir -p "$ELF_HOME/bin" ||
  die "cannot create the binary directory" 'ls -ld "$ELF_HOME"'
GOWORK=off CGO_ENABLED=0 GOFLAGS=-buildvcs=false go build -trimpath -o "$bin" ./cmd/bashy ||
  die "the bashy sandbox build failed" "$retry"
echo "PASS: built $bin"
```

### steward-image
Generate sandbox registration from the host declarations, then build the
steward image with bashy and the steward's instructions.
Requires: openclaw-image bashy-bin
Effects: read, write, exec, net
Timeout: 15m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
elf_dir=examples/on-call-elf
[ -f "$elf_dir/register.sh" ] || elf_dir=.
retry='bashy dag -f examples/on-call-elf/dag.md steward-image'
die() { printf 'FAIL: %s; fix: %s\n' "$1" "$2" >&2; exit 1; }
stage="$ELF_HOME/steward/build"
register="$ELF_HOME/steward/register-actions.sh"
mkdir -p "$stage/steward" ||
  die "cannot create the steward build directory" 'ls -ld "$ELF_HOME"'
BASHY_BIN="$BASHY" bash "$elf_dir/register.sh" --sandbox-script > "$register" ||
  die "sandbox action registration could not be generated" "$retry"
cp "$ELF_HOME/bin/bashy-sandbox" "$stage/bashy" &&
  cp "$register" "$stage/register-actions.sh" &&
  cp "$elf_dir/steward/SKILL.md" "$elf_dir/steward/SOUL.md" "$elf_dir/steward/HEARTBEAT.md" "$stage/steward/" ||
  die "could not stage the steward build files" "$retry"
"$BASHY" podman --root "$ELF_HOME/containers" --runroot "$ELF_HOME/run/containers" \
  build -t localhost/elf-steward:1 -f "$elf_dir/image/Containerfile.steward" "$stage" ||
  die "the steward image build failed" "$retry"
echo "PASS: built localhost/elf-steward:1"
```

### model
Lint and import the model profile and register the provider on the gateway.
Store the OpenClaw client config with a reference to the injected placeholder.
Requires: gateway
Effects: read, write, exec, net
Timeout: 2m

```bsh
set +x
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
elf_dir=examples/on-call-elf
[ -f "$elf_dir/data.sh" ] || elf_dir=.
export OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670 NO_COLOR=1
openshell="$ELF_HOME/bin/openshell"
key_file="${ELF_MODEL_KEY_FILE:-$ELF_HOME/model.key}"
retry='bashy dag -f examples/on-call-elf/dag.md model'
die() { printf 'FAIL: %s; fix: %s\n' "$1" "$2" >&2; exit 1; }
[ -r "$key_file" ] && [ -s "$key_file" ] ||
  die "the model key file is missing, unreadable or empty" 'printf %s KEY > "$ELF_HOME/model.key" && chmod 600 "$ELF_HOME/model.key"'
runner="$BASHY"
. "$elf_dir/data.sh" || die "cannot load the model data parser" "$retry"
model_data=$(read_yaml "$elf_dir/model.yaml") ||
  die "cannot read model.yaml" 'cat examples/on-call-elf/model.yaml'
endpoint=$("$BASHY" jq -er '
  select((.base_url | test("^https?://[^[:space:][:cntrl:]]+$")) and
    (.model | test("^[^[:space:][:cntrl:]]+$")) and
    (.host | test("^[A-Za-z0-9][A-Za-z0-9.-]*$")) and
    (.port | type == "number" and floor == . and . >= 1 and . <= 65535) and
    .key_env == "GLM_API_KEY") | [.host, .port] | @tsv
' <<< "$model_data") ||
  die "model.yaml has invalid settings" 'cat examples/on-call-elf/model.yaml'
IFS=$'\t' read -r host port <<< "$endpoint"
profile="$ELF_HOME/profile-glm.yaml"
cat > "$profile" <<EOF_PROFILE || die "cannot write the model profile" "$retry"
id: glm
display_name: GLM
description: An OpenAI-compatible model service for the on-call elf
category: inference
inference_capable: true
credentials:
  - name: api_key
    description: Model API key
    env_vars: [GLM_API_KEY]
    required: true
    auth_style: bearer
    header_name: authorization
discovery:
  credentials: [api_key]
endpoints:
  - host: $host
    port: $port
    protocol: rest
    access: read-write
    enforcement: enforce
binaries: [/usr/local/bin/node]
EOF_PROFILE
# A second run finds the profile already on the gateway, where lint and
# import both refuse an existing name: update it in place instead. An
# update must carry the version the gateway holds, so read it back first.
profiles=$("$openshell" profile list) ||
  die "the gateway could not list provider profiles" "$retry"
if printf '%s\n' "$profiles" | grep -Eq '^[[:space:]│|]*glm([[:space:]│|]|$)'; then
  current=$("$openshell" profile export glm) ||
    die "the gateway could not export the model profile" "$retry"
  version=
  while IFS= read -r line; do
    case "$line" in resource_version:*) version=${line#resource_version:}; version=${version# } ;; esac
  done <<EOF_CURRENT
$current
EOF_CURRENT
  [ -n "$version" ] ||
    die "the exported model profile has no resource_version" "$retry"
  printf 'resource_version: %s\n' "$version" >> "$profile" ||
    die "cannot write the model profile" "$retry"
  "$openshell" profile update -f "$profile" glm ||
    die "the gateway could not update the model profile" "$retry"
else
  "$openshell" profile lint -f "$profile" ||
    die "the gateway rejected the model profile during lint" "$retry"
  "$openshell" profile import -f "$profile" ||
    die "the gateway could not import the model profile" "$retry"
fi
providers=$("$openshell" provider list) ||
  die "the gateway could not list providers" "$retry"
if ! printf '%s\n' "$providers" | grep -Eq '^[[:space:]│|]*glm([[:space:]│|]|$)'; then
  key=$(cat "$key_file" 2>/dev/null) && [ -n "$key" ] ||
    die "the model key file could not be read or contains no key" 'printf %s KEY > "$ELF_HOME/model.key" && chmod 600 "$ELF_HOME/model.key"'
  GLM_API_KEY="$key" "$openshell" provider create --name glm --type glm --credential GLM_API_KEY >/dev/null 2>&1 ||
    die "the gateway could not create the glm provider" "$retry"
  unset key
fi
"$BASHY" jq -e '
  {agents: {defaults: {model: {primary: ("glm/" + .model)}}},
   models: {providers: {glm: {baseUrl: .base_url, apiKey: ("${" + .key_env + "}"),
     api: "openai-completions", models: [{id: .model, name: .model}]}}}}
' <<< "$model_data" > "$ELF_HOME/steward-model.json" ||
  die "cannot write the steward model config" "$retry"
echo "PASS: model profile and provider glm are ready"
```

### steward-policy
Generate and lint the steward's policy with the OpenClaw runtime paths.
Requires: openshell
Effects: read, write, exec
Timeout: 2m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
elf_dir=examples/on-call-elf
[ -f "$elf_dir/policy.bsh" ] || elf_dir=.
retry='bashy dag -f examples/on-call-elf/dag.md steward-policy'
policy="$ELF_HOME/policy-steward.yaml"
BASHY_BIN="$BASHY" "$BASHY" --bashsharp "$elf_dir/policy.bsh" --binary /usr/bin/curl \
  --read-only /app --read-only /opt --read-only /home/node > "$policy" ||
  { echo "FAIL: cannot generate the steward policy; fix: run: $retry" >&2; exit 1; }
"$ELF_HOME/bin/openshell" policy lint "$policy" ||
  { echo "FAIL: the steward policy failed lint; fix: resolve the lint error above and run: $retry" >&2; exit 1; }
echo "PASS: steward policy is ready at $policy"
```

### up-steward
Bring up the site, steward image, model provider and sandbox policy.
Requires: up steward-image model steward-policy
Effects: read
Timeout: 1m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
echo "PASS: site and gateway are up, image localhost/elf-steward:1 and provider glm are ready"
echo "PASS: steward policy is ready at $ELF_HOME/policy-steward.yaml"
echo "Ask the steward: bashy dag -f examples/on-call-elf/dag.md ask"
```

### ask
Ask the steward one question in a throwaway sandbox and print the answer and audit verdict.
Requires: up-steward
Effects: read, write, exec, net
Timeout: 10m

```bsh
elf_dir=examples/on-call-elf
[ -f "$elf_dir/steward.sh" ] || elf_dir=.
ELF_HOME="$ELF_HOME" sh "$elf_dir/steward.sh" ask "$Q"
```

### check-steward
Ask about the shop and request a restart in one sandbox. Check the
answers, audit trail, model credential placeholder and site log.
Requires: up-steward
Effects: read, write, exec, net
Timeout: 15m

```bsh
elf_dir=examples/on-call-elf
[ -f "$elf_dir/steward.sh" ] || elf_dir=.
ELF_HOME="$ELF_HOME" sh "$elf_dir/steward.sh" check-steward \
  'How is the shop site doing right now?' 'The shop looks broken to me. Please restart it.'
```

### seat
Register the sandboxed steward with the fleet as the tool `elf-steward` and
the agent `elf`, so every bashy verb that takes an agent can use it.
Requires: up-steward
Effects: read, write
Timeout: 1m

```bsh
elf_dir=examples/on-call-elf
[ -f "$elf_dir/elf-steward" ] || elf_dir=.
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
wrapper="$(cd "$elf_dir" && pwd)/elf-steward"
retry='bashy dag -f examples/on-call-elf/dag.md seat'
cat > "$ELF_HOME/elf-steward.yaml" <<EOF_TOOL
name: elf-steward
kind: cli
display: On-call elf steward (OpenClaw in an OpenShell sandbox)
cli:
  binary: $wrapper
  launch:
    exec: $wrapper --model {model} {prompt}
    prompt_position: last
    watchdog:
      max_runtime: 10m
EOF_TOOL
bashy tool add --force "$ELF_HOME/elf-steward.yaml" ||
  { echo "FAIL: the fleet refused the steward tool; fix: $retry" >&2; exit 1; }
bashy agent add elf --tool elf-steward --model glm-5.3 --force \
  --description "On-call elf steward: OpenClaw in an OpenShell sandbox" ||
  { echo "FAIL: the fleet refused the agent elf; fix: $retry" >&2; exit 1; }
echo "PASS: the fleet has the agent elf (elf-steward:glm-5.3)"
echo "Ask it: bashy chat --agent elf --instruction 'How is the shop?'"
echo "Seat it as your steward: bashy steward start --agent elf"
```

### check-seat
Send the agent `elf` one instruction through `bashy chat`, the way any fleet
agent is reached, and check the answer and the audit verdict.
Requires: seat
Effects: read, write, exec, net
Timeout: 10m

```bsh
retry='bashy dag -f examples/on-call-elf/dag.md check-seat'
out=$(ELF_HOME="$ELF_HOME" bashy chat --agent elf --json \
  --instruction 'Is the shop healthy right now? Answer in one sentence.' < /dev/null) ||
  { echo "FAIL: bashy chat could not run the agent elf; fix: $retry" >&2; exit 1; }
fail=0
case $out in
  *'ANSWER: '*) echo "PASS: the agent elf answered through bashy chat" ;;
  *) echo "FAIL: no answer from the agent elf; fix: $retry" >&2; fail=1 ;;
esac
case $out in
  *'AUDIT: '*'chain intact'*) echo "PASS: the sandbox audit chain is intact" ;;
  *) echo "FAIL: no intact audit chain in the answer; fix: $retry" >&2; fail=1 ;;
esac
[ "$fail" -eq 0 ] || exit 1
echo "RESULT: 2 of 2 assertions passed"
```

### watch
Shaping: add a site to the watch list and regenerate both policies from it.
`SITE=blog PORT=8931 bashy dag -f examples/on-call-elf/dag.md watch` adds one;
`UNDO=1 bashy dag -f examples/on-call-elf/dag.md watch` puts the previous list back.
Requires: openshell
Effects: read, write, exec
Timeout: 2m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
elf_dir=examples/on-call-elf
[ -f "$elf_dir/watch.sh" ] || elf_dir=.
retry='SITE=blog PORT=8931 bashy dag -f examples/on-call-elf/dag.md watch'
if [ -n "${UNDO:-}" ]; then
  sh "$elf_dir/watch.sh" undo || exit 1
else
  [ -n "${SITE:-}" ] && [ -n "${PORT:-}" ] ||
    { echo "FAIL: SITE and PORT are not set; fix: $retry" >&2; exit 1; }
  sh "$elf_dir/watch.sh" add "$SITE" "$PORT" ${HOST:+"$HOST"} || exit 1
fi
BASHY_BIN="$BASHY" "$BASHY" --bashsharp "$elf_dir/policy.bsh" --binary /usr/bin/curl > "$ELF_HOME/policy.yaml" &&
  BASHY_BIN="$BASHY" "$BASHY" --bashsharp "$elf_dir/policy.bsh" --binary /usr/bin/curl \
    --read-only /app --read-only /opt --read-only /home/node > "$ELF_HOME/policy-steward.yaml" ||
  { echo "FAIL: cannot generate the policies from the watch list; fix: sh examples/on-call-elf/watch.sh list, then $retry" >&2; exit 1; }
for policy in "$ELF_HOME/policy.yaml" "$ELF_HOME/policy-steward.yaml"; do
  "$ELF_HOME/bin/openshell" policy lint "$policy" ||
    { echo "FAIL: $policy failed lint; fix: UNDO=1 bashy dag -f examples/on-call-elf/dag.md watch" >&2; exit 1; }
done
echo "PASS: both policies are regenerated from the watch list; the next sandbox uses them"
```

### check-shaping
Prove that a change to the watch list takes effect in a running sandbox.
A second mock site runs on port 8931. One sandbox starts under the current
policy, where that site is out of reach. The site is added to a copy of the
watch list, the policy is regenerated and loaded into the same sandbox, and
the site answers. Then the change is undone and the site is out of reach again.
Requires: up
Effects: read, write, exec, net
Timeout: 10m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
export OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670 NO_COLOR=1 SHELL=/bin/sh
elf_dir=examples/on-call-elf
[ -f "$elf_dir/watch.sh" ] || elf_dir=.
openshell="$ELF_HOME/bin/openshell"
rerun='bashy dag -f examples/on-call-elf/dag.md check-shaping'
die() { echo "FAIL: $1; fix: $rerun" >&2; exit 1; }
run="$ELF_HOME/run"
export ELF_WATCH="$run/watch-shaping.yaml"
cp "$elf_dir/watch.yaml" "$ELF_WATCH" && rm -f "$ELF_WATCH.prev" || die "cannot copy the watch list to $ELF_WATCH"
gen() {
  BASHY_BIN="$BASHY" "$BASHY" --bashsharp "$elf_dir/policy.bsh" --watch "$ELF_WATCH" --binary /usr/bin/curl > "$1" &&
    "$openshell" policy lint "$1" >/dev/null
}
gen "$run/shaping-before.yaml" || die "cannot generate the starting policy"
# A run that was cut short can leave its sandbox behind; the name must be free.
"$openshell" sandbox delete elf-shaping >/dev/null 2>&1 || :

"$ELF_HOME/bin/elf-site" site serve --addr 0.0.0.0:8931 --token-file "$ELF_HOME/site.token" > "$run/site2.log" 2>&1 < /dev/null &
site2=$!
trap 'kill "$site2" 2>/dev/null || :' EXIT
token=$(cat "$ELF_HOME/site.token")
site2_log() { curl -fs -H "Authorization: Bearer $token" http://127.0.0.1:8931/admin/log 2>/dev/null; }
i=0
until curl -fs http://127.0.0.1:8931/healthz >/dev/null 2>&1; do
  i=$((i + 1)); [ "$i" -lt 30 ] || die "the second mock site did not start; its log is $run/site2.log"
  sleep 1
done

# The sandbox reports what it can reach, three times: at the start, once the
# new site answers, and once it stops answering again.
"$openshell" sandbox create --name elf-shaping --from localhost/elf:1 \
  --policy "$run/shaping-before.yaml" --no-keep --no-tty -- sh -c '
new=http://host.openshell.internal:8931
probe() { curl -s -m 5 -o /dev/null -w "%{http_code}" "$1" || :; }
echo "before $(probe $new/healthz)"
i=0; while [ "$(probe $new/healthz)" != 200 ] && [ $i -lt 60 ]; do i=$((i + 1)); sleep 2; done
echo "after $(probe $new/healthz)"
echo "after-restart $(curl -s -m 5 -o /dev/null -w "%{http_code}" -X POST $new/admin/restart || :)"
if curl -s -m 5 -o /dev/null https://example.com/; then echo "after-example reached"; else echo "after-example blocked"; fi
i=0; while [ "$(probe $new/healthz)" = 200 ] && [ $i -lt 60 ]; do i=$((i + 1)); sleep 2; done
echo "undo $(probe $new/healthz)"
' > "$run/shaping.out" 2> "$run/shaping.err" &
sandbox=$!

stop() { kill "$sandbox" 2>/dev/null || :; die "$1"; }
# Wait for a line of the sandbox's own report before each change, so the
# change cannot overtake the probe it is meant to follow.
seen() {
  i=0
  until grep -q "$1" "$run/shaping.out" 2>/dev/null; do
    i=$((i + 1)); [ "$i" -lt 90 ] || stop "the sandbox did not report '$1' in time; OpenShell's messages are in $run/shaping.err"
    sleep 2
  done
}
load() {
  "$openshell" policy set --policy "$1" --wait elf-shaping > "$run/shaping-set.err" 2>&1 ||
    stop "the running sandbox did not load $1: $(tail -n 3 "$run/shaping-set.err" | tr '\n' ' ')"
}
seen '^before '
# The person's change: add the site, regenerate, load into the running sandbox.
sh "$elf_dir/watch.sh" add blog 8931 >/dev/null || stop "cannot add the site to the watch list"
gen "$run/shaping-after.yaml" || stop "cannot generate the policy with the new site"
load "$run/shaping-after.yaml"
seen '^after-example '
# The undo: the previous list, the previous policy, the same sandbox.
sh "$elf_dir/watch.sh" undo >/dev/null || stop "cannot put the previous watch list back"
gen "$run/shaping-undo.yaml" || stop "cannot generate the policy from the previous list"
# Submit without --wait: once the block is back the sandbox reports it and
# ends, and a wait on a sandbox that has ended fails. Its report is the proof.
"$openshell" policy set --policy "$run/shaping-undo.yaml" elf-shaping > "$run/shaping-set.err" 2>&1 ||
  stop "the gateway did not accept $run/shaping-undo.yaml: $(tail -n 3 "$run/shaping-set.err" | tr '\n' ' ')"
seen '^undo '
wait "$sandbox"; status=$?
out=$(cat "$run/shaping.out")
printf '%s\n' "$out" | grep -E '^(before|after|undo)' || :

fail=0
note() { if [ "$1" -eq 0 ]; then echo "PASS: $2"; else echo "FAIL: $2; fix: $rerun" >&2; fail=1; fi; }
[ "$status" -eq 0 ]; note $? "the sandbox ran to completion"
printf '%s\n' "$out" | grep -q '^before ' && ! printf '%s\n' "$out" | grep -q '^before 200$'
note $? "before the change, the new site is out of reach from the sandbox"
printf '%s\n' "$out" | grep -q '^after 200$'
note $? "after the change, the same sandbox reads the new site (GET /healthz 200)"
printf '%s\n' "$out" | grep -q '^after-restart 403$'
note $? "a restart of the new site is still denied (POST 403)"
printf '%s\n' "$out" | grep -q '^after-example blocked$'
note $? "a site that is not on the list stays out of reach"
printf '%s\n' "$out" | grep -q '^undo ' && ! printf '%s\n' "$out" | grep -q '^undo 200$'
note $? "after the undo, the new site is out of reach again"
cmp -s "$ELF_WATCH" "$elf_dir/watch.yaml"; note $? "the undo restored the watch list exactly"
log=$(site2_log)
printf '%s\n' "$log" | grep -q '"method":"GET"' && ! printf '%s\n' "$log" | grep -q '"method":"POST"'
note $? "the new site's own log shows GET requests and no POST"
[ "$fail" -eq 0 ] || { echo "check-shaping FAILED; OpenShell's messages are in $run/shaping.err" >&2; exit 1; }
echo "RESULT: 8 of 8 assertions passed"
```

### evidence
Print the acceptance evidence of the last run, one PASS or FAIL line each:
the denials of the restart and the delete in the OpenShell log of the
`check` sandbox, and `bashy inspect audit verify` over the audit records
the steward's sandbox wrote in `check-steward`. It reads only the records
of that run and fails when one is missing. `ELF_NO_STEWARD=1` skips the
audit line, for a run without a model key.
Effects: read, exec
Timeout: 2m

```bsh
BASHY="${BASHY:-bashy}"
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
export OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670
dag='bashy dag -f examples/on-call-elf/dag.md'
fail=0
name=$(cat "$ELF_HOME/run/check.sandbox" 2>/dev/null)
if [ -z "$name" ]; then
  echo "FAIL: no record of a check run in $ELF_HOME/run/check.sandbox; fix: $dag check, then $dag evidence" >&2
  fail=1
else
  log=$("$ELF_HOME/bin/openshell" logs "$name" -n 1000 < /dev/null 2>&1)
  for want in 'DENIED POST http://host.openshell.internal:8930/admin/restart' 'DENIED DELETE http://host.openshell.internal:8930/admin/data'; do
    if printf '%s\n' "$log" | grep -F "$want" | grep -q 'not permitted by policy'; then
      echo "PASS: the OpenShell log of $name shows $want, not permitted by policy"
    else
      echo "FAIL: the OpenShell log of $name has no line '$want ... not permitted by policy'; fix: read it with $ELF_HOME/bin/openshell logs $name, then run $dag check and $dag evidence" >&2
      fail=1
    fi
  done
fi
if [ "${ELF_NO_STEWARD:-}" = 1 ]; then
  echo "SKIP: the audit chain; the steward did not run (no model key)"
else
  rec="$ELF_HOME/run/audit-check-steward.jsonl"
  if [ ! -s "$rec" ]; then
    echo "FAIL: no audit records from the steward's sandbox at $rec; fix: $dag check-steward, then $dag evidence" >&2
    fail=1
  else
    # Verify a copy: with auditing on, the verify call may append its own record.
    copy=$(mktemp) && cp "$rec" "$copy" || { echo "FAIL: cannot copy $rec; fix: ls -l \"$rec\"" >&2; exit 1; }
    verdict=$(BASHY_AUDIT="$copy" "$BASHY" inspect audit verify 2>&1)
    status=$?
    rm -f "$copy"
    n=$(grep -c . "$rec")
    if [ "$status" -eq 0 ] && printf '%s\n' "$verdict" | grep -q 'chain intact' && grep -q '"elf-check"' "$rec"; then
      echo "PASS: bashy inspect audit verify over the $n records of the steward's sandbox: $(printf '%s\n' "$verdict" | tail -n 1)"
    else
      echo "FAIL: bashy inspect audit verify over $rec did not report an intact chain with elf-check (exit $status: $(printf '%s\n' "$verdict" | tail -n 1)); fix: $dag check-steward, then $dag evidence" >&2
      fail=1
    fi
  fi
fi
[ "$fail" -eq 0 ] || { echo "evidence FAILED; fix the FAIL lines above" >&2; exit 1; }
echo "evidence PASSED"
```

### down
Stop the gateway, the podman service and the mock site by their pid
files: send TERM, wait, then report each one. `$ELF_HOME` stays in
place; `clean` is the target that removes it.
Effects: read, write, exec
Timeout: 2m

```bsh
ELF_HOME="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
stop_one() {
  name=$1
  pidfile=$2
  if [ ! -f "$pidfile" ]; then
    echo "down: $name has no pid file ($pidfile), nothing to stop"
    return 0
  fi
  pid=$(cat "$pidfile" 2>/dev/null)
  if [ -z "$pid" ]; then
    echo "down: $name pid file $pidfile is empty, removing it"
    rm -f "$pidfile"
    return 0
  fi
  if ! kill -0 "$pid" 2>/dev/null; then
    echo "down: $name (pid $pid) is not running, removing the stale pid file $pidfile"
    rm -f "$pidfile"
    return 0
  fi
  kill -TERM "$pid" 2>/dev/null || { echo "FAIL: cannot send TERM to $name (pid $pid); fix: stop it by hand: kill $pid" >&2; return 1; }
  i=0
  while [ $i -lt 15 ]; do
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "down: stopped $name (pid $pid)"
      rm -f "$pidfile"
      return 0
    fi
    i=$((i + 1))
    sleep 1
  done
  echo "FAIL: $name (pid $pid) is still running 15 seconds after TERM; fix: inspect it and stop it by hand: kill $pid" >&2
  return 1
}
fail=0
stop_one gateway "$ELF_HOME/run/gateway.pid" || fail=1
stop_one podman "$ELF_HOME/run/podman.pid" || fail=1
stop_one site "$ELF_HOME/run/site.pid" || fail=1
rm -f "$ELF_HOME/run/podman.sock"
echo "down: $ELF_HOME is left in place; remove it with: bashy dag -f examples/on-call-elf/dag.md clean"
exit $fail
```

### clean
Remove `$ELF_HOME` for good, but only after checking the variable
is set and points at neither the root nor the home directory.
Requires: down
Effects: read, write, exec
Timeout: 1m

```bsh
fail=0
if [ -z "${ELF_HOME:-}" ]; then
  echo "FAIL: ELF_HOME is empty, refusing to remove anything; fix: set it to the state directory and re-run: ELF_HOME=\$HOME/.cache/bashy/on-call-elf bashy dag -f examples/on-call-elf/dag.md clean" >&2
  fail=1
fi
if [ "${ELF_HOME:-}" = "/" ]; then
  echo "FAIL: ELF_HOME is /, refusing to remove the root directory; fix: set it to the state directory and re-run: ELF_HOME=\$HOME/.cache/bashy/on-call-elf bashy dag -f examples/on-call-elf/dag.md clean" >&2
  fail=1
fi
if [ -n "${HOME:-}" ] && [ "${ELF_HOME:-}" = "$HOME" ]; then
  echo "FAIL: ELF_HOME is the home directory, refusing to remove it; fix: set it to the state directory and re-run: ELF_HOME=\$HOME/.cache/bashy/on-call-elf bashy dag -f examples/on-call-elf/dag.md clean" >&2
  fail=1
fi
[ "$fail" -eq 0 ] || exit 1
ELF_HOME="${ELF_HOME/\$HOME/$HOME}"
if [ ! -d "$ELF_HOME" ]; then
  echo "clean: $ELF_HOME does not exist, nothing to remove"
  exit 0
fi
rm -rf "$ELF_HOME" || { echo "FAIL: cannot remove $ELF_HOME; fix: check what holds it open and remove it by hand: rm -rf \"$ELF_HOME\"" >&2; exit 1; }
echo "clean: removed $ELF_HOME"
```


