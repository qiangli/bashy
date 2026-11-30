---
id: f4d17319a2ad
kind: bug
title: A failed first fetch of bashy's release source leaves an empty clone that every later adapter run refuses
seq: 3367
status: todo
priority: p1
labels:
    - windows
created: 2026-11-30T19:27:33.109582Z
---

Sprint 756 A1, native Windows, fresh HOME, bashy dev build 660383e2: the first Go-backed adapter use (bashy npm via toolbox grant) fetched ~/.bashy/src/bashy and stopped partway, leaving only an empty .git. From then on every bashy node/npm/uv/npx run fails: 'src: refusing ...\.bashy\src\bashy: HEAD: reference not found', then the embedded fallback runs 'go' with no go.mod ('go: go.mod file not found'). Deleting the directory makes the next fetch succeed. Fix in yoke pkg/src Fetch: clone into a temporary directory and rename on success, or remove a checkout that has no HEAD and re-fetch. First failure cause not captured (the leftover replaced it); BASHY_ADAPTER_DEBUG=1 shows it.

Root cause found (2026-11-30 12:10 PST, same host): the first Go-backed
adapter use inside a bashy checkout seeds ~/.bashy/src/bashy from that
working checkout (here the toolbox source at 09b77cbb), and the release-pin
check then refuses it because the binary is 660383e2 ("checkout at
09b77cbbfd03, want release commit 660383e2bbc7 (remove it to re-fetch)").
Nothing removes the bad checkout, so node/npm/npx/uv stay broken in that
HOME. Classification: product robustness defect in yoke pkg/src (seed from
an unrelated checkout, no self-repair); the Sprint 756 trigger was a venue
mismatch (binary and examples from different commits), fixed in the venue by
building the candidate at the toolbox commit. Fix: never seed from a checkout
that lacks the release commit; on a pin mismatch, fetch into a temporary
directory and replace the stale one.
