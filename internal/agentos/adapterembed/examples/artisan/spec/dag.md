---
name: artisan
description: Lifecycle of the artisan starter. Run from the starter's folder with bashy dag -f spec/dag.md STEP.
type: dag
default: test
---

## Tasks

### source
This folder is the source: `bashy artisan source DIR` copies the starter to DIR.
Effects: read
Band: none

```bash
test -f cmd/server/main.go && echo "source: $(pwd -P)"
```

### build
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go build -o ./bin/artisan ./cmd/server
```

### test
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go test ./...
```

### install
Register this folder as the shaped app `artisan` in the bashy console.
Effects: read, write, exec
Band: none

```bash
bashy app add artisan --type shaped --source "$(pwd -P)" --label Artisan
```

### run
Run a standalone server; the owner signs in with ARTISAN_PASSCODE.
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go run ./cmd/server -addr "${ADDR:-127.0.0.1:8091}"
```
