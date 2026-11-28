# Evidence (Sprint 745)

Gate run on the Windows test host's Linux lane on 2026-11-28. Every target is a
standard dag target (`bashy dag -f dag.md source|build|check|test|cert|alone|mutate`).

The reference is bashy built by the `build` step from the commit in `SKILL.md`
(`metadata.reference-commit`, bashy 851b4c4f, which pins yoke 04f13f6d), driven
through the `session` launcher that step writes. The contract has 39
assertions:
- A-01 to A-06 lift the argv approvals;
- A-07 to A-32 are the needs requests, the delegate, override, revoke and
  refusals;
- A-33 to A-39 are cited go tests in the pinned yoke: escalation, the
  requester notification, the board and the sprint card.

The run is the sandbox e2e of the needs-you loop. Fake callers: the human
(`tester`), another person (`mallory`), a sprint manager, the delegate and an
undesignated agent, in a fresh HOME.

| Target | Result | Wall |
|---|---|---|
| `source`, `build` | containing repository, build ok | about 30 s |
| `check` | `conform spec check` clean; the repository index check fails for every surface, the same at baseline (bashy todo 7dd90046) | <1 s |
| `test` | A-01 to A-39, 39 of 39 PASS (`test.log`) | about 40 s |
| `cert` | PASS, 3 runs, none noisy (`hitl-cert.json`, contract sha256 `137ca157…` = this CONTRACT.md) | 210 s |
| `alone` | lone copy outside the checkout: clone at the pinned commit, build, test, 39 of 39 PASS (`alone-gate.log`) | 66 s |
| `mutate` | strength 132/132: every output, key and exit mutant killed (`hitl-mutate.log`, `hitl-mutate-shard0-of-8.log`) | see below |

## How mutate ran

A serial run, as Sprint 744 ran it, was projected at about 50 minutes: every
mutant reruns the whole contract, one mutant after another. It was stopped,
and `judge.sh mutate` now runs conform's shards in parallel, each with its own
scratch directory and fresh HOME. Two runs make up the result:

1. **8 shards in parallel**, 1481 s. Shards 1 to 7 killed 115 of 115. Shard 0
   did not run: the first judge loop numbered shards from 1, so it asked for
   shard 8 of 8, which conform refuses (`hitl-mutate.log`). The loop now
   numbers from 0.
2. **Shard 0 of 8.** conform puts mutant `i` in shard `i % shards`, so shard 0
   of 8 is exactly shards {0, 8, …, 56} of 64. Those eight ran in parallel in
   381 s and killed 17 of 17 (`hitl-mutate-shard0-of-8.log`).

Even in parallel, a shard costs about one contract run per mutant plus its own
baseline run, and the seven cited go tests dominate each run. Making mutate
fast for every surface (stop a mutant at its first killing assertion; run in
parallel by default) is conform todo 1fe89580.

Lane paths in the logs are written as `$LANE`.
