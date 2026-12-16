# Launch attribution gate (Sprint 913)

On 2026-12-16 the Linux gate ran the surface build and test targets on
bashy 302cbebd with the implementation changes in cd10192a and pinned
yoke 5a3bbe0c. All 22 assertions passed. The agent identity and unread
hint tests, message board adapter package, bus and principal suites passed.

With the same contract on bashy 80015c8 rebuilt for Linux, 11 passed.
A-01 and A-28 refused legitimate callers. A-14 and A-15 gave the wrong
harness and recovery. A-18 failed to post as the person. A-19 ignored
the switch. A-31 and A-32 admitted detached callers. A-29, A-33 and A-34
failed because that revision's dependency lacks the cited tests. The
direct terminal probes A-25 and A-26 passed on both revisions.

The certification and mutation files below belong to the earlier contract.

# Evidence (Sprint 744 N4)

Gate run on the Windows test host's Linux lane, 2026-11-28, through the
standard dag targets (`bashy dag -f dag.md source|build|check|test|cert|mutate|alone`).
The reference is bashy built by the `build` step from the commit in
`SKILL.md` (`metadata.reference-commit`), driven through the `session`
launcher that step writes; the cert report's digest is the launcher's.
Contract: A-01 to A-24 (no A-11): A-01 to A-09 and A-12 to A-13 the named
sessions, their claim and their mail; A-14 to A-19 and A-22 the refusal and
the callers left alone; A-20 and A-21 the `bashy <tool>` session form; A-10,
A-23 and A-24 cited go tests.

| Target | Result | Wall |
|---|---|---|
| `source`, `build` | containing repository, build ok | 27 s |
| `check` | `conform spec check` clean; index check PASS for both surfaces | <1 s |
| `test` | A-01 to A-24, 23 of 23 PASS | 37 s |
| `cert` | PASS, 3 runs, none noisy (`agent-identity-cert.json`, contract sha256 `1842377c…` = the Sprint 744 contract) | 138 s |
| `mutate` | strength 46/46: an output mutant and an exit mutant per assertion, all killed (`agent-identity-mutate.log`) | 1649 s |
| `alone` | lone copy outside the checkout: clone at the pinned commit, build, test, 23 of 23 PASS (`alone-gate.log`) | 51 s |

`dag: effect cap` lines are warnings only. The `alone` run needs the network
once, to clone the implementation at the pinned commit.

Venue: Linux amd64, Go 1.27.4 on `PATH` with a module cache that already
holds the implementation's dependencies (`bashy mb` and `bashy inbox`
compile their adapter on first use; with the cache passed through, a fresh
HOME downloads nothing). No network is needed with a warm cache.
