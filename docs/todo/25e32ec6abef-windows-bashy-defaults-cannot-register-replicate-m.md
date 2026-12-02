---
id: 25e32ec6abef
kind: bug
title: 'windows: bashy-defaults cannot register replicate-media (tool add gets a /c/... path) — rc.43'
seq: 3370
status: todo
priority: p1
labels:
    - windows
    - release
created: 2026-12-01T21:33:15.476225Z
---

Found by rc.42 QA on published bytes (Windows, documented install.ps1 from an
empty profile). The install succeeds, but the defaults step ends
`defaults: not applied (exit status 1)` after registering every default command:

    bashy tool: open /c/Users/<user>/.bashy/src/bashy/examples/api-rods/replicate.yaml:
    The system cannot find the path specified.

Cause (product): examples/defaults/bashy-defaults.bsh (replicate-media block,
`tool_path="$src/examples/api-rods/replicate.yaml"`) passes the shell's
POSIX-style `/c/...` path to the child `bashy.exe tool add`, which opens it as a
native Windows path. Same file, native `C:/...` path: rc 0; POSIX-style: rc 1.
Present since f0fab4ac (2026-11-12); rc.41 shipped the same code.

Fix where the cause lives: either `bashy tool add` (and other path-taking verbs)
accept the shell's own path spelling on Windows, or the script converts the path
before handing it to a native child (`cygpath -m` equivalent). Prefer the verb:
every agent-written script hits the same seam. Regression test on Windows:
defaults apply from an empty profile registers replicate-media.

Recorded as a known limitation in the rc.42 release notes; target rc.43.
