---
id: ccc86b146287
kind: bug
title: weave add --from-todo drops the explicit --body and --verify
seq: 3351
status: todo
priority: p2
labels:
    - weave
created: 2026-11-28T19:33:05.648971Z
sprint: 748
sprint_id: 2fb86f01-d726-51d7-b8ad-2c941bb03465
sprint_title: 'bashy: tooling fixes found in ClassGo sprint 743 (conform shards, weave, todo)'
---

Found in sprint 743: weave add --from-todo ID --body B --verify V created a run whose body was the todo note and with no verify command. Fix: explicit flags override the seeded values, or refuse the combination.
