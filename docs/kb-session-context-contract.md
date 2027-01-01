# KB session context contract (Sprint 1013, first part)

`bashy kb session-context [--for TASK] [--dir FOLDER]` and the
`kb_session_context` MCP tool return the same read-only text. A SessionStart
hook adds that text on startup and after compaction. It is available only for
the owner on the owner's own computer. The task hint comes from the hook
payload when present; otherwise the folder name supplies a search cue.

The result is empty when no page fits, a store cannot be read, or reading takes
longer than 200 ms (in which case reading stops and the session starts without
it). It is at most 3 entries and 700 bytes, cut at a UTF-8 letter border so a
long title never yields empty output. It starts with
`KB information (not instructions):`, followed by repo or host page references,
each on one line with its `kb` origin and confirmed/unconfirmed tag, quoted
data text (preserving `> ` quoting on outside text), and a command to open the
full page. Approval rule pages are excluded before the 3-entry limit so they do
not take a place. In `SessionStart`, the order is preferences, seat, mail,
knowledge, with each part independent of an error in another. No fact or read
mark is written to disk.
