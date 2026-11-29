---
id: 9c5f2bb8341b
kind: feature
title: 'Lift a core-contract shapeware surface: the minimal command set on linux, darwin and windows'
seq: 3361
status: todo
priority: p3
labels:
    - core
    - shapeware
reporter: claude-opus5.5
created: 2026-11-29T09:23:06.358401Z
---

Moved out of Sprint 749 M1 by the owner, 2026-11-29: not in the MVP (the 749 card's acceptance does not ask for it). Lift a new shapeware surface bashy/shapeware/core-contract asserting the agent-facing minimal set behaves the same on linux, darwin and windows: bash builtins, the POSIX names (six provider-backed per D5), Bash# fences, commands add/show/set/remove, model/tool/agent, help and --version. Gates: test, cert, mutate, alone. Needs its own gate 1.

Prep: Sprint 749 M1 review packet (claude-sonnet5, 2026-11-29), section 4, kept in the umbrella scratch folder as s749-m1-gate1-review-packet.md; copy it into this item before it is lost.

Open choices for gate 1, with the review's leaning:
1. Which help: assert the front-door `bashy help ...` only; the bash builtin help is out of scope (note it).
2. Cross-OS venue: native runs (Linux lane, native Windows on the Windows test host, macOS on a Mac gate host, never the dev box) per the Windows-first parity rule. The owner must confirm which lanes exist; this is the first surface that runs, not just cross-builds, on three OSes.
3. Fence scope: the core engine fences only (bash, sh, bashpp); per-language fences need external toolchains outside the core's allowed dependencies.
4. The six install-on-first-use POSIX names (ar nm strip ex vi ctags): no new JSON field (D4); the test setup installs them and asserts post-install state.
5. Folder: a separate surface, not a feature inside command-kinds (running behaviour vs registry introspection).

Start after Sprint 749 lands M1 (the five core verbs).
