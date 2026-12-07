---
id: e0aedb9c0715
kind: feature
title: 'community 1: the sentence exam as a repeatable command; each agent''s result recorded in the capability matrix'
seq: 3421
status: done
priority: p1
created: 2026-12-07T12:46:36.357465Z
weave: 43
assignee: claude-fable5.2
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
closed: 2026-12-07T19:50:50.949574Z
closed_by: claude-fable5.2
---

Requirement 6 (reputation from measured work), design-dhnt-agent-community-requirements.md. Sprint 807's practical test was a one-off script outside the repositories. Inspect first: bashy capability record (--agent --capability --outcome --latency) and how capability best reads it. Deliver: a Bash# skill-script (new skills are Bash#; any helper code in Go) that takes agent names, builds a throwaway home per agent, has each agent write commands for a set of situations, runs them, scores them against a key and records pass or fail and latency per agent with bashy capability record under one capability key. Situations and key are a data file; the 18 from Sprint 807 are the first set (dhnt repository, docs/sentences-practical-test-2026-12-07/situations.json). Call limit five minutes. Unmetered agents by default; a metered agent needs an explicit flag. Tests against fake agents, no real model in the test. Not in scope: a public leaderboard.
