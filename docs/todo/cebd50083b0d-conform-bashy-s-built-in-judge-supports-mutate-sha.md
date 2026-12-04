---
id: cebd50083b0d
kind: bug
title: 'conform: bashy''s built-in judge supports mutate --shards'
seq: 3349
status: done
priority: p1
labels:
    - conform
    - shapeware
created: 2026-11-28T19:33:04.993714Z
assignee: codex-s757-manager
sprint: 757
sprint_id: 3b19c509-5667-5d5b-9128-8d5b5683cc72
sprint_title: bashy dogfood fixes and one shaping workflow (consolidates 748, 751, 753, 755)
closed: 2026-12-04T05:01:31.356299Z
closed_by: codex-s757-manager
---

Found in ClassGo sprint 743: bashy's embedded conform (0.1.1) rejects --shards/--shard, while umbrella conform main supports them (cli/mutate_test.go). Lifted surfaces' dag.md mutate targets therefore run one process (40+ min) unless a standalone CONFORM build is passed. Fix: bump the conform bashy embeds; verify 'bashy conform mutate --help' lists --shards and a surface mutate with SHARDS=4 runs 4 shards without CONFORM.

## Sprint 757 outcome

The approved Linux gate passed against ClassGo 7d511458 and Bashy fc41bd19 with embedded Conform f6d4b9a0261e. With CONFORM unset, the four shell-frame DAG shards killed 79, 79, 78, and 78 mutants. All 314 kills were distinct. The managed grade for bashy#17 passed and the story was accepted as verification of the published Conform bump.
