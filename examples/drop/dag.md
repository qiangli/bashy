---
name: drop
description: build, test, register and serve drop, the LAN file transfer command (one Bash# file over a small Go server)
type: dag
default: test
---

# drop: LAN file transfer

`drop.bsh` is the skill an agent reads (its `~~~skill` fence) and the
program bashy runs (a cached build of `./server`). Run from anywhere by
naming the folder: `bashy dag examples/drop <target>`.

## Tasks

### test
The server's tests: the code guard and lockout, the upload/download round trip, names
that try to leave the folder, the size cap, no overwrite, the cross-site
refusal and the send/get/list verbs against a live server.
Env: BASHY_HINTS=off, BASHY_TELEMETRY_QUIET=1
Effects: read, write, exec, net

```bash
set -e
"$BASHY" --bashsharp ./drop.bsh test
echo "test: ok"
```

### register
Register `drop.bsh` as the command `drop` and its executable skill.
Requires: test
Env: BASHY_HINTS=off, BASHY_TELEMETRY_QUIET=1
Effects: read, write, exec

```bash
set -e
BASHY_BIN="${BASHY_BIN:-bashy}" bash register.sh
```

### serve
Share `~/Drop` on the LAN in the foreground. Ctrl-C stops it.
Effects: read, write, exec, net

```bash
"$BASHY" --bashsharp ./drop.bsh serve
```
