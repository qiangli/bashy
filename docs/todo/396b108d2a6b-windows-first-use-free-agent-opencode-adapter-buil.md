---
id: 396b108d2a6b
kind: bug
title: 'Windows first-use free agent: opencode adapter build fails (grpc-gateway/v2 ''no required module provides package''), pre-existing'
seq: 3394
status: todo
priority: p1
labels:
    - windows
created: 2026-12-03T21:47:54.518135Z
---

On a fresh Windows profile with a clean PATH, `bashy opencode -- run --model opencode/big-pickle ...` (the free agent, first use) fails while building the opencode adapter:

    ...\go\pkg\mod\go.opentelemetry.io\proto\otlp@v1.11.0\collector\metrics\v1\metrics_service.pb.gw.go:16:2:
    no required module provides package github.com/grpc-ecosystem/grpc-gateway/v2/runtime; to add it: go get ...
    no required module provides package github.com/grpc-ecosystem/grpc-gateway/v2/utilities
    Error: exit status 1

Evidence (Sprint 779 rc.47 QA, gate host Windows, 2026-12-03):
- rc.47-dev clean PATH: 3 isolated runs in a row (nothing else on the host, fresh scratch profile and module cache each) all FAIL with the error above. One earlier run failed with `rename C:\...: Access is denied`, concurrent with Linux QA.
- With a Defender exclusion on the scratch profile, the failure is identical: not AV locking.
- Control: the promoted v1.0.0-rc.45 bytes, same venue, same check, fail identically. So this is pre-existing and not caused by rc.46/47 code; the passes earlier the same day (rc.46-dev both modes; one rc.47 rerun) point to a time- or resolution-dependent input.
- asis mode (the host's older bashy first on PATH) passed for rc.47.
- bashy's optional/go.mod does require grpc-gateway/v2 v2.30.0, so the failing build resolves modules through another module graph (likely a generated per-adapter module or a go.mod read from a different source).

To do: find which module the first-use adapter build compiles and why grpc-gateway is missing from it on Windows (compare with the Linux/macOS first-use path, which passes); then make the adapter build hermetic (pinned go.sum, -mod=readonly with a complete graph) and add a Windows first-use regression to the release QA.
