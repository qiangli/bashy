---
id: 2923fab0d16d
kind: bug
title: 'bashy src: move a pristine release checkout (no local commits, clean) to a non-descendant release instead of refusing'
seq: 3393
status: todo
priority: p1
labels:
    - release
created: 2026-12-03T20:29:58.772437Z
---

`bashy src` refuses to move a source checkout that has no local commits when the target release is not a descendant of the checkout's commit ("refusing upgrade: X is not a descendant of Y (would clobber history)"). For a pristine release checkout (HEAD exactly a published release commit, clean tree, no commits beyond it), moving to the new release clobbers nothing, so it should move and log it; refuse only when local commits or changes exist (the guard's real purpose).

Evidence (Sprint 779, release train 2, 2026-12-03): rc.45 was tagged on a release-branch notes commit (d638da3e) that never reached main. rc.46-dev (38523acd) descended from main, so the Linux upgrade QA lane failed for rc.45 -> rc.46-dev ("source checkout at d638da3e, installed release at 38523acd"); every rc.45 install would have kept its rc.45 source checkout, with adapters and default commands lagging the binary. The release fix was process-side: merge the rc.45 line into main and ship the same code as rc.47 (umbrella story f4d42050). This todo is the product-side hardening, so that a lineage slip in the release process cannot strand user checkouts again.

Accept: unit test, where a clean checkout at release A moves to a non-descendant release B (logged), and a checkout with a local commit or a dirty tree is still refused with the same message; the upgrade QA lane covers a non-descendant pair.
