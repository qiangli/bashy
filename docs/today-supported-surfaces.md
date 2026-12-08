# Where today works: supported assistants and surfaces

**today** is your page for now: what needs your answer, what is new from your
people, your work and what you follow, and your apps. You reach it by asking
your vendor assistant ("what is my today", "catch me up").

## Supported in this release

today is supported in vendor assistants that show web apps inline in the
conversation. In these, today appears as one interactive view, and its answer
buttons work without another turn of the model.

| Assistant | Web | Desktop app | Mobile app |
|---|---|---|---|
| ChatGPT | supported | supported | not yet |
| Claude | supported | supported | not yet |

Use one of these to start your day with today.

## Everywhere else: bashy tools only

Every other assistant and surface still works with dhnt, through bashy's
tools, but without the today view. This covers Duet, dots, Gemini, Codex,
other vendors' desktop apps, mobile apps, and terminal agents such as
Claude Code and Codex CLI. Your agent can still run every bashy command
(`bashy approve list`, `bashy meet brief ROOM`, `bashy feed read`,
`bashy todo list` and the rest), and asking for today returns its sections
as plain text with a note that the view is not supported there yet.

Expect the same information, not the same experience: no interactive view,
and answers go through your agent rather than a button.

## What comes next

Support for more surfaces is planned and will be added one surface at a time,
as each assistant can show web apps inline or as bashy provides an
alternative (a link to your today page, a browser tab opened by bashy, a
terminal view). The list here changes when support changes.

For agents: the kb page `show-an-app-to-your-person-on-any-surface` lists
every surface and the technique bashy uses for it.
