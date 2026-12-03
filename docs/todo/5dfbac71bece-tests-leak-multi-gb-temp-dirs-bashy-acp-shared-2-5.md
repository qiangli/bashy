---
id: 5dfbac71bece
kind: bug
title: 'Tests leak multi-GB temp dirs: bashy-acp-shared-* (2.5 GB/run) and workflow-* (~290 MB/run)'
seq: 3382
status: todo
priority: p2
labels:
    - test
    - disk
created: 2026-12-03T03:36:20.382115Z
---

Root cause (found 2026-12-02 while the dev box sat at 98%): internal/agentos/acp_frontdoor_test.go:150 creates bashy-acp-shared-* via os.MkdirTemp and deliberately leaves it 'for the OS to reap' (macOS reaps $TMPDIR only after ~3 days unaccessed): 14 dirs = 33 GB. examples/workflow/workflow_test.go:62 leaves workflow-* (bashy build) per run: 58 dirs = 17 GB. Fix: remove the shared dir in the package TestMain after m.Run (the sync.Once warm-up stays), and t.Cleanup/RemoveAll in workflow_test. Verify: run each test twice; no new dirs remain in $TMPDIR.
