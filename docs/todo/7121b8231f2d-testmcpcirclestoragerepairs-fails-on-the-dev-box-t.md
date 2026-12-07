---
id: 7121b8231f2d
kind: bug
title: 'TestMCPCircleStorageRepairs fails on the dev box: the credential check opens the real vault and finds no token bug p2'
seq: 3456
status: todo
priority: p2
created: 2026-12-07T20:33:32.471719Z
---

Seen 2026-12-07 on the dev box while verifying the owner-only command gate (Sprint 801 T2). go test ./internal/agentos -run TestMCPCircleStorageRepairs fails at mcp_circle_storage_test.go:112 with: [hub-storage-unreachable] credential check failed: cannot open the outpost vault for github-circle-fixture.example: no cloudbox token. It fails the same way on main without the T2 change and at this morning's commit 3976e39f built with its own pinned dependencies (GOWORK=off), so it predates all of 2026-12-07's merges. Not root-caused. Two readings to separate: the test reaches a real vault lookup that a fixture should answer (a test defect: it passes only where a token happens to be configured), or an earlier change made the repair path open the vault before the fixture can answer (a product change). Check the venue first: does it pass on the gate host, and with BASHY_SECRETS_TOKEN set to a fixture value. A pre-existing failure is tracked here, not repaired in passing.
