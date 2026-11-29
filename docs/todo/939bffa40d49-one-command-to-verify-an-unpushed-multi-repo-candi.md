---
id: 939bffa40d49
kind: feature
title: One command to verify an unpushed multi-repo candidate on a claimed test lane
seq: 3356
status: wontfix
priority: p1
labels:
    - sprint-tooling
reporter: claude-opus5.5
created: 2026-11-29T08:49:50.864004Z
sprint: 753
sprint_id: 35c27020-5d9a-5b6e-9686-677f7fb93266
sprint_title: Sprint-flow tooling fixes from the Sprint 749 stall
closed: 2026-11-29T08:55:33.208567Z
---

Found in the Sprint 749 review (2026-11-29). M0b spans yoke and bashy; workers were told not to push, so the bashy candidate had to resolve unpublished yoke commits on the Windows test host Linux lane. The worker tried GOFLAGS=-modfile (inherited by child tests), a narrow temporary go.work (dropped by copied modules), then lane-only absolute go.mod replaces: about 1 h and 41 false failures before a valid run. The lane recipe lives only as prose and a pasted script in umbrella docs/handoff-sprint-749.md (claim, ssh into WSL, source the lane env, run, clean, release).

Change (smallest first): a bashy verb or skill-script that runs a named test command on a claimed lane against an exact multi-repo candidate (repo=SHA list or bundles), resolving producers through a lane-local module proxy or published branch pins, with GOWORK=off and GOFLAGS unset, writing logs and an identities file, and releasing the claim. Check `bashy commands` and `bashy shape` first; reuse the existing claim and lane env. Related: umbrella todo eafe84d42f70 (serve the module cache as a LAN GOPROXY), which may provide the resolution step.

Acceptance: from the dev box, one command runs `go test` for a bashy package against an unpushed yoke commit on a lane and produces the same pass/fail names as the published-pin baseline at the same SHAs. Regression: none of the existing gate lanes change.

Reconciled 2026-11-29 against Sprint 743 (delivered with the same bashy tools and shapeware procedures): WONTFIX: manager cause. The handoff says push the producer first (yoke, then bashy); the 749 conductor told workers not to push, although it had itself pushed origin/s749-m0b for 3e94ae7c. A pushed candidate branch, pinned by pseudo-version, needs no local replaces, and M0a ran the same lane recipe cleanly. The module-proxy speedup stays with umbrella todo eafe84d42f70.
