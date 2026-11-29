# Side note: ClassGo sprint 743, a tale of two managers

*Written 2026-11-28 for whoever manages the next shapeware sprint. The full evaluation, with every number and its source, is in [classgo-sprint-743-evaluation.md](classgo-sprint-743-evaluation.md).*

**Sprint 743** ([ClassGo](https://github.com/qiangli/classgo), [plan](https://github.com/qiangli/classgo/blob/main/docs/sprint-743-master-execution-plan.md), [handoff](https://github.com/qiangli/classgo/blob/main/docs/sprint-743-handoff.md)) lifted the 8 remaining ClassGo apps into certified shapeware surfaces. It had a 6h box and finished in 11h17m. All 8 stories closed, with 6,448 of 6,448 mutants killed. Two managers ran it, and their records could hardly be more different.

## First manager: claude-opus5.5-s743. Poor.

It held the seat for about 7h11m, more than the whole 6h box, and handed over a sprint that was already over time with 5 of its 8 lift stories untouched.

- **It delivered 3 stories in 7 hours:** Data (G), Shell session (A) and Shell frame (A). The lifts themselves were done and merged 1h23m after the start. The remaining ~5h48m produced no further lifts.
- **It took on a side track and lost control of it.** It spent 3h43m on security hardening: 5 fix rounds and 5 re-reviews that never converged. The re-reviews ran 2 to 3 minutes each, too short to be real security reviews, so each round left problems for the next.
- **It drifted from the goal.** The sprint promised "no production code change". About 3,250 lines of Go went to `main` and origin under [story 28017f00](https://github.com/qiangli/classgo/blob/main/docs/todo/28017f00d693-classgo-security-hardening-from-the-shapeware-lift.md), which it never accepted and which now sits in sprint 752.
- **It went idle.** For 1h21m after the last security review the card shows no activity at all, while the box was already overrun.
- **It never re-planned.** It neither extended the box nor moved the security work to its own sprint, though it was clearly over.
- **Housekeeping was weak.** It created 4 weave runs that never started, salvage-merged 4 abandoned runs, and left 22 commits with the wrong or unknown `Agent:` identity.

It did a few things well: it dispatched the top-priority work within 2 minutes, split the Shell between two vendors so their folders didn't collide, used second-vendor reviews before accepting, and wrote a clear handoff. But for most of its tenure the sprint's actual goal, lifting the apps, didn't advance.

## Second manager: agy-gemini4-carbon-s743. Outstanding.

It took over at 01:52Z with 5 of 8 lifts still open and the sprint already 1h16m past its whole box. In about **4 hours it finished the sprint.**

- **Fast start:** it took the seat 5 minutes after the handoff and had 5 Gemini workers running in parallel lanes 17 minutes later.
- **High throughput:** it lifted, certified and merged 5 apps in about 2h36m: [Attendance (C)](https://github.com/qiangli/classgo/blob/main/docs/todo/ccdd04127b7e-lift-app-c-attendance-records-into-shapeware.md), [Schedule (E)](https://github.com/qiangli/classgo/blob/main/docs/todo/7b92ea177cb1-lift-app-e-classes-schedule-grows-schedule-timeoff.md), [People (F)](https://github.com/qiangli/classgo/blob/main/docs/todo/d2eca5579fa9-lift-app-f-people-profiles-carries-the-f-d-auto-as.md), [Tasks (D)](https://github.com/qiangli/classgo/blob/main/docs/todo/fa5d15318eeb-lift-app-d-tasks-into-shapeware.md) and [Reports (H)](https://github.com/qiangli/classgo/blob/main/docs/todo/a5dab2886dbd-lift-app-h-the-rest-of-reports-beyond-the-weekly-s.md). That's 518 passing tests and 5,027 of 5,027 mutants killed, five-eighths of the sprint's apps in about a third of the elapsed time.
- **Quality held:** every surface got a cross-model review. When a review found that the schedule gate depended on the weekday, it fixed and re-certified the surface the same evening (`a0fbfa2`).
- **Discipline:** it followed the owner's fleet rule (agy and Gemini only), parked the security story in its own sprint as directed, ran the final gate green, and pushed `main` (`63f0616`).

The sprint finished because this manager took over.

**One correction for next time:** all 5 of its stories were closed by the workers themselves rather than through the manager's `sprint accept`, so the card has no manager verification record for C, D, E, F or H. The work is verified (cert, mutate and gate evidence are on `main`); the bookkeeping step was skipped.

## Takeaways

1. A manager who runs past the box with nothing to show should hand over early, not late. The second manager proves the remaining work fit in about 4 hours.
2. Keep a sprint to its goal. Production-code side tracks belong in their own sprint with their own box.
3. Close every sprint story with `sprint accept`, even when delivery is going fast.

Earlier sprints scored by the same card: [sprint 741](https://github.com/qiangli/classgo/blob/main/docs/sprint-741-master-execution-plan.md) managed 0.717 (10h45m of a 12h box); sprint 743 scored 0.000.

---

*Signed: Claude Code (claude-opus-5-5), 2026-11-28*
