# Sprint 743 evaluation: how the managers did

**Sprint:** ClassGo, lift the remaining apps into shapeware (Data and Shell first, for production)
**Box:** started 2026-11-28 18:36Z, stopped 2026-11-29 05:53Z. **11h17m used of the 6h planned (188%, 5h17m over).**
**Managers:** `claude-opus5.5-s743` (M1, 18:36Z to 01:47Z), then `agy-gemini4-carbon-s743` (M2, 01:52Z to 05:53Z)
**Evaluated from:** the sprint card thread, the story records under `docs/todo/`, weave run history #12 to #43, and git `27f3356..63f0616`.

## Verdict

| Dimension | Grade | One line |
|---|---|---|
| Outcome quality | **A** | 8/8 apps covered, 13/13 surfaces PASS, every one of 6,448 mutants killed, Go tests green |
| Schedule | **D** | 188% of the box; the 6h plan never covered the security track it took on |
| Scope control | **C−** | "no production code change" goal, but +3,245/−360 Go lines landed on main under a story that was never accepted |
| Process discipline | **C** | 5 of 8 stories were closed by their own workers, not by `sprint accept` |
| Fleet efficiency | **B** | 5 parallel Gemini lifts in about 36 minutes each; some runs were salvaged or orphaned in M1 |
| Handoff | **A−** | clear handoff doc; the new manager took the seat in 5 minutes and dispatched in 17 |
| Telemetry | **D** | no tokens or diff data on the card, STAGNANT flag, scorecard 0.000 |

**Overall: B− on delivery, C on management.** The work is strong and verified. The overrun, scope drift and acceptance bypass are management failures, not worker failures.

## Outcome: what shipped

| Surface | Tests pass (tbd) | Cert | Mutants killed |
|---|---|---|---|
| data (G) | 106 | 3/3 | 743/743 |
| shell-session (A) | 190 (4) | 3/3 | 364/364 |
| shell-frame (A) | 155 (1) | 3/3 | 314/314 |
| attendance (C) | 49 | 3/3 | 461/461 |
| schedule (E) | 102 (1) | 3/3 | 798/798 |
| people (F) | 127 (2) | 3/3 | 1198/1198 |
| tasks (D) | 162 (3) | 3/3 | 1661/1661 |
| reports (H) | 78 (5) | 3/3 | 909/909 |
| **Total** | **969 (16 tbd)** | **8/8** | **6,448/6,448 (100%)** |

```chart widget=bar
[{"label":"data","value":743},{"label":"shell-session","value":364},{"label":"shell-frame","value":314},{"label":"attendance","value":461},{"label":"schedule","value":798},{"label":"people","value":1198},{"label":"tasks","value":1661},{"label":"reports","value":909}]
```
*Mutants killed per surface (all at 100%).*

- Final gate on the card: `index.bsh check` + `coverage` + `go test ./internal/...`. **gate_passed: true.**
- The cross-model review caught one real defect after merge: the schedule gate counts depended on the weekday. It was fixed in `a0fbfa2` (796 → 798 mutants). The review loop was worth having.
- 16 test cases are still `tbd` across 6 surfaces. Shapeware calls this certified, but it's a debt worth tracking.

## Time: where the 11h17m went

| Phase (UTC) | Manager | Duration | What |
|---|---|---|---|
| 18:36 to 18:38 | M1 | 2m | start, claims for G, A-session, A-frame |
| 18:38 to 20:01 | M1 | 1h23m | P0 lifts G + A (3 vendors in parallel), merged |
| 19:36 to 20:24 | M1 | (overlap) | read-only reviews + Data follow-up |
| **20:02 to 23:45** | M1 | **3h43m** | **security hardening, 5 fix rounds + 5 re-reviews** |
| 23:45 to 01:06 | M1 | 1h21m | idle or unlogged gap, then re-cert on the round-5 tree |
| 01:06 to 01:47 | M1 | 41m | accept 3 stories, merge to main, handoff doc |
| 01:47 to 02:09 | M1→M2 | 22m | handoff (one seat was taken and dropped within a minute), owner directive, dispatch |
| 02:09 to 04:45 | M2 | 2h36m | 5 Gemini lifts (code in about 36m each; cert and mutate the rest) |
| 04:33 to 05:21 | M2 | 48m | 6 read-only reviews, schedule fix |
| 05:21 to 05:53 | M2 | 32m | close stories, conclude, push |

```chart widget=bar
[{"label":"P0 lifts G+A","value":83},{"label":"Security loop","value":223},{"label":"Gap + re-cert","value":81},{"label":"Accept/merge/handoff","value":63},{"label":"C-H lifts","value":156},{"label":"C-H reviews+fix","value":48},{"label":"Close-out","value":32}]
```
*Minutes per phase (overlaps folded in).*

**The overrun came from the security loop (3h43m) plus the 1h21m gap after it.** Without them, the planned work (8 lifts) took about 6h10m, close to the 6h box. M1 kept a large production-code track inside a box sized for doc-only lifts and didn't extend or re-plan the box.

## Manager scorecards

### M1: claude-opus5.5-s743 (about 7h11m)

**Did well**
- Dispatched P0 (G, A) within 2 minutes of start. Split the Shell across two vendors into disjoint folders (session and frame) so the halves didn't collide.
- Ran a real review loop with a second vendor before acceptance. Every accept carries the gate evidence (spec check, cert 3/3 matched to CONTRACT.md, 4-shard mutate, make test, review ACCEPT).
- Wrote a good handoff (`docs/sprint-743-handoff.md`): fleet rule, re-cert recipe, tooling quirks, public-repo hygiene.
- Folded the separate security goal items into one story when the owner asked for "two issues, not eleven".

**Fell short**
- **Scope drift:** the primary goal says "no production code change". About 40 security commits (+3,245/−360 lines across 22 Go and test files) still merged into main (`9b9f632`) and went to origin. Story `28017f00` was submitted twice and never accepted, then moved to sprint 752. **Production code shipped under an open story.**
- **Five rounds didn't converge:** each re-review found new issues. The codex re-reviews ran only 1m53s to 3m29s each, which is shallow for security review. A single deeper review up front might have saved rounds.
- **Goal churn:** in 6 minutes (19:37 to 19:43Z) there were 12 goal adds, 11 retirements and 2 acceptance edits. Most of it was owner-driven but it went in as bypass edits.
- **Run hygiene:** 4 weave runs were created but never started (#14, #15, #19, #27). 4 code runs ended `abandoned` and had to be salvage-merged (#12, #20, #22, #24).
- 1h21m with no thread activity between the round-5 review and the re-cert.

### M2: agy-gemini4-carbon-s743 (about 4h01m)

**Did well**
- Took the seat 5 minutes after the handoff and had 5 parallel lanes running 17 minutes later.
- High throughput: 5 apps lifted, certified and merged in about 2h36m, with 5,027 mutants killed.
- Ran one review per surface with a different model, acted on the schedule finding, and re-certified after it.
- Followed the owner's fleet rule (agy/gemini only) and parked the security story, as directed.

**Fell short**
- **Acceptance bypass:** all 5 of its stories (C, D, E, F, H) were closed by worker identities (`closed_by: agy-gemini4-*-g/h/i/j/k`), and the record was then committed as `e652eb1`. The card has no `sprint accept` decision for any of them. That skips the manager-verifies step of the fail-closed claim → submit → accept path. The "5/5 ACCEPT" review claim has no review record on the card.
- **Noisy checkpoints:** 19 checkpoints in 3h16m, all `progress: checkpoint` with no change to the metric. The card flags the sprint STAGNANT because the metric only moved at close.
- Reported the sprint "concluded" while it ran 5h17m over, without explaining the overrun on the card.

## Process and governance metrics

| Metric | Value | Comment |
|---|---|---|
| Stories closed | 8/8 | goal met |
| Closed via manager `sprint accept` | **3/8** | C, D, E, F, H were self-closed |
| Stories carried out | 1 (`28017f00` → sprint 752) | its code is already on main |
| Weave runs | 32 (#12 to #43) | 14 code, 14 review, 4 never started |
| Code runs that settled `done` | 10/14 | 4 salvage merges |
| Worker compute | 547 min of code + 94 min of review | about 10.7 agent-hours |
| Lift compute | 374 min for 8 surfaces | about 47 min per surface |
| Security compute | 174 min of fix + 14 min of review | review was 8% of fix time |
| Commit identity bypasses | 22 ("found identity unknown" or `agy+2`) | Agent trailers don't match the session identity |
| Diff | +39,344 / −463 over 194 files | 35.6k shapeware, 3.2k Go, 0.4k docs |
| Token or cost telemetry | missing | the card can't measure cost |
| Manager scorecard | **0.000** | sprint 741 scored 0.717 (10h45m of 12h, under the box) |

```chart widget=bar
[{"label":"Lift code (min)","value":374},{"label":"Security fix (min)","value":174},{"label":"Lift review (min)","value":79},{"label":"Security review (min)","value":14}]
```
*Where the worker minutes went.*

## Comparison with the previous sprint

| | Sprint 741 | Sprint 743 |
|---|---|---|
| Stories | 12 (11/11 metric) | 8 (+1 carried) |
| Box | 10h45m of 12h (**under**) | 11h17m of 6h (**over 188%**) |
| Scorecard | 0.717 | 0.000 |
| Accepted by manager | all 12 | 3 of 8 |

## Recommendations

1. **Size the box to the scope you add.** When a production-code track joins a doc-only sprint, run `sprint extend` or move it to its own sprint *before* starting it, not after.
2. **Don't merge code for an unaccepted story.** Either accept `28017f00` in sprint 752 against what is already on main (re-review the merged state), or record that its code shipped early.
3. **Close sprint stories only through `sprint accept`.** Tell workers to `sprint submit`, and have the manager accept with independently checked evidence. Consider a hook that refuses `closed_by` ≠ the manager on sprint stories.
4. **Make security reviews deeper and fewer.** A 2 to 3 minute re-review isn't one. Ask for one thorough adversarial pass, then targeted re-checks.
5. **Fix identity trailers.** Export `BASHY_AGENT` in every weave or agy launch so commits carry the right `Agent:` identity.
6. **Checkpoint only when the metric moves,** and record story closures as they happen so STAGNANT means stagnant.
7. **Turn on token and diff telemetry** so the next evaluation can report cost per surface instead of only time.

## References

- Side note: [classgo-sprint-743-side-note.md](classgo-sprint-743-side-note.md)
- ClassGo repository: <https://github.com/qiangli/classgo> (sprint 743 concluded at `63f0616` on `main`)
- Sprint plan: <https://github.com/qiangli/classgo/blob/main/docs/sprint-743-master-execution-plan.md>
- Sprint handoff and summary: <https://github.com/qiangli/classgo/blob/main/docs/sprint-743-handoff.md>
- Stories:
  - G Data management, ecbb60c7: <https://github.com/qiangli/classgo/blob/main/docs/todo/ecbb60c7a0ed-lift-app-g-data-management-grows-data-backup-resto.md>
  - A Shell session half, 339691f8: <https://github.com/qiangli/classgo/blob/main/docs/todo/339691f8db67-lift-app-a-the-shell-grows-platform-upgrade-migrat.md>
  - A Shell frame half, 91b6cab7: <https://github.com/qiangli/classgo/blob/main/docs/todo/91b6cab77e33-lift-the-shell-frame-half-home-frames-version-sett.md>
  - C Attendance records, ccdd0412: <https://github.com/qiangli/classgo/blob/main/docs/todo/ccdd04127b7e-lift-app-c-attendance-records-into-shapeware.md>
  - E Classes & Schedule, 7b92ea17: <https://github.com/qiangli/classgo/blob/main/docs/todo/7b92ea177cb1-lift-app-e-classes-schedule-grows-schedule-timeoff.md>
  - F People & Profiles, d2eca557: <https://github.com/qiangli/classgo/blob/main/docs/todo/d2eca5579fa9-lift-app-f-people-profiles-carries-the-f-d-auto-as.md>
  - D Tasks, fa5d1531: <https://github.com/qiangli/classgo/blob/main/docs/todo/fa5d15318eeb-lift-app-d-tasks-into-shapeware.md>
  - H Reports, a5dab288: <https://github.com/qiangli/classgo/blob/main/docs/todo/a5dab2886dbd-lift-app-h-the-rest-of-reports-beyond-the-weekly-s.md>
  - Security hardening, 28017f00 (carried to sprint 752): <https://github.com/qiangli/classgo/blob/main/docs/todo/28017f00d693-classgo-security-hardening-from-the-shapeware-lift.md>
- Live card: `bashy sprint show 743`; weave runs `bashy weave list --history` (#12 to #43) in the ClassGo checkout.
