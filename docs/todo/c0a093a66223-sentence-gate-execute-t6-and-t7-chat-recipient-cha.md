---
id: c0a093a66223
kind: test
title: 'sentence gate: execute T6 and T7 (chat recipient, chat send) against the fake hub once Sprint 804''s forwarder e2e exists'
seq: 3427
status: todo
priority: p2
created: 2026-12-07T12:50:57.272058Z
---

From the review of Sprints 801/803/804 against Sprint 808 (2026-12-07). cmd/bashy/dhnt_sentences_test.go checks T6 and T7 for form only because a real send needs a contact on another machine. Umbrella story 178911fdf359 (Sprint 804, hub forwarder) builds a sandbox e2e with a fake hub and a fake Git remote; reuse that fixture so the gate executes both sentences, then update the form-only list in sentences.md of the dhnt repository. Not to be started before that story lands.
