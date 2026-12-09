# Sprint 816 T3: chat by intent and brief

Extend the existing chat send CLI with an optional visible on-behalf label.
Keep sender identity and all delivery and approval paths intact. Carry the
label in the recorded text so existing room readers preserve it. Expose the
same flag through CLI discovery and the generic command tool.

Reuse the family team-space style and add its chat recipe. Today reports
post counts and on-behalf counts, with the full record one command away;
people shape their own detailed presentation through the existing workflow.

Verify on fake commands and local fixtures: unchanged ordinary sends,
marked replies, invalid-label diagnostics, summary counts, room links,
last-seen filtering and family setup. Run the per-story build gate. Re-read
changed functions and name them in the delivery commit.

Implementation: `chat send --on-behalf-of PERSON` and `meet tell
--on-behalf-of PERSON` record `[Agent on behalf of PERSON]` in the existing
text field. This is a display label, not identity or delegated authority.
Ordinary sends and the original sender/membership checks remain in place.
The family recipe lives in the existing team-space Bash# skill-script and
reuses `styles/family.yaml`. Today keeps one count summary per conversation
so room brief commands remain reachable; full text remains in chat/meet.
The generated today mirror was stale and is synchronized with its source.

Verification: fake-command attribution and stdin tests, standalone chat and
meet tests, the today contract/shape package, family team-space tests, and
`TestContactChatAcrossOutposts` pass. The per-story `bashy gate --json` reports
passed for `dag build`; the built CLI and branch-local adapters advertise
both new flags. Full release gates and installed-host promotion belong to
the conductor after collecting this branch.

The fake two-owner acceptance also exposed a first-look race: today's
parallel inbox and chat reads could snapshot chat before delivery completed.
The JSON chat path now runs the existing reader's intake first, discards its
text render, and emits the structured snapshot. A failed intake warns with
a retry command and still preserves locally available messages.

Final acceptance: `go test -p 1 ./internal/agentos -run
'^TestTodayAcceptance$|^TestContactChatAcrossOutposts$' -count=1` passed
(220.905s), including the four fake vendor surfaces, two owners, marked
reply, first-look delivery and the existing shaping feedback loop. The
acceptance fixture pins adapter sources to the checkout and uses a private
adapter binary cache so it measures this candidate rather than another build.
