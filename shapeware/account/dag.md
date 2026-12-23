---
name: account
type: dag
default: test
description: Check the account surface registered-command rule (masking on --account paths and closed raw paths in agent sessions).
---

## Tasks

### test
Run against the candidate with isolated local stores and fake canary values.
Effects: read, write
Band: none

```bash
set -eu
cd "$(git rev-parse --show-toplevel)"
GOWORK=off go test -count=1 -v ./shapeware/account
```
