---
id: fd1384e7e94e
kind: bug
title: dist.py leaves its tmp/dist-* working directory in the shared build cache on every run (filled the gate host disk)
seq: 3373
status: todo
priority: p1
labels:
    - release
    - build
created: 2026-12-02T16:11:31.100053Z
---

Found by the rc.43 release (2026-12-02): the gate host's Linux lane disk reached
100% (1007 GB, 0 available) and both the dist warm-up and the measured dist
failed with `OSError: [Errno 28] No space left on device` under
/var/cache/bashy-build/tmp.

Root cause: `scripts/dist.py` creates a working directory
`/var/cache/bashy-build/tmp/dist-XXXXXXXX` (in the shared bashy-build-cache
volume) per run and does not remove it when the run ends or fails. 26 such
directories (about 1.6 GB each, 43 GB with other tmp entries) had accumulated
since 2026-11-20, alongside other agents' build output. Removed by hand for
rc.43 (conductor go): nothing had them open, no container was running.

Fix (separate C-style commit after rc.43, not in the release): dist.py removes
its temp directory on every exit path (success, budget TimeoutError, error,
signal), e.g. TemporaryDirectory/try-finally plus a signal-safe cleanup; a test
that a failed dist (forced budget exhaustion) leaves no tmp/dist-* behind.

Sprint 850 (ID.3) ported dist.py to Go without changing behaviour, so the leak
now lives in `NewDist`/`drive` in `tools/release/dist.go` (`os.MkdirTemp(GOTMPDIR,
"dist-")`); the fix and its test belong there.
