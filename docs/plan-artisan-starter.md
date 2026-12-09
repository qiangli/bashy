# Plan: artisan starter (examples/artisan)

## Context

Owner direction, 2026-12-09: the influencer of the agentic era is the **artisan**, in Dan Koe's sense. An artisan is a craft-led creator whose audience comes from their body of work and taste, not from attention or brand deals. They sell their own offers and own their stack. That maps onto dhnt: people decide while agents do the work, agents discover first, and shaping is the craft. We need a starter app for this person, built like the retailer starter (Riverside Bikes = `bashy/examples/storefront`, story S4 `132b48e36ed8`).

Decisions (owner, this session):
- **v1 scope**: body of work + own offers + follow, plus an agent-readable JSON endpoint with an enquire/reserve API. No online payment.
- **Todo `db0e4553e698`** (one-person creator shop starter) is **rescoped as the artisan starter**. Its later spec/conform/gate run stays on that todo as a follow-up.
- **Timing**: build and commit on a bashy branch now; merge to bashy `main` only **after rc.49 is cut**, because examples/ is compiled into the binary (adapterembed).

## Approach: copy the Storefront shape, retune the data

KISS: an independent Go module of the same size and layout as Storefront, with no import from `examples/storefront` (rule: apps build independently). The Storefront code is copied as a pattern and adapted, not shared.

```
bashy/examples/artisan/
  README.md          # what an artisan is, run/register/shape instructions, agent API
  go.mod             # module github.com/qiangli/bashy/examples/artisan, go 1.22, no deps
  .gitignore         # /bin/ /.artisan/
  starter.yaml       # spec_dir: spec, binary: artisan, shop_data: cmd/server/studio.json
  shaped.json        # {"server":{"main":"cmd/server","args":["-addr","$ADDR","-data","$DATA"]}}
  site.json          # {"title":"Artisan","visitor_questions":true}
  spec/dag.md        # build + test tasks (copy of storefront/spec/dag.md, names changed)
  cmd/server/
    studio.json      # all content is data: artisan bio, works, offers
    pages.html       # home (bio + recent work), /work, /offers, /follow, /studio (owner view)
    main.go          # load studio.json, atomic save of records, pages, owner passcode
    agent.go         # /artisan.json + POST /api/requests (dhnt.order/v1 receipt), idempotent
    main_test.go     # page, form, persistence, idempotency, passcode, agent API tests
```

### Data (`studio.json`, nothing domain-specific)
- `artisan`: name, craft (one line), bio, links (own site, channels; all optional).
- `works[]`: id, title, kind (free text: essay, piece, episode, video…), date, summary, url (optional). This is the body of work, newest first.
- `offers[]`: id, name, kind (`product` | `commission` | `session`), price_cents, capacity (stock / open slots; omitted = unlimited for digital), description.
- Sample content is a generic maker/writer, not tied to any real person or brand.

### Visitor flows (HTML, same style as Storefront)
- **Home / Work**: bio and body of work.
- **Offers**: request a product, commission or session: name, contact, quantity, and an optional brief for commissions/sessions. Capacity is checked as Storefront checks stock.
- **Follow**: name + contact, stored as a follower. Duplicate contacts are a no-op ("already following").
- **Studio** (`/studio`, `ARTISAN_PASSCODE`, user `artisan`): tables of requests and followers; mark a request done. Mirrors Storefront `/staff` (`staffAuthorized`, `closePickup`).

### Agent surface (agents discover first)
- `GET /artisan.json`: bio, works, offers with remaining capacity, terms ("Payment is arranged directly with the artisan"), `request_url`, `follow_url`, and optional `room` / `artisan_agent` / `checkout_url` from `ARTISAN_ROOM`, `ARTISAN_AGENT`, `ARTISAN_CHECKOUT_URL` (same pattern as `STOREFRONT_*` in `storefront/cmd/server/pickup.go:42`).
- `POST /api/requests`: same contract as Storefront `POST /api/orders` (`pickup.go:62`): a 64-hex retry key `id`, `name`, `contact`, `max_cents`, `qty_<offer-id>`, and an optional `brief`. Returns a `dhnt.order/v1` receipt with `kind: request`. Idempotent on retry.
- `POST /api/follow`: `name`, `contact`; JSON ack.
- Records in `<data>/artisan.json` via the same temp-file + rename `save` as `storefront/cmd/server/main.go:98`.

### Out of scope (later shaping or follow-up)
Payment, newsletter sending, feed/RSS, `bashy today` integration (`STOREFRONT_DATA`-style hook in `examples/apps/apps.bsh`), the buyer recipe in `apps.bsh`, and the public spec/conform/gate run on todo `db0e4553`. Note each in the README as "shape it".

## Tracking

Umbrella todo `db0e4553e698` (rescoped 2026-12-09). Check: `GOWORK=off go test ./...` in `examples/artisan`. The app has no `.bsh` script, so it is outside `internal/agentos/adapterembed`, like `examples/storefront`.

## Shipped in the binary (owner, 2026-12-09)

Owner follow-up: a starter is only reachable by every bashy user when it is a `.bsh` command embedded in the binary, like Today and Tasks. Both starters now carry one, on the same branch, merged after rc.49:

- `examples/artisan/artisan.bsh` (`bashy artisan`): `install [APP]`, `source DIR`, `profile`, `requests`, `followers`, `close ID`.
- `examples/storefront/storefront.bsh` (`bashy storefront`, umbrella todo `72b4df94d6b9`): `install [APP]`, `source DIR`, `catalog`, `orders`, `bookings`, `close ID`.
- Each server gains owner JSON routes for the CLI (`GET .../api/records`, `POST .../api/.../close` with a JSON body, which a browser cannot send cross-site without a preflight).
- `internal/agentos/adapterembed/layout/layout.go` lists the full source as companions (Go files and `go.mod` as `.embed` data); `examples/defaults/bashy-defaults.bsh` registers both commands; the mirror is regenerated with `go run ./sync.go`.
