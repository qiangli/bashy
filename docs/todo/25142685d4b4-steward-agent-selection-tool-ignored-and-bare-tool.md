---
id: 25142685d4b4
kind: bug
title: 'Steward agent selection: --tool ignored and bare tool names (codex) refused'
seq: 3384
status: done
priority: p1
labels:
    - steward
created: 2026-12-03T07:25:50.253376Z
assignee: claude-opus5.5
sprint: 776
sprint_id: 60873d69-7da5-5da8-ae0a-2b28ec9a5fe5
sprint_title: 'Always-on steward: switchable agent, one chat door, shared agent memory'
closed: 2026-12-03T07:27:09.163116Z
closed_by: claude-opus5.5
---

Found in the operator's real-agent test (sprint 776). bashy steward start --agent codex failed: fleet: no agent "codex" (only full binding names resolved); the owner's 'switch to codex' in the steward chat hit the same validator. bashy steward start --tool codex seated opencode-glm-5.3. Root cause: selectStewardAgent accepted the tool argument but never used it to filter candidates (product defect, present since --tool existed); the named path only called Catalog.Binding. Fix: a bare tool name resolves to that tool's best operable agent (same ranking as --tool); --tool filters candidates and rejects an unknown tool; steward switch validation (front door and meet adapter) goes through the same selection. Regression tests in steward_select_tool_test.go.
