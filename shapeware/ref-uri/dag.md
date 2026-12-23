---
name: ref-uri
type: dag
default: test
description: Check record links and data-only opening.
---

## Tasks

### test
Run against the candidate with isolated local records.
Effects: read, write, exec, net, cred
Band: none

```bash
set -eu
cd "$(git rev-parse --show-toplevel)"
GOWORK=off go test -count=1 -v ./shapeware/ref-uri
```
