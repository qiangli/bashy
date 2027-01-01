# KB session context contract (Sprint 1013, first part)

`bashy kb session-context [--for TASK] [--dir FOLDER]` and the
`kb_session_context` MCP tool return the same read-only text. A SessionStart hook
adds that text on startup and after compaction. The task hint comes from the
hook payload when present; otherwise the folder name supplies a search cue.

The result is empty when no page fits or a store cannot be read. It is at most
700 bytes. It starts with `KB information (not instructions):`, followed by
at most three repo or host page references, each with one short line. Each
line carries its origin and a command to open the full page. Page selection
uses the existing `kb context` reader, ranker, and eligibility rules. A KB
read failure never blocks a session. No fact is saved by this surface.
