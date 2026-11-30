---
id: 8fecbad31dc3
kind: bug
title: 'Windows: $0 of a script found through PATH uses backslashes, and dirname splits on / only'
seq: 3363
status: todo
priority: p2
labels:
    - windows
created: 2026-11-30T08:45:57.177936Z
sprint: 761
sprint_id: 0ef7caea-21af-581f-bb6f-c36a53081979
sprint_title: 'nanopipe: agent skills - collect, convert to Bash#, select, train small models'
---

Found 2026-11-30 by the Sprint 756 conductor on the Windows test host with a bashy built from 9a2415b7. A sh script found through PATH gets $0 = C:\...\bin\name (backslashes); bashy's dirname splits on / only, so dirname -- "$0" is '.', and a launcher that locates itself from $0 (cd "$(dirname "$0")") lands in the caller's directory. Running the same script by a forward-slash path works. Expected (bash on Windows, e.g. Git Bash): $0 is the path as found with / separators, or dirname accepts both separators on Windows. The shell interpreter and coreutils are frozen at the reviewed baseline for the migration, so this needs a planned fix; bashy examples/toolbox normalises $0 meanwhile. Not on a sprint.
