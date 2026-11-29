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
sprint: 748
sprint_id: 2fb86f01-d726-51d7-b8ad-2c941bb03465
sprint_title: 'bashy: tooling fixes found in ClassGo sprint 743 (conform shards, weave, todo)'
---

Found in ClassGo sprint 743: bashy's embedded conform (0.1.1) rejects --shards/--shard, while umbrella conform main supports them (cli/mutate_test.go). Lifted surfaces' dag.md mutate targets therefore run one process (40+ min) unless a standalone CONFORM build is passed. Fix: bump the conform bashy embeds; verify 'bashy conform mutate --help' lists --shards and a surface mutate with SHARDS=4 runs 4 shards without CONFORM.
