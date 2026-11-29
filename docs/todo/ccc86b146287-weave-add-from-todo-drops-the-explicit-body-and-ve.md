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
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
---

Found in sprint 743: weave add --from-todo ID --body B --verify V created a run whose body was the todo note and with no verify command. Fix: explicit flags override the seeded values, or refuse the combination.
