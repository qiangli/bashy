# Steward wakeup and health duties

Sprint 810 story 3447 builds on the serial, timed duty scheduler. The wakeup
duty uses the last survey's timestamp. The health duty reads the shipped
self-heal and outpost checks daily. Stable findings go into the duty journal
and the existing needs queue.

Use the launcher's autopilot level, cap and working tree. Default to observe.
Connect one tool per tick using a named, missing-only install with the standard
uninstall record. Always omit the Codex login-shell part. At approve, bind the
decision to the exact finding and redeem it once. Keep approval polling
independent of survey frequency.

The self-heal guide permits release-source fetch and default-command repair
without a question, but the shared fix also merges registrations and has no
undo. This slice reports these findings and leaves them on the needs route.
Binary updates, rebuilding, outpost installation and pairing remain on that
route as well.

The owner can set `BASHY_AUTOPILOT_LEVEL=approve` or `auto` in the
environment that launches the steward supervisor. Set
`BASHY_AUTOPILOT_TREE` to the absolute directory containing the intended
configuration files and include `write,persist,exec` in the effect cap
if setting `BASHY_AUTOPILOT_CAP` explicitly. The default tree for a
configured level comes from autopilot.

The supervisor logs new findings once. Its state directory contains
`duty-runs.jsonl` for scheduled runs and `duty-findings.jsonl` for findings,
needs, installation attempts and undo arguments.
