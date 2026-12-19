# Artisan starter

A starter for the artisan: the craft-led creator of the agentic era. An
influencer is built on attention and sells other people's products. An
artisan is built on a body of work and taste, sells their own offers, and
owns their stack. Their audience comes from the work. In the agentic era
that audience increasingly arrives through agents, so the starter publishes
everything as data an agent can read and act on, beside the pages people
see.

With bashy installed, run `bashy artisan install` to register the starter
as a shaped app, then open it with `bashy app` and shape it with
`bashy shape wish artisan "WISH"`. To build and run it yourself, run
`bashy artisan source DIR`, then `bashy dag -f spec/dag.md build` in DIR,
start `./bin/artisan` and open <http://127.0.0.1:8091>. Everything about the
artisan is data in `cmd/server/studio.json`:

- `artisan`: name, craft (one line), bio and optional links.
- `works`: the body of work, newest first. `kind` is free text (essay,
  piece, episode, video, and so on); `url` is optional.
- `offers`: what the artisan sells. `kind` is `product`, `commission` or
  `session`; prices are in cents. `capacity` is the stock or open slots;
  leave it out for something unlimited, such as a download.

The home link works for visitors and their assistants. Follow and Ask appear
first. Ask sends a private question to the studio as an open request with no
items or charge. The assistant guide and JSON profile are linked directly.
Visitors can also request one or more offers with an optional brief. The
artisan replies to arrange payment and timing. The server keeps requests and
followers in `.artisan/artisan.json`. Use `-data` to choose a different data
directory. Set `ARTISAN_PASSCODE` before starting the server to enable the
studio at `/studio`, where the artisan sees requests and followers and marks
requests done. The username is `artisan`.

From this directory, register the app with
`bashy app add artisan --type shaped --source "$PWD"`. The site manifest
enables visitor questions. The app owner configures the edit scope and site
MCP using the existing site workflow.

Run `GOWORK=off go test ./...` to check the starter.

## Facets: one artisan, a view for each caller

Each caller is one facet of the artisan, and every record kind the server
keeps (requests, followers) can be created, read, updated and deleted by
the facets `cmd/server/facets.json` allows:

| Facet | Who | Starts | Can |
|---|---|---|---|
| `owner` | the artisan | active | everything |
| `assistant` | a member in the owner's `assistant` group | **dormant** (acts as `member`) | read and update requests, read followers |
| `member` | any member of the owner's circle | active | send requests, follow |
| `visitor` | anyone else | active | send requests, follow |

In the bashy console the app learns who calls from the console itself
(`shaped.json` asks for one app-wide data directory, `"data": "app"`, so
what a visitor sends reaches the owner). Run standalone, `ARTISAN_PASSCODE`
makes the caller the owner and everyone else is a visitor. A dormant facet
answers as its fallback and names the wish that activates it:
`bashy shape wish artisan "Activate the artisan's assistant facet: set its
status to active in cmd/server/facets.json"`; activating it changes only
that file. Add a facet the same way.

The file also lists `visitor_options`, the views the owner offers visitors
(only offers still available). A visitor picks them on the offers page or
with `bashy artisan options set ID...`, kept in their own bashy home;
`/artisan.json` takes `?options=ID,...`.

The records API is `GET /api/{kind}`, `POST /api/{kind}` (JSON body; a
request takes `{"id","name","contact","max_cents","brief","lines":{"OFFER-ID":QTY}}`
with the same retry contract as the form), `PATCH /api/{kind}/{id}` (a
request's `status` open or closed and `brief`; a follower's `name` and
`contact`) and `DELETE /api/{kind}/{id}`, each checked against the caller's
facet. `/artisan.json` says who you are (`you.facet`, `you.can`), and
`GET /today.json` gives the caller's Today rows (open requests and
followers for the owner, offers available for everyone else).

## Command

`bashy artisan` (this directory's `artisan.bsh`) does everything the pages
do, so agents can use it from a shell or over MCP. `install [APP]` and
`source DIR` set the starter up. The other verbs talk to the console's copy
(`http://127.0.0.1:22749/APP` once installed), else `$ARTISAN_URL`, else
http://127.0.0.1:8091; `--url URL` and `--app NAME` override. `list KIND`,
`today` and `options [set ID...|clear]` work for every facet:

- Visitors: `profile` prints `/artisan.json`;
  `request --offer ID[=QTY]... --max-cents N --name NAME --contact CONTACT [--brief TEXT] [--id ID]`
  sends a request and prints its receipt (rerun with the receipt's `--id`
  to retry safely); `follow --name NAME --contact CONTACT` follows.
- The owner: `requests` and `followers` list the studio's records
  (tab-separated, or `--json`), and `close ID` marks a request done. They
  sign in with `ARTISAN_PASSCODE`, or `--passcode-stdin` reads it from
  standard input, which is how an MCP caller passes it. They use
  `GET /studio/api/records` and `POST /studio/api/requests/close`, which
  takes a JSON body `{"id": "..."}`.

## Prepare social drafts

`bashy artisan share studio-tour --home https://studio.example.org/ --json`
selects one public work by ID and prepares one draft per destination from
`bashy apps targets social --json`. Use `--url` to select the studio. The
public HTTPS link in `--home` defaults to the studio URL when suitable.
The command only reads the studio and prepares local files. It does not
use the studio passcode or contact any social site.

For YouTube, include `--video FILE --account NAME` when preparing the
drafts. The account is a name, never a password. Run the same share
command again to refresh the private snapshot after editing a work.
Each draft has its own ID. Inspect it with
`bashy workflow submit preview --id ID --json`. Request approval for
that ID with `bashy workflow submit request --id ID --json`.
After approval, `bashy workflow submit send --id ID --json` uses the
specified route. A sheet opens beside the original site for manual
copying and submission. Record the URL supplied by the creator with
`bashy workflow submit record --id ID --url POST_URL --json`.

The offline test `TestSubmissionPacksCLI` in `examples/apps` exercises
the social records, the five sheet previews and the fictional funding pack
through the same submission commands.

## Agents

`GET /artisan.json` (schema `dhnt.artisan/v1`) publishes the artisan, the
work, the offers with what remains of each, the terms, the follower count,
and the request and follow tools. `/llms.txt` points agents to it.

`POST /api/requests` follows the storefront starter's `POST /api/orders`
contract. It takes form fields `id` (a 64-character lowercase hex retry
key), `name`, `contact`, `max_cents` (the approved total), `qty_<offer-id>`
per line, and an optional `brief`. A successful response is a
`dhnt.order/v1` receipt with `kind: request`, `status: open`, the lines
with each offer's kind, unit prices, currency, total and creation time.
Retrying the same request returns the same receipt.

`POST /api/follow` takes `name` and `contact`. Following again with the
same contact changes nothing.

The artisan can publish a room, their agent identity (`tool:model`) and an
optional checkout URL with `ARTISAN_ROOM`, `ARTISAN_AGENT` and
`ARTISAN_CHECKOUT_URL`. Use the blogger recipe in `examples/blogger` to
publish a profile and signed arrivals.

## Shape it

The starter leaves these to the artisan's own shaping: payment, sending
letters to followers, a feed, and
storing data somewhere other than local files.

## Extend it (rod, not fish)

This starter is a sample to copy and grow, not a sealed app.

- **A new operation is a new verb.** Add it to `artisan.bsh` (and its usage
  line), back it with the server's `/api/{kind}` routes, and add a test and
  a `spec/CONTRACT.md` assertion in the same change. A separate tool is
  registered with `bashy commands add NAME ...`; every registered command is
  also an MCP tool. `bashy shape-lint DIR` checks the result in seconds.
- **A third party goes through a registered command.** The server stays Go
  with the standard library; an outside service (mail, team chat, payments,
  a calendar) is called from a Bash# fenced block in a skill-script, and the
  packages it uses are pinned by that folder's `go.mod`. `examples/club-notify`
  is the worked sample (`bashy club announcement add TEXT --notify`).
- **People are asked in dhnt sentences.** A decision for a person goes
  through `bashy approve request` (sentence P1) with options, a
  recommendation and a default, never as free text; the owner's decisions
  reach the owner's chain through the console (`/decisions.json`, see
  `examples/professional`).
- **Change the running app by wishes**: `bashy shape wish artisan "WISH"`, then
  preview, approve or undo. Its contract must still pass after each approved
  wish.
