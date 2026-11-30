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
