---
id: a0c619454bcb
kind: bug
title: 'TestSiblingPinsAgree is red at head: genie replace line lost v0.0.0, pinned ycode requires an older yoke'
seq: 3395
status: done
priority: p1
labels:
    - release
created: 2026-12-07T01:10:42.427659Z
closed: 2026-12-07T05:45:39.914282Z
---

Root cause (found 2026-12-06 while bumping yoke a44dcbff): (1) since 1cd5ace5 the root go.mod line reads 'replace .../ycode/examples/genie => ...' without the 'v0.0.0' the test matches, so genieVersion is empty; d0dddee0 had restored that form once before. (2) bashy pins ycode 6d690def, whose go.mod requires yoke ac5fa842, older than bashy's yoke pin; the test then refuses. Classification: pin-format regression plus an incomplete cascade, not a product defect. Fix: bump yoke to head in ycode and outpost (bashy mod sync), push, then bump ycode, genie (with the v0.0.0 form) and outpost in every bashy module; go test . -run TestSiblingPinsAgree.
