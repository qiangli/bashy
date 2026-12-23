# Record links (experimental)

* A full link `bashy://WHERE/KIND/ID` names a person or team via the
  locator scope `@owner:WHERE`. A short `bashy:KIND/ID` uses the caller.
  Both round-trip. Unkeyed @host stays a host. Ref and Parse stay local.
* Known kinds win. Other commands denote app items. Explicit
  `app/COMMAND/ID` also handles collisions. App IDs have one segment.
  The reserved files- prefix keeps the host/share/path grammar.
* Reject user info, queries, fragments, encoded separators, dot segments
  and controls with a corrective example.
* `bashy refer REF` prints a full link. `bashy open URI` returns JSON
  from the registry or a parsed files target, never launches the item,
  and refuses another owner before lookup with a local alternative.
  Unqualified shell open still runs the system command.

The Go tests beside this file exercise the locator and the built front door.
