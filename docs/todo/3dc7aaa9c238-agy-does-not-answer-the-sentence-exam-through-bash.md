---
id: 3dc7aaa9c238
kind: task
title: 'agy does not answer the sentence exam through bashy delegate: seven turns ran to the five-minute limit, then the sign-in probe failed'
seq: 3458
status: done
priority: p2
created: 2026-12-08T00:08:44.572104Z
closed: 2026-12-08T00:34:06.584533Z
---

Found 2026-12-07 on the dev box, Sprint 808 story 865080f3554a, after the worker-home sign-in fix (yoke f5bfbb00) made a delegated agy call work at all.

Facts:

- A short delegated call (`bashy delegate --agent agy-gemini4-carbon ... --read-only --instruction 'Reply with only the JSON array ...'`) answered correctly in seconds.
- The closed-book exam (`sentence-exam --book none agy-gemini4-carbon`): situation 1 failed after 194 seconds, situations 2 to 7 each ran to the 300 second limit with no answer, then the delegate's sign-in probe failed and the exam stopped as a run fault (as it now should). `--book link` failed at the probe at once.
- Minutes later `bashy install-agent --sign-in` said agy sign-in ok, and the tool's own check passed in the real home.
- The same day agy gave no reply in time in the wake-up guide measurement, and timed out on a 2-point spike.

Not known: whether agy explores the repository instead of answering when the prompt is a situation; whether the probe failed because of the five-second limit while an earlier agy process was still being stopped; whether repeated calls hit a rate limit. Root cause first (failing run by name, venue, what the hung process was doing) before any change. Until then there is no closed-book or open-book exam result for a Google model.

## Owner, 2026-12-07

agy was out of quota again and the subscription has been downgraded. That is the likely cause of the turns with no answer. Ignore agy for now: no agy workers and no agy measurements until the owner says otherwise. Closed as an environment cause, not a product defect.
