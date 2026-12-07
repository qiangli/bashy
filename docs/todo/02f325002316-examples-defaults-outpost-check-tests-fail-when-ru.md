---
id: 02f325002316
kind: test
title: examples/defaults outpost-check tests fail when run inside an agent session
seq: 3403
status: todo
priority: p3
labels:
    - test
reporter: claude
created: 2026-12-07T06:46:30.51258Z
---

Seen 2026-12-06. TestOutpostCheckStaleHostRecord and TestOutpostCheckServiceOfAnotherUser (examples/defaults/outpost_check_test.go) fail with 'bad output: invalid character b' when go test runs inside an agent session: the bashy under test prints the line 'bashy: this claude session is ... read with bashy inbox' and the test parses combined output as JSON. Venue check: the same tests pass at the same commit with a clean environment (env -i HOME PATH). Cause class: test defect (the test does not isolate the agent-session environment, or reads stderr with stdout). Fix in the test, not the product: parse stdout only, or clear the agent markers in the child environment.
