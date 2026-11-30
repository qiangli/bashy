---
id: d59082b0f776
kind: bug
title: toolbox records the licence file name instead of the SPDX id
seq: 3365
status: todo
priority: p3
labels:
    - toolbox
created: 2026-11-30T18:54:17.060597Z
---

Sprint 756 A1: toolbox find reports licence MIT for makenotion/notion-mcp-server, but toolbox add records licence LICENSE (ripgrep: COPYING). The record and the grant approval should carry the SPDX id GitHub reports (repos API license.spdx_id), or the detected id from the licence file, falling back to the file name only when unknown.
