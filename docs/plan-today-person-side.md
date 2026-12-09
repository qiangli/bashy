# Plan: Today shows the person's side of every starter

Todo `a85c5fce` (owner, 2026-12-09). The educator's student, the job seeker
and the buyer are roles a person has, not separate starters. They belong in
that person's Today.

## Gap

Today already counts the person's open pickup orders: `bashy apps order`
saves each `dhnt.order/v1` receipt to `$BASHY_HOME/apps/orders/<id>.json`,
`bashy apps orders` lists the open ones, and Today's `orders:summary` row
counts them. The starters' own visitor verbs return the same receipt schema,
but they only print it. Nothing on the person's host remembers what they
sent:

| Starter | Visitor verb | Receipt today |
|---|---|---|
| artisan | `bashy artisan request` | `kind: request`, printed only |
| professional | `bashy professional book` / `inquire` | `kind: booking` (with `slot`) / `inquiry`, printed only |
| club | `bashy club rsvp` | `kind: rsvp` (with `slot`), status `going`/`cancelled`, printed only |
| storefront | `bashy storefront book` | no receipt, only a message |

## Change (smallest that closes it)

1. **One store.** Every visitor verb above saves the receipt it gets back
   into the existing person store, `$BASHY_HOME/apps/orders/<id>.json`, with
   `shop` set to the starter's origin. A rerun (same id) overwrites the same
   file; a club `--cancel` overwrites the RSVP with status `cancelled`.
   Written with a temp file and a rename, like `bashy apps order`.
2. **Storefront booking returns a receipt.** `POST /api/bookings` answers with
   a `dhnt.order/v1` receipt, `kind: booking`, `slot` = the day, id =
   sha256 of the lowercased contact and the day, so a retry returns the same id.
   The `message` field stays for existing callers.
3. **`bashy apps orders` keeps the new kinds.** The receipt gains an optional
   `slot`. "Open" now means "not final": `closed`, `cancelled`, `declined`
   and `done` are final; `open`, `going` and `confirmed` stay listed.
   `bashy apps order close ID` closes any of them.
4. **Today** keeps its one `orders:summary` row (count + link to `bashy apps
   orders`). Today is an executive summary; the details are one command away
   and shaped by the person. The noun stays "open order" for the pickup-only
   case and becomes "open item" when other kinds are present. No hosted
   schema: everything stays on the person's host.

## Non-goals

- No status sync: the person's copy says what was sent. When the
  professional confirms or declines, the person's copy changes only when
  they or their agent rerun the verb or close it. A later receipt-status
  endpoint can be shaped in.
- No new starter, no Today section per kind, no browser-form capture (a
  browser visitor keeps the receipt the page shows).

## Acceptance

- Each starter's `cli_test.go` asserts the visitor verb leaves its receipt
  in `$BASHY_HOME/apps/orders/`.
- Storefront server test: the booking API returns the same receipt id on retry.
- `examples/apps` test: `shoppingOrders` lists `going`/`confirmed` rows,
  drops `cancelled`/`declined`/`done`, and keeps `slot`.
- Today contract test still green; a mixed-kind case reads "open item(s)".
