---
name: artisan
description: Build and test the artisan starter
type: dag
default: test
---

## Tasks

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
