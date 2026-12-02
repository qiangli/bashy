---
id: 66d9336a3758
kind: test
title: 'TestAgenticExampleCancellation: the 250 ms deadline includes interpreter setup and fails under load'
seq: 3372
status: todo
priority: p2
labels:
    - test
created: 2026-12-02T14:32:54.470069Z
---

Found by the rc.43 gate: tools/agentic-example TestAgenticExampleCancellation
failed in the full `dag test` run on the gate host (official image) with
`calls=0 stderr="example-summary-test-13: context deadline exceeded"`; 20/20
green in isolation in the same lane and image.

Cause (test): the 250 ms context deadline starts before runExample sets up the
interpreter, so under the full run's load (internal/agentos ran 481 s in
parallel) the deadline expires before the provider call (calls=0), and the
assertion `f.calls == 1` fails. The product behavior (cancellation reaches the
provider) is not what failed.

Fix in the test: start the deadline when the provider is called (the fixture
runner blocks until the context is done), or assert on cancellation without
depending on setup time. Then it measures cancellation, not machine load.
