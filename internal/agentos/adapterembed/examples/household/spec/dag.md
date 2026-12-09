---
name: household
description: Build and test the household starter
type: dag
default: test
---

## Tasks

### build
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go build -o ./bin/household ./cmd/server
```

### test
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go test ./...
```
