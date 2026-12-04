---
id: ccc86b146287
kind: bug
title: weave add --from-todo drops the explicit --body and --verify
seq: 3351
status: done
priority: p1
labels:
    - weave
created: 2026-11-28T19:33:05.648971Z
assignee: codex-s757-manager
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
closed: 2026-12-04T06:51:55.131855Z
closed_by: codex-s757-manager
---

Found in sprint 743: weave add --from-todo ID --body B --verify V created a run whose body was the todo note and with no verify command. Fix: explicit flags override the seeded values, or refuse the combination.

## Sprint 757 outcome

Accepted at Yoke 8caad09acd240f41398b94b28576cc942fc2ee4c, published through umbrella ce20e43bf. The approved Linux gate exercised absent, explicitly empty, and nonempty `--body`, plus explicit `--verify` with linked references.

Shared Yoke gate evidence SHA-256 `446a16a9b8ef1c5c5130b7f9512174ac137ef24f0f1367d367d25682c24b177d`.
