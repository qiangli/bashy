---
name: professional
description: Lifecycle of the professional starter. Run from the starter's folder with bashy dag -f spec/dag.md STEP.
type: dag
default: test
---

## Tasks

### source
This folder is the source: `bashy professional source DIR` copies the starter to DIR.
Effects: read
Band: none

```bash
test -f cmd/server/main.go && echo "source: $(pwd -P)"
```

### build
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go build -o ./bin/professional ./cmd/server
```

### test
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go test ./...
```

### install
Register this folder as the shaped app `professional` in the bashy console.
Effects: read, write, exec
Band: none

```bash
bashy app add professional --type shaped --source "$(pwd -P)" --label Professional
```

### run
Run a standalone server; the owner signs in with PRO_PASSCODE.
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go run ./cmd/server -addr "${ADDR:-127.0.0.1:8092}"
```
