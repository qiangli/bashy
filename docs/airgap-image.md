# The offline bashy image — what works inside it

**Bashy is all you need.** With nothing but the release download — no git, go,
podman or docker on the host — build the image and run your Bash# script with
no network:

```sh
bashy self image
bashy podman run --rm --network=none -v "$PWD:/work" -w /work localhost/bashy:<ver>-linux-<arch> --bashsharp ./script.bsh
```

The image is `FROM scratch` plus one static binary: bashy as it is — Bash 5.3,
`--posix`, Bash#, the builtin coreutils, and the yoke verbs that make sense
with no network. Nothing else is in it: no libc, no shell but bashy, no
external tools. Every row of the table below was **measured** by
`scripts/airgap-container-smoke.sh` (`make smoke-airgap-container`,
`bashy dag smoke-airgap`) running that exact probe under
`--network=none --read-only --cap-drop=ALL`; the table is generated from the
script's output, and the gate fails when the doc and the measurement
disagree: on the gate host for every merge to main (`bashy dag
contained-gate`, linux amd64 — `tools/bashy-build/README.md`, "Merge gate"),
and on demand in CI (`.github/workflows/airgap-image.yml`, linux amd64 +
arm64, `workflow_dispatch` only). Sprint 227.

## How it is built, and by what

`bashy self image` fetches the release's static `bashy-scratch-linux-<arch>`
artifact (the `bashy_scratch` profile: static, purego-free — `make
verify-bashy-scratch` proves it) through the same checksum→cache path as every
managed download, writes the five-line Containerfile around it and builds
through `bashy podman`. From a source checkout, `bashy dag build-image` images
the candidate instead.

Releases retain the checksum-verified scratch binary assets and no longer publish
or promote a public GHCR scratch image. Install Bashy first, run `bashy self image`,
and use the resulting local image reference for containers. Set
`BASHY_SANDBOX_IMAGE` to that reference for sandbox consumers; registry publication
is not a release prerequisite.

`bashy podman` is the engine bashy provisions for itself — pinned upstream
releases, sha256 committed in the source, fetched into `$BASHY_BIN_CACHE` and
exec'd as separate processes, never linked or bundled
(`docs/licensing-supply-chain-policy.md`):

| host | what bashy fetches (pinned) | runs the image |
|---|---|---|
| Linux amd64 / arm64 | a complete static podman (podman + conmon + crun/runc + netavark/aardvark-dns, from `mgoltzsche/podman-static`) | natively, rootless or rootful |
| macOS arm64 | the podman machine client + gvproxy + vfkit | inside the podman machine (a Linux VM podman initialises) |
| Windows amd64 / arm64 | the podman machine client (gvproxy + win-sshproxy ship with it) | inside the podman machine on WSL2 — every Windows edition |

A host podman already on `$PATH` is used instead (tier 3); `BASHY_OCI` names
another engine outright.

## What the host needs

Measured by `scripts/self-contained-image-smoke.sh` from the published release
archive on a host with `$PATH` scrubbed of git/go/cc/podman/docker and an empty
`$BASHY_BIN_CACHE`; the provision inventory it prints is this list.

- **Linux:** nothing bashy does not fetch, with three host facts stated: rootless
  podman needs `newuidmap`/`newgidmap` on `$PATH` and a `/etc/subuid` entry for
  the user (shadow-utils — present on every mainstream distro; as root none of
  this applies); the kernel's overlay/user-namespace support (any kernel ≥ 5.11);
  and **Ubuntu 24.04+ with `kernel.apparmor_restrict_unprivileged_userns=1`**:
  a rootless podman from an unpackaged path (ours) is moved into the
  `unprivileged_userns` AppArmor profile when it creates its user namespace,
  and that profile denies exec of `/proc/self/exe` — every rootless command
  dies with "failed to reexec: Permission denied" (audit-log proven on a
  GitHub `ubuntu-24.04` runner; the distro's `/usr/bin/podman` escapes through
  its packaged profile). bashy prints the way out before exec: run as root, or
  once `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0`
  (persist it in `/etc/sysctl.d/`). Some 24.04 kernels do not enforce it
  (rootless build + run passed untouched on a 6.8 server kernel); the sysctl
  makes it moot everywhere.
- **macOS:** nothing but macOS. The first `bashy podman machine init` downloads
  the machine OS image (podman's own fetch, upstream terms) and creates the VM —
  measured 28 s init + 12 s start on an Apple-silicon box, once. Mount paths must
  be under what the machine shares (`/Users`, `/private`, `/var/folders`): `/tmp`
  is a symlink to `/private/tmp` on the host and does not exist inside the VM —
  `-v "$(pwd -P):/work"` if you work under `/tmp`.
- **Windows:** WSL2 enabled (`wsl --install`, any edition). No managed Windows
  podman in this release: a host podman on `$PATH` is what Windows uses today.

## Toolchains for fences: on demand or preloaded

Bash# fences (`~~~py`, `embed python "./bench.py" as bm` …) and bashy's own
rebuild need toolchains bashy provisions. Two ways to get them into the image:

- **On demand (the lean image).** The first fence run fetches what it needs,
  exactly as on any host. The image has no libc and no CA bundle, so bashy
  carries its own TLS roots (exported as `SSL_CERT_FILE` for the toolchains it
  runs), picks uv's static musl build, installs musl's loader (Alpine
  v3.24 `musl-1.2.6-r2`, MIT, sha256-pinned) at
  `/lib/ld-musl-<arch>.so.1`, and lets uv install a musl CPython. Needs network
  on first use and a writable root; a read-only root gets an error naming the
  variant below. Measured: first `embed python` run ~4 s; `bashy go build
  ./cmd/bashy` inside the image rebuilds bashy in ~40 s.
- **Preloaded (a variant).** `bashy self image --with python` (and/or `go`)
  runs that same provisioning at build time into its own layer under
  `/opt/bashy` — outside `/tmp`, so `--read-only --tmpfs /tmp` still sees it.
  Fences then run offline with no first-use download. Measured on arm64: lean
  104 MB, `--with python` 234 MB, `--with go` 356 MB; the `embed python`
  script runs in 0.54 s under `--network=none --read-only`. Rust is not a
  variant yet.

### PowerShell and C# fences (`--with pwsh`)

The `powershell` and `csharp` fences share one PowerShell 7.6.6 runtime. The
image has no libc and no C++ runtime, so on first use bashy provisions all of
this (yoke `external/pwsh/musl.go`; licences and the libstdc++/libgcc ruling
are in `fence-toolchain-licenses.md`):

- musl's loader at `/lib`, the same pin the Python path uses;
- `libstdc++`, `libgcc_s`, `libssl` and `libcrypto` from pinned Alpine v3.24
  packages, installed in a private directory under bashy's cache. Only the
  PowerShell process sees that directory, through `LD_LIBRARY_PATH`;
- **x64:** the upstream self-contained `linux-musl-x64` PowerShell archive;
- **arm64:** upstream has no self-contained musl arm64 archive. bashy uses
  the architecture-neutral framework-dependent archive on Microsoft's
  `dotnet-runtime-10.0.12-linux-musl-arm64` tarball, plus Alpine's musl build
  of `libpsl-native`.

Globalization is **invariant** (`DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1`;
ICU is not provisioned). The current culture is the invariant culture, so
culture-sensitive formatting (dates, `"{0:N}"`, sorting) follows invariant
rules rather than a host locale. A caller that sets the variable itself keeps
its own value. TLS works: .NET loads the provisioned OpenSSL and reads bashy's
own CA bundle through `SSL_CERT_FILE`.

The image carries a two-entry `/etc/passwd` and `/etc/group` (root, whose home
is `$HOME`, and nobody). .NET resolves the current user through musl's
`getpwuid_r`, and with no `/etc/passwd` at all PowerShell exits during
initialization with "No such file or directory". A uid that has no entry (for
example `--user 1000`) runs fine.

On demand needs network and a writable root, exactly like Python. A read-only
root or a non-root user gets an error naming `--with pwsh`. The preloaded
variant needs neither and runs as any uid.

Engineering measurement on the development Mac (2026-10-04, podman machine,
applehv), with a local `make build-bashy-scratch` artifact of this candidate.
This measurement is not the Sprint 358 host acceptance gate. That artifact
is larger than the release figures above. amd64 ran under Rosetta emulation,
so its times are emulated, not native:

| | arm64 | amd64 (emulated) |
|---|---|---|
| lean image | 135 MB | 144 MB |
| `--with pwsh` image | 304 MB (+169 MB) | 341 MB (+197 MB) |
| `bashy self image --with pwsh`, whole build (pwsh fetched and started once) | 9.2 s | 9.8 s |
| first PowerShell + C# script, lean image, on demand (downloads included) | 11.0 s | 7.2 s |
| `pwsh -Command "ok"`, preloaded, `--network=none --read-only` (5 runs) | 0.64–0.68 s | 2.8–3.6 s |
| PowerShell script with a C# `Add-Type`, preloaded, offline (5 runs) | 0.91–0.95 s | 3.3–3.6 s |
| container start baseline (`bashy -c true`) | 0.17–0.26 s | — |

All of these runs printed the same result lines: the PowerShell version,
the C# method results, a pipeline and a SHA-256 through OpenSSL.
The required x64 and arm64 on-demand and preloaded offline image gates ran
the same combined PowerShell/C# Bash# fixture on the authorized test hosts;
all four stdout captures match SHA-256
`5e0a962c1b15a14dd48f33eb19e9144f08441c667a102bf479c638fd2df973c3`.
The fixture and per-lane record are in the private umbrella
`docs/sprint-358-evidence.md`. Final frozen-candidate certification remains
S358.10.

### 1.0-claim evidence: lean image on linux/arm64 (2026-10-08, Sprint 379)

Built from bashy main `39ba5d27` on macos-host (Apple Silicon) into the
running podman machine `bashy` (applehv, linux/arm64): the static linux/arm64
scratch artifact (tags `bashy_scratch`, `-w` + version stamps, 127,349,902
bytes) wrapped by main's own `bashy self image --arch arm64` through main's
podman provisioning. Result `localhost/bashy:dev-linux-arm64`: FROM scratch
plus one binary, `/tmp`, and the two-line `/etc` — 127 MB uncompressed
(`podman images`), 54,025,500 bytes compressed (`podman save | gzip`).
Cold-start `run --version` takes 0.3 s and reports
`5.3.0(1)-bashy-dev (39ba5d27)`. Every probe ran under `--network=none
--read-only --cap-drop=ALL --tmpfs /tmp` and passed: `--version`, `-c`
arithmetic, `--posix`, `--bashsharp` hello/kwargs/enums (each output matches
its `.expected`), `echo $HOME` prints `$HOME` (Stage 0 canonicalization,
stated), `curl` absent, `commands --all --json`, plus builtin/coreutils/verb
spot checks (`type -t echo`, in-process `echo --version`, `ask --help`).
Nothing failed, so the image needed no change.

## The table

`in the image` reads: **works** — the probe ran and exited 0; **present** — the
name resolved and ran in-process but its `--version`/`--help` exits non-zero
(the note has the first line); **stated** — it works, with a behaviour you
should know; **not usable offline** — the verb is
present but is an engine, remote-by-design or a bin-managed external (it would
download, and `--network=none` refuses); **absent** — not in the image at all.

Two rows to know about: `echo $HOME` prints the literal `$HOME` on a non-tty
sink (a container's stdout always is) — bashy's Stage 0 output canonicalization
(`internal/agentos/output_reduce.go`), which a terminal bypasses; and islands
that need a toolchain (`~~~py`, `~~~go`, …) are not in this image — an
externals variant is a separate story.

<!-- airgap-table:begin (generated by scripts/airgap-container-smoke.sh — do not edit) -->
| section | name | in the image | note |
|---|---|---|---|
| builtins | `.` | works | bash builtin |
| builtins | `:` | works | bash builtin |
| builtins | `[` | works | bash builtin |
| builtins | `alias` | works | bash builtin |
| builtins | `bg` | works | bash builtin |
| builtins | `bind` | works | bash builtin |
| builtins | `break` | works | bash builtin |
| builtins | `builtin` | works | bash builtin |
| builtins | `caller` | works | bash builtin |
| builtins | `cd` | works | bash builtin |
| builtins | `command` | works | bash builtin |
| builtins | `compgen` | works | bash builtin |
| builtins | `complete` | works | bash builtin |
| builtins | `compopt` | works | bash builtin |
| builtins | `continue` | works | bash builtin |
| builtins | `declare` | works | bash builtin |
| builtins | `dirs` | works | bash builtin |
| builtins | `disown` | works | bash builtin |
| builtins | `echo` | works | bash builtin |
| builtins | `enable` | works | bash builtin |
| builtins | `eval` | works | bash builtin |
| builtins | `exec` | works | bash builtin |
| builtins | `exit` | works | bash builtin |
| builtins | `export` | works | bash builtin |
| builtins | `false` | works | bash builtin |
| builtins | `fc` | works | bash builtin |
| builtins | `fg` | works | bash builtin |
| builtins | `getopts` | works | bash builtin |
| builtins | `hash` | works | bash builtin |
| builtins | `help` | works | bash builtin |
| builtins | `history` | works | bash builtin |
| builtins | `jobs` | works | bash builtin |
| builtins | `kill` | works | bash builtin |
| builtins | `let` | works | bash builtin |
| builtins | `local` | works | bash builtin |
| builtins | `logout` | works | bash builtin |
| builtins | `mapfile` | works | bash builtin |
| builtins | `popd` | works | bash builtin |
| builtins | `printf` | works | bash builtin |
| builtins | `pushd` | works | bash builtin |
| builtins | `pwd` | works | bash builtin |
| builtins | `read` | works | bash builtin |
| builtins | `readarray` | works | bash builtin |
| builtins | `readonly` | works | bash builtin |
| builtins | `return` | works | bash builtin |
| builtins | `set` | works | bash builtin |
| builtins | `shift` | works | bash builtin |
| builtins | `shopt` | works | bash builtin |
| builtins | `source` | works | bash builtin |
| builtins | `suspend` | works | bash builtin |
| builtins | `test` | works | bash builtin |
| builtins | `times` | works | bash builtin |
| builtins | `trap` | works | bash builtin |
| builtins | `true` | works | bash builtin |
| builtins | `type` | works | bash builtin |
| builtins | `typeset` | works | bash builtin |
| builtins | `ulimit` | works | bash builtin |
| builtins | `umask` | works | bash builtin |
| builtins | `unalias` | works | bash builtin |
| builtins | `unset` | works | bash builtin |
| builtins | `wait` | works | bash builtin |
| coreutils | `ar` | not usable offline | bin-managed external: would download - ar: ar <ver> is not provisioned |
| coreutils | `arch` | works | arch (qiangli/coreutils) <ver> |
| coreutils | `ast` | works | Usage: ast <subcommand> [args] |
| coreutils | `at` | works | at (qiangli/coreutils) <ver> |
| coreutils | `atq` | works | atq (qiangli/coreutils) <ver> |
| coreutils | `atrm` | works | atrm (qiangli/coreutils) <ver> |
| coreutils | `awk` | works | awk (qiangli/coreutils) <ver> |
| coreutils | `b2sum` | works | b2sum (qiangli/coreutils) <ver> |
| coreutils | `base32` | works | base32 (qiangli/coreutils) <ver> |
| coreutils | `base64` | works | base64 (qiangli/coreutils) <ver> |
| coreutils | `basename` | works | basename (qiangli/coreutils) <ver> |
| coreutils | `basenc` | works | basenc (qiangli/coreutils) <ver> |
| coreutils | `batch` | works | batch (qiangli/coreutils) <ver> |
| coreutils | `bc` | works | bc (qiangli/coreutils) <ver> |
| coreutils | `browser` | works | browser (qiangli/coreutils) <ver> |
| coreutils | `cal` | works | cal (qiangli/coreutils) <ver> |
| coreutils | `cat` | works | cat (qiangli/coreutils) <ver> |
| coreutils | `chcon` | works | chcon (qiangli/coreutils) <ver> |
| coreutils | `chgrp` | works | chgrp (qiangli/coreutils) <ver> |
| coreutils | `chmod` | works | chmod (qiangli/coreutils) <ver> |
| coreutils | `chown` | works | chown (qiangli/coreutils) <ver> |
| coreutils | `cksum` | works | cksum (qiangli/coreutils) <ver> |
| coreutils | `clip` | works | clip (qiangli/coreutils) <ver> |
| coreutils | `cmp` | works | cmp (qiangli/coreutils) <ver> |
| coreutils | `comm` | works | comm (qiangli/coreutils) <ver> |
| coreutils | `cp` | works | cp (qiangli/coreutils) <ver> |
| coreutils | `crontab` | works | crontab (qiangli/coreutils) <ver> |
| coreutils | `csplit` | works | csplit (qiangli/coreutils) <ver> |
| coreutils | `ctags` | not usable offline | bin-managed external: would download - ctags: ctags <ver> is not provi |
| coreutils | `cut` | works | cut (qiangli/coreutils) <ver> |
| coreutils | `cygpath` | works | cygpath (qiangli/coreutils) <ver> |
| coreutils | `date` | works | date (qiangli/coreutils) <ver> |
| coreutils | `db` | works | db create\|show\|check\|backup\|restore\|drop\|export\|import [--engin |
| coreutils | `dd` | works | dd (qiangli/coreutils) <ver> |
| coreutils | `df` | works | df (qiangli/coreutils) <ver> |
| coreutils | `diff` | works | diff (qiangli/coreutils) <ver> |
| coreutils | `dir` | works | dir (qiangli/coreutils) <ver> |
| coreutils | `dircolors` | works | dircolors (qiangli/coreutils) <ver> |
| coreutils | `dirname` | works | dirname (qiangli/coreutils) <ver> |
| coreutils | `du` | works | du (qiangli/coreutils) <ver> |
| coreutils | `duration` | works | duration (qiangli/coreutils) <ver> |
| coreutils | `ed` | works | ed (qiangli/coreutils) <ver> |
| coreutils | `env` | works | env (qiangli/coreutils) <ver> |
| coreutils | `ex` | not usable offline | bin-managed external: would download - ex: ex <ver> is not provisioned |
| coreutils | `expand` | works | expand (qiangli/coreutils) <ver> |
| coreutils | `expr` | works | expr (qiangli/coreutils) <ver> |
| coreutils | `factor` | works | factor (qiangli/coreutils) <ver> |
| coreutils | `fetch` | works | fetch (qiangli/coreutils) <ver> |
| coreutils | `file` | works | file (qiangli/coreutils) <ver> |
| coreutils | `find` | works | find (qiangli/coreutils) <ver> |
| coreutils | `fmt` | works | fmt (qiangli/coreutils) <ver> |
| coreutils | `fold` | works | fold (qiangli/coreutils) <ver> |
| coreutils | `gencat` | present | runs in-process; --version/--help rc=2: gencat: usage: gencat catfile  |
| coreutils | `getconf` | works | getconf (qiangli/coreutils) <ver> |
| coreutils | `graph` | works | Usage: graph <subcommand> [args] |
| coreutils | `grep` | works | grep (qiangli/coreutils) <ver> |
| coreutils | `groups` | works | groups (qiangli/coreutils) <ver> |
| coreutils | `gunzip` | works | gunzip (qiangli/coreutils) <ver> |
| coreutils | `gzip` | works | gzip (qiangli/coreutils) <ver> |
| coreutils | `head` | works | head (qiangli/coreutils) <ver> |
| coreutils | `hexdump` | works | hexdump (qiangli/coreutils) <ver> |
| coreutils | `hostid` | works | hostid (qiangli/coreutils) <ver> |
| coreutils | `hostname` | works | hostname (qiangli/coreutils) <ver> |
| coreutils | `iconv` | works | iconv (qiangli/coreutils) <ver> |
| coreutils | `id` | works | id (qiangli/coreutils) <ver> |
| coreutils | `install` | works | install (qiangli/coreutils) <ver> |
| coreutils | `join` | works | join (qiangli/coreutils) <ver> |
| coreutils | `jq` | works | jq (qiangli/coreutils) <ver> |
| coreutils | `lens` | works | lens (qiangli/coreutils) <ver> |
| coreutils | `lens-script` | works | lens-script (qiangli/coreutils) <ver> |
| coreutils | `link` | works | link (qiangli/coreutils) <ver> |
| coreutils | `ln` | works | ln (qiangli/coreutils) <ver> |
| coreutils | `locale` | works | locale (qiangli/coreutils) <ver> |
| coreutils | `localedef` | works | Usage: localedef [-c] [-f charmap] [-i sourcefile] [-u codeset] name |
| coreutils | `logger` | works | logger (qiangli/coreutils) <ver> |
| coreutils | `logname` | works | logname (qiangli/coreutils) <ver> |
| coreutils | `lp` | works | lp (qiangli/coreutils) <ver> |
| coreutils | `ls` | works | ls (qiangli/coreutils) <ver> |
| coreutils | `m4` | works | m4 (qiangli/coreutils) <ver> |
| coreutils | `mail` | works | mail (qiangli/coreutils) <ver> |
| coreutils | `mailx` | works | mailx (qiangli/coreutils) <ver> |
| coreutils | `make` | works | make (qiangli/coreutils) <ver> |
| coreutils | `man` | present | runs in-process; --version/--help rc=2: man: unsupported option --help |
| coreutils | `md5sum` | works | md5sum (qiangli/coreutils) <ver> |
| coreutils | `mesg` | works | mesg (qiangli/coreutils) <ver> |
| coreutils | `mkdir` | works | mkdir (qiangli/coreutils) <ver> |
| coreutils | `mkfifo` | works | mkfifo (qiangli/coreutils) <ver> |
| coreutils | `mknod` | works | mknod (qiangli/coreutils) <ver> |
| coreutils | `mktemp` | works | mktemp (qiangli/coreutils) <ver> |
| coreutils | `more` | works | more (qiangli/coreutils) <ver> |
| coreutils | `mv` | works | mv (qiangli/coreutils) <ver> |
| coreutils | `ncal` | works | cal (qiangli/coreutils) <ver> |
| coreutils | `newgrp` | works | bash builtin |
| coreutils | `nice` | works | nice (qiangli/coreutils) <ver> |
| coreutils | `nl` | works | nl (qiangli/coreutils) <ver> |
| coreutils | `nm` | not usable offline | bin-managed external: would download - nm: nm <ver> is not provisioned |
| coreutils | `nohup` | works | bash builtin |
| coreutils | `nproc` | works | nproc (qiangli/coreutils) <ver> |
| coreutils | `ntp` | works | ntp (qiangli/coreutils) <ver> |
| coreutils | `numfmt` | works | numfmt (qiangli/coreutils) <ver> |
| coreutils | `od` | works | od (qiangli/coreutils) <ver> |
| coreutils | `paste` | works | paste (qiangli/coreutils) <ver> |
| coreutils | `patch` | works | patch (qiangli/coreutils) <ver> |
| coreutils | `pathchk` | works | pathchk (qiangli/coreutils) <ver> |
| coreutils | `pax` | works | pax (qiangli/coreutils) <ver> |
| coreutils | `pinky` | works | pinky (qiangli/coreutils) <ver> |
| coreutils | `posix-providers` | works | posix-providers <subcommand> |
| coreutils | `pr` | works | pr (qiangli/coreutils) <ver> |
| coreutils | `printenv` | works | printenv (qiangli/coreutils) <ver> |
| coreutils | `ps` | works | ps (qiangli/coreutils) <ver> |
| coreutils | `ptx` | works | ptx (qiangli/coreutils) <ver> |
| coreutils | `readlink` | works | readlink (qiangli/coreutils) <ver> |
| coreutils | `realpath` | works | realpath (qiangli/coreutils) <ver> |
| coreutils | `renice` | works | renice (qiangli/coreutils) <ver> |
| coreutils | `rm` | works | rm (qiangli/coreutils) <ver> |
| coreutils | `rmdir` | works | rmdir (qiangli/coreutils) <ver> |
| coreutils | `sed` | works | sed (qiangli/coreutils) <ver> |
| coreutils | `seq` | works | seq (qiangli/coreutils) <ver> |
| coreutils | `sha1sum` | works | sha1sum (qiangli/coreutils) <ver> |
| coreutils | `sha224sum` | works | sha224sum (qiangli/coreutils) <ver> |
| coreutils | `sha256sum` | works | sha256sum (qiangli/coreutils) <ver> |
| coreutils | `sha384sum` | works | sha384sum (qiangli/coreutils) <ver> |
| coreutils | `sha512sum` | works | sha512sum (qiangli/coreutils) <ver> |
| coreutils | `shred` | works | shred (qiangli/coreutils) <ver> |
| coreutils | `shuf` | works | shuf (qiangli/coreutils) <ver> |
| coreutils | `sleep` | works | sleep (qiangli/coreutils) <ver> |
| coreutils | `sntp` | works | sntp (qiangli/coreutils) <ver> |
| coreutils | `sort` | works | sort (qiangli/coreutils) <ver> |
| coreutils | `split` | works | split (qiangli/coreutils) <ver> |
| coreutils | `stat` | works | stat (qiangli/coreutils) <ver> |
| coreutils | `stdbuf` | works | stdbuf (qiangli/coreutils) <ver> |
| coreutils | `strings` | works | strings (qiangli/coreutils) <ver> |
| coreutils | `strip` | not usable offline | bin-managed external: would download - strip: strip <ver> is not provi |
| coreutils | `stty` | works | stty (qiangli/coreutils) <ver> |
| coreutils | `sum` | works | sum (qiangli/coreutils) <ver> |
| coreutils | `sync` | works | sync (qiangli/coreutils) <ver> |
| coreutils | `tabs` | works | tabs (qiangli/coreutils) <ver> |
| coreutils | `tac` | works | tac (qiangli/coreutils) <ver> |
| coreutils | `tail` | works | tail (qiangli/coreutils) <ver> |
| coreutils | `talk` | works | talk (qiangli/coreutils) <ver> |
| coreutils | `tar` | works | tar (qiangli/coreutils) <ver> |
| coreutils | `tee` | works | tee (qiangli/coreutils) <ver> |
| coreutils | `time` | present | runs in-process; --version/--help rc=2: time: unknown option "--help" |
| coreutils | `timeout` | works | timeout (qiangli/coreutils) <ver> |
| coreutils | `touch` | works | touch (qiangli/coreutils) <ver> |
| coreutils | `tput` | works | tput (qiangli/coreutils) <ver> |
| coreutils | `tr` | works | tr (qiangli/coreutils) <ver> |
| coreutils | `tree` | works | tree (qiangli/coreutils) <ver> |
| coreutils | `truncate` | works | truncate (qiangli/coreutils) <ver> |
| coreutils | `tsort` | works | tsort (qiangli/coreutils) <ver> |
| coreutils | `tty` | works | tty (qiangli/coreutils) <ver> |
| coreutils | `tz` | works | tz (qiangli/coreutils) <ver> |
| coreutils | `uname` | works | uname (qiangli/coreutils) <ver> |
| coreutils | `unexpand` | works | unexpand (qiangli/coreutils) <ver> |
| coreutils | `uniq` | works | uniq (qiangli/coreutils) <ver> |
| coreutils | `unlink` | works | unlink (qiangli/coreutils) <ver> |
| coreutils | `uptime` | works | uptime (qiangli/coreutils) <ver> |
| coreutils | `users` | works | users (qiangli/coreutils) <ver> |
| coreutils | `uudecode` | works | uudecode (qiangli/coreutils) <ver> |
| coreutils | `uuencode` | works | uuencode (qiangli/coreutils) <ver> |
| coreutils | `vdir` | works | vdir (qiangli/coreutils) <ver> |
| coreutils | `vi` | not usable offline | bin-managed external: would download - vi: vi <ver> is not provisioned |
| coreutils | `watch` | works | watch (qiangli/coreutils) <ver> |
| coreutils | `wc` | works | wc (qiangli/coreutils) <ver> |
| coreutils | `which` | works | which (qiangli/coreutils) <ver> |
| coreutils | `who` | works | who (qiangli/coreutils) <ver> |
| coreutils | `whoami` | works | whoami (qiangli/coreutils) <ver> |
| coreutils | `why` | not usable offline | bin-managed external: would download - why: resolve witr: binmgr: fetc |
| coreutils | `write` | works | write (qiangli/coreutils) <ver> |
| coreutils | `wslpath` | works | wslpath (qiangli/coreutils) <ver> |
| coreutils | `xargs` | present | runs in-process; --version/--help rc=2: xargs: unknown option "--help" |
| coreutils | `yes` | works | yes (qiangli/coreutils) <ver> |
| coreutils | `zcat` | works | zcat (qiangli/coreutils) <ver> |
| shell | `--bashsharp examples/quickstart/enums.bsh` | works | output matches enums.expected |
| shell | `--bashsharp examples/quickstart/hello.bsh` | works | output matches hello.expected |
| shell | `--bashsharp examples/quickstart/kwargs.bsh` | works | output matches kwargs.expected |
| shell | `--posix` | works | 10 |
| shell | `--version` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| shell | `-c (arithmetic, printf)` | works | 42 |
| shell | `echo $HOME (non-tty stdout)` | stated | prints /tmp/bashy |
| shell | `network (curl)` | absent | no network tools in the image; --network=none besides |
| verbs | `account` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `acp` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `act` | not usable offline | engine / remote-by-design (by design): bashy act: adapter optional/act |
| verbs | `act-runner` | not usable offline | engine / remote-by-design (by design): bashy act-runner: adapter optio |
| verbs | `activity` | works | usage: bashy activity {status\|subscribe\|unsubscribe\|interests\|tail |
| verbs | `adapt` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `adapter` | optional (L1) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `agent` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| verbs | `agentic` | works | usage: bashy agentic [--] ACTION [ARG...] |
| verbs | `agents` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| verbs | `app` | works | app serves bashy's Apps  its surfaces in a browser at one address. |
| verbs | `approve` | works | approve is the one queue of decisions waiting for a human. |
| verbs | `ask` | not usable offline | engine / remote-by-design (by design): bashy ask: adapter yoke/ask can |
| verbs | `audit` | works | usage: bashy inspect audit {status\|tail [N]\|verify\|export\|path} |
| verbs | `autopilot` | works | Usage: bashy autopilot run --level L [--cap ATOMS] [--tree DIR] --unti |
| verbs | `awd` | works | bash builtin |
| verbs | `aws` | not usable offline | engine / remote-by-design (by design): bashy aws: adapter optional/aws |
| verbs | `az` | not usable offline | engine / remote-by-design (by design): bashy az: adapter optional/az c |
| verbs | `bootstrap` | works | bashy self fetches and caches a released bashy binary using the same |
| verbs | `bus` | works | Messages to you: bashy inbox (peek by default; --from/--search/--since |
| verbs | `capability` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `cargo` | not usable offline | engine / remote-by-design (by design): bashy cargo: adapter toolchain/ |
| verbs | `chat` | not usable offline | engine / remote-by-design (by design): bashy chat: adapter yoke/chat c |
| verbs | `check` | works | usage: bashy check [--bashsharp] [--mode bash53\|posix\|bashy] [--json |
| verbs | `claim` | works | claim stops two agents from writing the same project at the same time. |
| verbs | `clang` | not usable offline | engine / remote-by-design (by design): bashy clang: adapter toolchain/ |
| verbs | `cmake` | not usable offline | engine / remote-by-design (by design): bashy cmake: adapter toolchain/ |
| verbs | `coach` | not usable offline | engine / remote-by-design (by design): bashy coach: adapter yoke/coach |
| verbs | `command` | works | bash builtin |
| verbs | `commands` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| verbs | `conform` | works | usage: conform <command> [args] |
| verbs | `connect` | works | Usage: bashy connect [user@]host[:port] [--native] [-- <cmd> [args...] |
| verbs | `contacts` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `context` | works | usage: bashy inspect context [--json\|--plain] |
| verbs | `craft` | works | craft is the accumulated body of practical skill on this host. |
| verbs | `curl` | not usable offline | engine / remote-by-design (by design): bashy curl: adapter toolchain/c |
| verbs | `dag` | works | dag runs targets defined as headings in a markdown file (dag.md) as a |
| verbs | `define` | works | define answers "what is this word, here?" for any token. |
| verbs | `delegate` | not usable offline | engine / remote-by-design (by design): bashy delegate: adapter yoke/de |
| verbs | `desktop` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `dhnt` | works | usage: bashy dhnt COMMAND |
| verbs | `director` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `dks` | works | bashy dks  DKS cluster client (stock build; the VM provisioner is not  |
| verbs | `docker` | not usable offline | engine / remote-by-design (by design): bashy docker: adapter optional/ |
| verbs | `doctl` | not usable offline | engine / remote-by-design (by design): bashy doctl: adapter optional/d |
| verbs | `doctor` | works | usage: doctor [--json] |
| verbs | `explain` | works | usage: bashy explain go [--json\|--tsv\|--md] [ROW-ID \| REFUSAL TEXT. |
| verbs | `feed` | works | feed publishes signed markdown posts to sinks you own (git/GitHub, rcl |
| verbs | `feedback` | works | File requests and manage local defect feedback |
| verbs | `files` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `fleet` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `force-agent-shell` | works | --- |
| verbs | `foreman` | not usable offline | engine / remote-by-design (by design): bashy foreman: adapter yoke/for |
| verbs | `full` | present | runs in-process; --version/--help rc=2: bashy full: line 1: command: - |
| verbs | `gam` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `gate` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `gcloud` | not usable offline | engine / remote-by-design (by design): bashy gcloud: adapter optional/ |
| verbs | `genie` | works | usage: bashy genie [-m MODEL] [--effort LEVEL] [--yolo] [--pull] "MESS |
| verbs | `gh` | not usable offline | engine / remote-by-design (by design): bashy gh: adapter optional/gh c |
| verbs | `git` | works | bashy git is a small, self-contained git client for the typical |
| verbs | `git-scm` | not usable offline | engine / remote-by-design (by design): bashy git-scm: adapter toolchai |
| verbs | `gitea` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `glab` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `go` | not usable offline | engine / remote-by-design (by design): bashy go: adapter toolchain/go  |
| verbs | `govulncheck` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `group` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `grype` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `gws` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `handoff` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `helm` | not usable offline | engine / remote-by-design (by design): bashy helm: adapter optional/he |
| verbs | `herald` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `inbox` | works | inbox is one read-through view over the existing message board, Meet |
| verbs | `infra` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `inspect` | works | usage: bashy inspect [ASPECT] [--json\|--plain] |
| verbs | `install-agent` | works | usage: bashy install-agent <agent> [--shell PATH] [--project] [--check |
| verbs | `instance` | works | conversations (instances) on a family: list, open, retire |
| verbs | `invoke` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `issue` | works | todo tracks work as simple items (todo -> doing -> done, or blocked).  |
| verbs | `journey` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `judge` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `karmadactl` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `kb` | works | kb is agent memory as a wiki of small markdown pages (YAML frontmatter |
| verbs | `kcat` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `knowledge-transfer` | works | --- |
| verbs | `kopia` | not usable offline | engine / remote-by-design (by design): bashy kopia: adapter optional/k |
| verbs | `kubectl` | not usable offline | engine / remote-by-design (by design): bashy kubectl: adapter optional |
| verbs | `lexicon` | works | lexicon is the project's jargon, projected from the registries that al |
| verbs | `limit` | works | usage: bashy limit [--memory Q] [--pids N] [--disk Q] -- command [args |
| verbs | `linux` | works | Usage: bashy linux [--host [user@]HOST[:PORT]] <command> |
| verbs | `llm` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `login` | not usable offline | engine / remote-by-design (by design): bashy login: adapter yoke/login |
| verbs | `loom` | not usable offline | engine / remote-by-design (by design): bashy loom: adapter optional/lo |
| verbs | `m365` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `mb` | works | Messages to you: bashy inbox (peek by default; --from/--search/--since |
| verbs | `mcp` | present | runs in-process; --version/--help rc=2: usage: bashy mcp serve [--tran |
| verbs | `meet` | not usable offline | engine / remote-by-design (by design): bashy meet: adapter yoke/meet c |
| verbs | `member` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `memory` | works | usage: bashy memory {show\|note\|edit} ... |
| verbs | `messages` | works | Messages to you: bashy inbox (peek by default; --from/--search/--since |
| verbs | `mirror` | not usable offline | engine / remote-by-design (by design): bashy mirror: adapter yoke/mirr |
| verbs | `mise` | not usable offline | engine / remote-by-design (by design): bashy mise: adapter toolchain/m |
| verbs | `mod` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `model` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| verbs | `models` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| verbs | `mongosh` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `mosquitto` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `node` | not usable offline | engine / remote-by-design (by design): bashy node: adapter toolchain/n |
| verbs | `notify` | works | notify sends one subject-only notification through the existing bus. |
| verbs | `npm` | not usable offline | engine / remote-by-design (by design): bashy npm: adapter toolchain/np |
| verbs | `npx` | not usable offline | engine / remote-by-design (by design): bashy npx: adapter toolchain/np |
| verbs | `oci` | not usable offline | engine / remote-by-design (by design): bashy oci: adapter optional/pod |
| verbs | `offer` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `ollama` | works | usage: bashy ollama <command> [flags] |
| verbs | `ollama` | works | usage: bashy ollama <command> [flags] |
| verbs | `osv-scanner` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `osvscanner` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `otel` | not usable offline | engine / remote-by-design (by design): bashy otel: adapter optional/ot |
| verbs | `out` | works | out reprints the full, un-reduced bytes that an elision marker spilled |
| verbs | `outpost` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `pair` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `paired-host` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `peer` | not usable offline | engine / remote-by-design (by design): bashy peer: adapter yoke/peer c |
| verbs | `people` | works | Human principals  who the names in prose refer to |
| verbs | `person` | works | Human principals  who the names in prose refer to |
| verbs | `ping` | works | Messages to you: bashy inbox (peek by default; --from/--search/--since |
| verbs | `pip` | not usable offline | engine / remote-by-design (by design): bashy pip: adapter toolchain/pi |
| verbs | `pnpm` | not usable offline | engine / remote-by-design (by design): bashy pnpm: adapter toolchain/p |
| verbs | `podman` | not usable offline | engine / remote-by-design (by design): bashy podman: adapter optional/ |
| verbs | `posix-gate` | works | posix-gate <subcommand> |
| verbs | `profile` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `providers` | works | Usage: bashy providers [ROLE] [--json] \| providers select ROLE [--pro |
| verbs | `proxy` | works | Run a local network proxy |
| verbs | `psql` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `pwsh` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `python` | not usable offline | engine / remote-by-design (by design): bashy python: adapter toolchain |
| verbs | `rabbitmqadmin` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `rclone` | not usable offline | engine / remote-by-design (by design): bashy rclone: adapter optional/ |
| verbs | `release` | works | bashy release turns a .goreleaser.yaml into named, checksummed artifac |
| verbs | `reproduce` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `resource` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `resources` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `resume` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `rg` | not usable offline | engine / remote-by-design (by design): bashy rg: adapter optional/rg c |
| verbs | `run` | works | usage: bashy run [--capture] [--check] [--target NAME] -- command [arg |
| verbs | `rust` | not usable offline | engine / remote-by-design (by design): bashy rust: adapter toolchain/r |
| verbs | `rustc` | not usable offline | engine / remote-by-design (by design): bashy rustc: adapter toolchain/ |
| verbs | `rustup` | not usable offline | engine / remote-by-design (by design): bashy rustup: adapter toolchain |
| verbs | `sandbox` | not usable offline | engine / remote-by-design (by design): bashy sandbox: adapter optional |
| verbs | `satellite` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `schedule` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `sdlc` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `search` | works | Search local and indexed content, or search the web through registered |
| verbs | `seaweedfs` | not usable offline | engine / remote-by-design (by design): bashy seaweedfs: adapter option |
| verbs | `secret` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `secrets` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `self` | works | bashy self fetches and caches a released bashy binary using the same |
| verbs | `selftest` | works | selftest runs bashy's formal test batteries. The four suites are a pre |
| verbs | `service` | works | Service units: one YAML declaration per daemon, built-in or third part |
| verbs | `sf` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `shape` | works | Shape an app: request, verify, preview, activate and undo; promote loc |
| verbs | `share` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `skill` | works | skills lists, inspects, and probes the workplace (tier 2: agent work a |
| verbs | `skills` | works | skills lists, inspects, and probes the workplace (tier 2: agent work a |
| verbs | `slack` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `snow` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `sota` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `sphere` | not usable offline | engine / remote-by-design (by design): bashy sphere: adapter yoke/peer |
| verbs | `sprint` | works | sprint is the conductor's PLAN/HANDOFF layer  the cross-repo kanban |
| verbs | `src` | works | src maps every command to its source and guards the trees it fetches. |
| verbs | `stats` | present | runs in-process; --version/--help rc=1: Error: gotoolchain: fetch rele |
| verbs | `stripe` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `suite` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `superadmin` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `supervise` | not usable offline | engine / remote-by-design (by design): bashy supervise: adapter yoke/s |
| verbs | `supervisor` | works | --- |
| verbs | `supervisord` | works | usage: bashy supervisord [--pid1] [--until-done] [--only NAME] [--sock |
| verbs | `team` | works | Read and manage the host's chain of command |
| verbs | `tessaro` | not usable offline | engine / remote-by-design (by design): bashy tessaro: adapter yoke/tes |
| verbs | `tmpl` | works | usage: bashy tmpl render [--engine ENGINE] FILE [--data JSON\|-] [--da |
| verbs | `todo` | works | todo tracks work as simple items (todo -> doing -> done, or blocked).  |
| verbs | `tofu` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `token` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `tokens` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `tool` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| verbs | `tools` | works | bashy, GNU Bash <ver> compatible, version <ver>(1)-bashy-<ver> (<sha>) |
| verbs | `transcribe` | works | Usage: bashy transcribe [options] <file-or-url> |
| verbs | `transpile` | works | Transpile Bash# or Go source into Go. |
| verbs | `twilio` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `ui` | works | Render a bashy tool for a person. |
| verbs | `upgrade` | works | bashy self fetches and caches a released bashy binary using the same |
| verbs | `uv` | not usable offline | engine / remote-by-design (by design): bashy uv: adapter toolchain/uv  |
| verbs | `valkey-cli` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `verify` | works | selftest runs bashy's formal test batteries. The four suites are a pre |
| verbs | `vuln` | works | usage: vuln [--self] [--json] [PATH...] |
| verbs | `weave` | optional (L2) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `web` | not usable offline | engine / remote-by-design (by design): bashy web: adapter yoke/web can |
| verbs | `whois` | works | Resolve a name to a principal and say how to reach it. |
| verbs | `yarn` | not usable offline | engine / remote-by-design (by design): bashy yarn: adapter toolchain/y |
| verbs | `ycode` | works | bashy ycode [-m MODEL] [--effort LEVEL] [--yolo] [--pull] [--session I |
| verbs | `zig` | optional (L3) | built on demand; not in the offline core (command-tiers.yaml) |
| verbs | `zot` | not usable offline | engine / remote-by-design (by design): bashy zot: adapter optional/zot |
<!-- airgap-table:end -->
