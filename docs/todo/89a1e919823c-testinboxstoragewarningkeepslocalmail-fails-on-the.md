---
id: 89a1e919823c
kind: bug
title: TestInboxStorageWarningKeepsLocalMail fails on the dev box
seq: 3443
status: todo
priority: p2
created: 2026-12-07T13:40:55.345242Z
---

Seen 2026-12-07 in internal/agentos, with and without the changes of Sprint 809 story 13 in bashy and yoke (both reverted for the check), and with BASHY_AGENT unset: the test expects a hub-storage-unreachable warning on stderr and gets a 'session ...: synced as of ...' line. Root cause not investigated; venue was the dev box inside an agent session with real circle stores configured, so the environment is the first suspect.
