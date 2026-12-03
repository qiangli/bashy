---
id: 5ad9a1a035c6
kind: feature
title: 'S6 tray: Chat with steward menu item'
seq: 3376
status: done
priority: p1
labels:
    - tray
created: 2026-12-03T01:19:22.157228Z
weave: 3
assignee: codex-gpt6.2-sol
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T01:25:09.854949Z
resolution: fixed
closed_by: codex-gpt6.2-sol-c
---

Add a built-in item 'Chat with steward' under Apps in tray.run (examples/tray/main.go). Click opens http://127.0.0.1:8637/?room=steward in the tray's own window via t.open(url,title) (focuses an open window). Address from BASHY_MEET_ADDR (host:port, default 127.0.0.1:8637, the meet service unit port), validated like adminURL/appAddr. Enabled only while meet answers (adminAlive poll, same gating as Apps; touch the native menu only on change - Windows rule in code). Unit test the URL builder + env override in main_test.go. Use ?room=steward now; a later story switches it to the role-keyed private chat once S7 lands - keep the query a single constant. Spec: docs/plan-always-on-steward.md (umbrella).

Worker rules (manager, sprint 776):
- Scope: bashy examples/tray only. No meet or yoke changes.
- Tests: only `cd examples/tray && go test ./...` (small module). No full bashy build or repo-wide test run on this host.
- Commit trailers: Sprint: #776 / Story: #<this story's seq> / Story-ID: 5ad9a1a035c6 / Agent: <your binding>. Push your branch yourself.
- Submit with: what changed, the test output, and a screenshot or menu text if you can run the tray (optional).
