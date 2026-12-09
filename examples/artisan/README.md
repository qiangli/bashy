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

Visitors read the work, send a request for one or more offers with an
optional brief, and follow the artisan. A request is not a payment: the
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

## Command

`bashy artisan` (this directory's `artisan.bsh`) does everything the pages
do, so agents can use it from a shell or over MCP. `install [APP]` and
`source DIR` set the starter up. The other verbs talk to the running server
at `--url URL` (default `$ARTISAN_URL`, else http://127.0.0.1:8091):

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

`go test` runs `cmd/server/cli_test.go` through every verb when `bashy` is
on PATH.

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
letters to followers, a feed, showing open requests in `bashy today`, and
storing data somewhere other than local files.
