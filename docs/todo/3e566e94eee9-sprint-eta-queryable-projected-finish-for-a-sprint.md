---
id: 3e566e94eee9
kind: feature
title: 'sprint eta: queryable projected finish for a sprint (likely/latest, per story, critical path)'
seq: 3364
status: todo
priority: p1
labels:
    - sprint
created: 2026-11-30T18:07:00.15097Z
---

Owner 2026-11-30, during nanopipe Sprints 758/759: "instead of me asking you eta, the eta could be queried and be shown on the ui" ... "eta on the sprint (sprint is workflow in itself)".

Gap: a sprint has a cutoff (`sprint extend`) and blind L5 point estimates (`sprint estimate`). It has no projected finish. The operator has to ask the conductor for an ETA, and the answer lives only in free-text checkpoints.

## Acceptance (MVP)
1. **`bashy sprint eta [N] [--json]`** prints the sprint's likely and latest finish (ISO-8601 UTC; human output in local time), with a per-story breakdown: state, likely and latest finish, depends-on, and basis.
2. **Basis per story, in order:**
   - **`reported`:** an external producer posts an ETA for its story, for example a long cloud run or pipeline. The new verb `bashy sprint story-eta N --story ID --likely T --latest T --source TEXT`, or a field on `checkpoint`. Stale after a declared time-to-live, then shown as stale.
   - **`declared`:** the conductor or worker sets a duration on claim.
   - **`history`:** median claim-to-accept time of past stories with the same kind and points on this host.
   - **`unknown`:** shown as such, never invented.
3. **Critical path:** a story's dependencies (frontmatter `depends_on`, or goal links) are respected, so the finish is the critical path, not a sum. Accepted stories count as done; parallel stories overlap.
4. **Visible everywhere:**
   - `sprint show` and `sprint board` add the likely/latest finish line, plus "cutoff at risk" when latest > cutoff;
   - the web board shows the same line;
   - an ETA that moved by more than a threshold since the last checkpoint is noted in the continuity record.
5. **Tests:** unit tests for critical-path math, basis precedence, staleness, and the cutoff-at-risk flag. No change to existing sprint verbs' output except the added lines.

First consumer: nanopipe `pass1.bsh status` (nanopipe S758 P4) can post `reported` ETAs for P1/J3/D3.
