---
id: 01a2531b-da27-7680-bac7-8d82bf27972f
seq: 36
form: page
type: lesson
title: 'A delegated agent tool says not signed in while its own check passes: rerun the check with the home moved to the worker home'
description: When bashy delegate or install-agent --sign-in reports a tool as signed out but the tool's own check passes in your shell. Applies to any tool given a per-worker home.
status: candidate
source:
    tool: claude-fable5.2
created: "2026-12-08T00:44:23Z"
---

bashy runs a delegated tool in its own worker home (under the bashy home, workers/TOOL/config) and copies only an allowlist of sign-in files into it. If the tool keeps its sign-in somewhere the allowlist does not name, every delegated call runs signed out while the same check passes in the person's home. To reproduce, run the tool's declared check (the tool asset's cli.launch.auth check_exec) with HOME and the tool's config variable pointed at the worker home; if it fails there and passes normally, the cause is the seed list in yoke pkg/fleet/workers.go (workerLoginFiles), not the sign-in. Found 2026-12-07 with agy, whose sign-in file sits one directory down; fixed in yoke f5bfbb00. Related trap: an exam or measurement must treat an agent that cannot start as a fault of the run, never as failed answers.
