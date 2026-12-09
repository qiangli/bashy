# Today

The defaults installer registers the `today` command and its personal
shaped app. Open the Today tile with `bashy app` or run `bashy today` in a
terminal. Run `bashy today seen` after looking to advance the local mark.
The page and terminal use the same `dhnt.today/v1` document.

Run `bashy shape wish today "WISH"` to make a personal candidate. The
candidate can set `heading` and `show_summaries` in
`cmd/server/view.json`, or change the HTML. The app console keeps the
candidate and active revision in its normal shaping store.

The team-space setup installs a separate shaped app named for its group.
Run `bashy today --group GROUP --json` on the owner's host to read it.
It uses the shared board whose name or topic matches the group, approvals
explicitly addressed to it with `bashy approve request --ref group:GROUP`,
and app grants whose group list includes it. The team setup supplies the
owner host ID for its app grants. A manual group read without a pinned
host checks the owner's paired hosts. Personal and team views have
separate seen marks.

On a console with the team app available, run
`bashy today install --defaults-from GROUP` to use that team's view
preferences for fields you leave unset. Team members reach the team app
through the existing team-space address.

Cross-owner approvals: approvals stay in each machine's local queue.
Address one to another owner with
`bashy approve request --kind approval --title TITLE --ref owner:PROFILE-ID`
(raise it on the requester's machine, where PROFILE-ID is the other
owner's profile id from `bashy profile show`). The requester's Today
forwards it once over `bashy chat`; it appears in the addressee's
Needs you, and only that owner answers it, once, with
`bashy today answer ID allow|deny` (or the answer buttons). The answer
rides chat back and settles the requester's queue through
`bashy approve`, so the item then leaves both pages. Approval wire
messages are not shown as chat posts.
