---
id: cebd50083b0d
kind: bug
title: 'conform: bashy''s built-in judge supports mutate --shards'
seq: 3349
status: todo
priority: p1
labels:
    - conform
    - shapeware
created: 2026-11-28T19:33:04.993714Z
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
---

Found in ClassGo sprint 743: bashy's embedded conform (0.1.1) rejects --shards/--shard, while umbrella conform main supports them (cli/mutate_test.go). Lifted surfaces' dag.md mutate targets therefore run one process (40+ min) unless a standalone CONFORM build is passed. Fix: bump the conform bashy embeds; verify 'bashy conform mutate --help' lists --shards and a surface mutate with SHARDS=4 runs 4 shards without CONFORM.
