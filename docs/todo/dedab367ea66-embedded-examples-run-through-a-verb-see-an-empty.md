---
id: dedab367ea66
kind: bug
title: embedded examples run through a verb see an empty $BASH (outpost check)
seq: 3371
status: todo
priority: p2
labels:
    - bashsharp
created: 2026-12-02T14:11:15.574745Z
---

Found by the rc.43 gate (examples/defaults TestOutpostCheckShadowingCopy red in
the official build image). When bashy runs an embedded example through a verb
(`bashy outpost check`), the script sees an empty `$BASH`; a direct
`bashy -c 'echo $BASH'` prints the binary path. Traced with SHELLOPTS=xtrace in
check_path(): `self=''` on the gate host natively and in the image.

Effect: scripts that locate the running bashy through `$BASH` (outpost-check's
installed-pair lookup) fall back or, where `/bashy` exists (the bashy images),
pick the wrong copy. rc.43 guards outpost-check against the empty value; the
cause is in the verb dispatch of embedded examples.

Fix where it lives: the in-process (or child) interpreter that runs a verb's
embedded .bsh sets BASH to the running executable like a normal start. Test:
a verb-run embedded example prints a non-empty $BASH equal to os.Executable().
