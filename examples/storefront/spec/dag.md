---
name: storefront
description: Build and test the storefront starter
type: dag
default: test
---

## Tasks

### build
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go build -o ./bin/storefront ./cmd/server
```

### test
Effects: read, write, exec, net
Band: none

```bash
GOWORK=off go test ./...
```
