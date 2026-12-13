---
name: dispatch
type: dag
default: build
---

# [markedo-org/dispatch](https://github.com/markedo-org/dispatch/tree/880da86f5ef9edc9ed4c1b58d65eacff40527c35)

Copy this file to the pinned checkout root.

## Tasks

### build
Go binary
Timeout: 5m

```bash
GOWORK=off go build -o dispatch ./cmd/dispatch
```

### run
Requires: build

```bash
./dispatch --help
```
