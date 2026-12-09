---
name: club
description: Build and test the club starter
type: dag
default: test
---

## Tasks

### build
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go build -o ./bin/club ./cmd/server
```

### test
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go test ./...
```
