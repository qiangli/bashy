---
id: e4d40017ac69
kind: bug
title: On Windows, bashy timeout cannot start an extensionless script launcher found on PATH
seq: 3364
status: todo
priority: p2
labels:
    - windows
created: 2026-11-30T18:54:16.849728Z
---

Sprint 756 A1 (native Windows, bashy 660383e2): 'timeout 600 toolbox find ...' fails with: timeout: failed to run command toolbox: executable file not found in %PATH%; 'toolbox find' without timeout works because the shell itself runs the launcher through bashy. Same class as the registered-command fix W3 (0bc6e2c2) did in the toolbox: the coreutils timeout execs argv directly. Core lives in frozen coreutils/yoke: needs a decision on where script launchers are resolved for exec-ing utilities (timeout, env, xargs, nice).
