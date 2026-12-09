---
name: professional
description: Build and test the professional starter
type: dag
default: test
---

## Tasks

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
