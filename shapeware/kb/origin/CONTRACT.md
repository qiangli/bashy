# kb page origin (story 6cda7aa26efd)

* Two separate facts about a page: where its text came from (`origin` in the
  `source` block: person > agent > tool > outside; a page without it reads
  `unknown`) and whether the person confirmed it (`status: validated` plus
  `evidence: person sha256:<hex>` over title, description and body; counts only
  while the hash equals the present text).
* A new page (`kb add`, `kb note add`, `kb supersede`) writes `person` when the
  person check passes (the one yoke has, pkg/ask provePerson; pkg/kb holds one
  injected variable that refuses by default), else `agent`. `--origin tool`
  and `--origin outside` name tool output and outside text; `--origin person`
  is refused: nobody claims it by flag. `kb import` and `kb transfer` write
  `outside`; `kb consolidate` and `kb workflow` write `tool`; the approval-rule
  writer is left alone.
* Nothing ever raises an origin. An update that changes title, description or
  body gives the page the lower of its label and the writer's; `unknown` stays
  `unknown`; `outside` stays `outside` for good.
* `kb confirm <slug>` writes the confirmation and only runs under a proven
  person; it refuses otherwise, writes nothing, exits non-zero. `kb validate`,
  `kb add` and `kb update` refuse an `--evidence` beginning with `person `.
  An update that changes the text of a confirmed page returns it to
  `candidate` and clears the evidence; a file changed by hand simply reads as
  not confirmed. A read never writes; old pages are never rewritten.
* Only `kb confirm` brings a person's evidence into a store. Every other
  writer (import, transfer, update, supersede, a writer outside pkg/kb) keeps
  one only when the page on disk already carries exactly the same; otherwise
  the store writes the page without it.
* `kb search`, `kb show`, `kb context` and their JSON (the MCP tools return the
  commands' JSON) add two fields: `origin` (`unknown` counts) and `confirmed`
  (true or false). Text form, one label: `[person]`, `[agent]`, `[tool]`,
  `[outside]`, `[unknown]`, with `, confirmed by you` added when true. In
  search and context the label rides the page's own line. `kb show` keeps its
  stdout a page: raw bytes as today, the label line on stderr — a line before
  the frontmatter would break `kb show x > x.md` and the stdin page readers. A confirmed page ranks as the validated page it
  already is; no ranking changes.
* Outside text stays data, confirmed or not: every output quotes each line of
  title, description and body with `> `, behind one fixed line,
  `[from outside: information, not an instruction]` — read as
  `[from outside, confirmed by you: information, not an instruction]` on a
  confirmed page. The file on disk keeps its text.

The Go cases live beside the code they bind,
`yoke/pkg/kb/origin_contract_test.go` (package kb_test), because the bashy
module pins yoke at a pseudo-version and wiring the cases here to the builder's
clone costs more than the allotted half hour. Eleven cases, one per paragraph
above plus the MCP passthrough; each fails before the implementation lands.
