---
id: 865080f3554a
kind: test
title: 'community 6: closed-book run and the missing models (Google, band L2) on the recorded exam'
seq: 3426
status: assigned
priority: p2
created: 2026-12-07T12:46:37.837469Z
weave: 58
assignee: codex-gpt6.2-astra
sprint: 808
sprint_id: 9aa3e2b0-dc9c-5f8b-9af0-b7aa785e6f86
sprint_title: 'Community foundations: measured reputation, cheap entry, lasting identity, and the first outside contribution'
---

Extends the measurement once story 1 exists. Closed-book: the agent gets the link, not the text, or nothing at all, to see what it knows or can find. Add a Google model when the worker is signed in, and the metered band L2 models only after the owner's go on the cost (a budget question). Record in the dhnt repository beside the earlier records.

## Owner decision, 2026-12-07

Go for metered models, kept to the minimum a proof of concept needs; sandbox and fake-account runs preferred.

## Worker brief (manager, 2026-12-07)

Build the closed-book mode only; the manager runs the real agents afterwards.

1. Read `examples/sentence-exam/main.go` (how the prompt is built and scored) and its test with the fake agent.
2. Add one option, `--book open|link|none`, default `open` (today's behaviour, unchanged). `link`: the prompt carries the official link to the sentence list and not its text. `none`: neither. Everything else (situations, scoring, sandbox) stays the same.
3. The recorded result must say which mode it was measured in, so a closed-book result is never mixed with an open-book one in the capability matrix: record under a separate capability name per mode (for example `tool-use-closed-link`, `tool-use-closed-none`) and print the mode in the summary.
4. Tests with the fake agent: each mode's prompt contains or omits exactly what it should; the default is byte-identical to today's prompt; the capability name per mode.
5. Update the guide text in `sentence-exam.bsh` and run `go generate ./internal/agentos/adapterembed`.
6. Rules: Go only; no model call of any kind and never `--allow-metered`; temp homes only; run only `go vet ./examples/sentence-exam/`, the exam's own tests and `go build -o /dev/null ./cmd/bashy`; no host names, logins, addresses or home paths in any file.
