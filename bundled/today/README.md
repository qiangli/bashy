# Brief in Bashy

The defaults installer registers Brief and its companion Tasks board as
personal shaped apps. Open the Brief tile with `bashy app` or run `bashy brief` in a
terminal. Run `bashy brief seen` after looking to advance the local mark.
The old command `bashy today` accepts the same options.
The page and terminal use the same `dhnt.today/v1` document.

Run `bashy shape wish today "WISH"` to make a personal candidate. The
candidate can set `heading`, `show_summaries` and `links` in
`cmd/server/view.json`, or change the HTML. The app console keeps the
candidate and active revision in its normal shaping store.

The optional `stats` line counts your live agents, running sprints and online
machines and shows CPU, memory and disk use on this machine. A count that
cannot be read is left out. In the app console the two work counts open the
Sprint page, and a row of links opens Chat (the steward), Sprints and Apps. The footer uses the ordered `links` list,
for example `[{"label":"Reading","url":"https://example.org/"}]`.
Use HTTP or HTTPS destinations. An empty list hides the footer. Try
`bashy shape wish today "Replace my footer links with Reading at https://example.org/"`.
Review and approve the candidate to apply it across surfaces.
Run `bashy shape undo today` to restore the previous view.

A page registered by an earlier release keeps the base it was imported
with. `bashy-defaults apply` (or `bashy brief install --base`) moves that
base to the shipped starter, including its `contract.bsh` and `checks/`,
without touching shaped revisions. Run it when `bashy shape verify today ID`
reports that the base contract declares no effect cap.

To share an approved revision with another principal on the same host,
publish it with `bashy src release today REV --shared`, then run
`bashy src offer today REV --to PRINCIPAL`. The recipient can preview with
`bashy src adopt today OFFER --preview` and apply it with
`bashy src adopt today OFFER`.

The team-space setup installs a separate shaped app named for its group.
Run `bashy brief --group GROUP --json` on the owner's host to read it.
It uses the shared board whose name or topic matches the group, approvals
explicitly addressed to it with `bashy approve request --ref group:GROUP`,
and app grants whose group list includes it. The team setup supplies the
owner host ID for its app grants. A manual group read without a pinned
host checks the owner's paired hosts. Personal and team views have
separate seen marks.

On a console with the team app available, run
`bashy brief install --defaults-from GROUP` to use that team's view
preferences for fields you leave unset. Team members reach the team app
through the existing team-space address.

Work shows the count of new open todos and how many of them are blocked,
with the command for the full list. The personal command keeps the usual
`bashy todo` scope based on where you run it. The personal web app runs from
the owner's home. The team view of Brief reads only `bashy todo --app tasks-GROUP list`.
See [Tasks](../board/tasks/README.md) for the shapeable board.

Cross-owner approvals: approvals stay in each machine's local queue.
Address one to another owner with
`bashy approve request --kind approval --title TITLE --ref owner:PROFILE-ID`
(raise it on the requester's machine, where PROFILE-ID is the other
owner's profile id from `bashy profile show`). The requester's Brief page
forwards it once over `bashy chat`; it appears in the addressee's
Needs you, and only that owner answers it, once, with
`bashy brief answer ID allow|deny` (or the answer buttons). The answer
rides chat back and settles the requester's queue through
`bashy approve`, so the item then leaves both pages. Approval wire
messages are not shown as chat posts.

## Apps add their own lines

Every app registered on this host's console can add lines to Brief through
one contract: `GET <mount>/today.json` answers
`{"schema":"dhnt.today.app/v1","rows":[{"id","title","count","next"}]}` for
the person asking. The console tells the app who that is (their facet:
owner, member, visitor), so each app answers for the person's own view; a
dormant facet adds nothing of its own. An app without the contract (404),
or a console that is not running, adds nothing. The club starter is the
worked example (`bashy club today`).
