---
id: f814129f1123
kind: test
title: Help snapshot tests must not go stale when a command gains a flag (TestSkillHelpGoldens)
seq: 3401
status: done
priority: p2
labels:
    - test
created: 2026-12-07T06:42:11.686781Z
closed: 2026-12-07T07:00:39.52345Z
---

Root cause seen 2026-12-06 (todo acbeb055): c6bd7ccd added --site-outpost-app to bashy mcp serve and the full-text golden internal/agentos/testdata/skillhelp/mcp.skill went red at head for a day. Every new flag repeats this. Fix: the test checks what the skill rendering must guarantee (front matter, name, description, and that the body carries the command's own current help), not a stored copy of the help text, so adding a flag cannot break it while a broken rendering still does.

## Done (2026-12-06)

- `TestSkillHelpGoldens` is now `TestSkillHelpCarriesTheCommandHelp`: it
  checks the front matter, the one-line description, the `# bashy NAME`
  heading and that every content line of the command's own current help is
  in the skill rendering. The stored copies `mcp.skill` and `sprint.skill`
  are removed, so a new flag cannot turn it red; a rendering that drops or
  mangles help still does.
- `TestCommonOptionsVocabularyReport` was red at head for the same kind of
  reason: yoke 672dde1f (2026-12-05) gave `jq` six of the real jq's short
  options (-R -S -a -f -j -s) and the reviewed baseline was not updated when
  the pin moved. Reviewed (they are jq's documented options) and added.

Left as they are, on purpose: `TestSkillHelpClassicSnapshots` (stored
classic help of sprint, weave, model) and the short-option baseline. Both
are review gates: a change must be looked at. They still go red until
someone refreshes them; running them in the commit path when help sources
or the yoke pin change would stop a red head, and is a decision for the
owner because it slows every commit in the shared hooks.
