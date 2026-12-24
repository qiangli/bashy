# Storefront CLI contract (`CONTRACT.md`)

Behavioural contract for the storefront starter (`bashy storefront`), judged
with `bashy conform run spec/CONTRACT.md --dir . --fresh-home`, where `.` is
the shop's source folder (from `bashy storefront source DIR`). It checks the
starter bar of the kb runbook `create-a-shapeable-app-from-a-brief`:
- every operation is a verb, and reads take `--json`;
- the agent document `/catalog.json` (`dhnt.storefront/v1`) and the Today
  rows (`dhnt.today.app/v1`) are served;
- the caller's facet decides what it may do;
- an order or a booking returns a `dhnt.order/v1` receipt; an order spends
  only the approved `--max-cents`, and a retry with the same `--id` creates
  nothing new;
- records read as data with lowercase keys;
- a buyer who orders on the page sees what they ordered, the total, that they
  pay in cash when they pick up (unless the shop has an online checkout), where
  and when (days from Monday to Sunday), and an order number; the
  seller sees the same number.

## How assertions are judged

- Steps run in order against one standalone server on `127.0.0.1:18190`
  and one data folder, `./.contract-data`. S-01 builds and starts it; S-24
  stops it.
- The server sells from the test shop in `spec/shop`, not from the owner's
  `cmd/server/catalog.json` and `facets.json`. The items, prices, hours and
  rights below are the test shop's; an owner may change theirs freely.
  `go test` checks the owner's files (`TestOwnersShopData`).
- Every command passes `--url`. Staff (the owner facet when standalone) sign
  in with `STOREFRONT_STAFF_PASSCODE`. Without it the caller is a visitor.
- `--json` output is compared structurally. `"..."` marks an open value, and
  `"...": "..."` lets an object carry extra keys. An object without it is
  **closed**: exactly the keys shown. Receipts, record views, results and
  Today rows are closed; the agent document is open.
- A visit is booked a week ahead, moved to Monday when that day is a Sunday
  (the test shop is closed on Sundays), so dates are open values.
- The order id is the fixed 64-hex id `2352…64cc`.
- Exit codes: `0` on success; `1` when the server refuses or the input is
  unusable.

## Verbs

The verb set is exactly:
- `install`, `source`, and `report TEXT [--kind bug|feature]`;
- `catalog`, `options [set|clear]`, `list KIND`, `today`;
- `order`, `book`;
- `orders`, `bookings`, `close`, `remove KIND ID`.

`install` and `source` are covered by `bashy-defaults` tests. Every other verb
has at least one assertion below.

### S-01
Build and start a standalone server; a visitor reads the agent document.
```console
$ rm -rf .contract-data .contract-home .contract-serve.log bin/storefront; GOWORK=off go build -o bin/storefront ./cmd/server && (STOREFRONT_STAFF_PASSCODE=pass1 ./bin/storefront -addr 127.0.0.1:18190 -dir ./spec/shop -data ./.contract-data >.contract-serve.log 2>&1 & echo $! >.contract.pid); for i in $(seq 1 50); do curl -sf http://127.0.0.1:18190/catalog.json >/dev/null && break; sleep 0.2; done
$ bashy storefront catalog --url http://127.0.0.1:18190 --json
{"schema":"dhnt.storefront/v1","items":"...","options":[{"id":"in_stock","label":"Only items in stock"}],"you":{"facet":"visitor","can":{"bookings":"c","orders":"c"},"perspective":"consumer"},"...":"..."}
```
exit: 0

### S-02
`options` lists the views the owner offers visitors.
```console
$ bashy storefront options --url http://127.0.0.1:18190
in_stock	Only items in stock
```
exit: 0

### S-03
An option the owner does not offer is refused.
```console
$ bashy storefront options set bogus --url http://127.0.0.1:18190
```
exit: 1

### S-04
`options set` keeps a choice and `options clear` removes it.
```console
$ bashy storefront options set in_stock --url http://127.0.0.1:18190 >/dev/null && bashy storefront options clear --url http://127.0.0.1:18190
Cleared your options.
```
exit: 0

### S-05
A visitor's Today rows.
```console
$ bashy storefront today --url http://127.0.0.1:18190 --json
{"schema":"dhnt.today.app/v1","app":"storefront","facet":"visitor","rows":[{"id":"catalog","title":"3 items in stock","count":3,"next":"bashy storefront catalog"}]}
```
exit: 0

### S-06
A visitor may not read orders.
```console
$ bashy storefront orders --url http://127.0.0.1:18190 --json
```
exit: 1

### S-07
An order whose items cost more than the approved `--max-cents` is refused.
```console
$ bashy storefront order --item planter=2 --max-cents 100 --name Ana --contact ana@example.com --url http://127.0.0.1:18190
```
exit: 1

### S-08
A visitor orders two planters for pickup at the approved total and gets a receipt.
```console
$ bashy storefront order --item planter=2 --max-cents 3600 --name Ana --contact ana@example.com --id 2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc --url http://127.0.0.1:18190
{"schema":"dhnt.order/v1","id":"2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc","kind":"pickup","status":"open","created_at":"...","lines":[{"id":"planter","name":"Ceramic planter","quantity":2,"price_cents":1800}],"currency":"USD","total_cents":3600}
```
exit: 0

### S-09
Retrying the same order with the same id returns the same receipt.
```console
$ bashy storefront order --item planter=2 --max-cents 3600 --name Ana --contact ana@example.com --id 2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc --url http://127.0.0.1:18190
{"schema":"dhnt.order/v1","id":"2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc","kind":"pickup","status":"open","created_at":"...","lines":[{"id":"planter","name":"Ceramic planter","quantity":2,"price_cents":1800}],"currency":"USD","total_cents":3600}
```
exit: 0

### S-10
A visitor books a visit on an open day and gets a receipt.
```console
$ d=$(bashy date -d '+7 days' +%F); [ "$(bashy date -d "$d" +%u)" = 7 ] && d=$(bashy date -d '+8 days' +%F); bashy storefront book --date "$d" --name Bo --contact bo@example.com --url http://127.0.0.1:18190
{"schema":"dhnt.order/v1","id":"...","kind":"booking","status":"open","created_at":"...","slot":"...","lines":[],"message":"...","currency":"USD","total_cents":0}
```
exit: 0

### S-11
A booking without a date is refused before the server is asked.
```console
$ bashy storefront book --name Bo --contact bo@example.com --url http://127.0.0.1:18190
```
exit: 1

### S-12
Staff read orders as data with lowercase keys.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront orders --url http://127.0.0.1:18190 --json
[{"id":"2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc","status":"open","name":"Ana","contact":"ana@example.com","lines":[{"id":"planter","name":"Ceramic planter","quantity":2,"price_cents":1800}],"total_cents":3600,"created_at":"..."}]
```
exit: 0

### S-13
Staff read bookings, each with its id.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront bookings --url http://127.0.0.1:18190 --json
[{"id":"...","name":"Bo","contact":"bo@example.com","date":"..."}]
```
exit: 0

### S-14
`list` gives the same views.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront list orders --url http://127.0.0.1:18190 --json
[{"id":"2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc","status":"open","name":"Ana","contact":"ana@example.com","lines":[{"id":"planter","name":"Ceramic planter","quantity":2,"price_cents":1800}],"total_cents":3600,"created_at":"..."}]
```
exit: 0

### S-15
The owner's Today rows.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront today --url http://127.0.0.1:18190 --json
{"schema":"dhnt.today.app/v1","app":"storefront","facet":"owner","rows":[{"id":"orders","title":"1 open order","count":1,"next":"bashy storefront orders"},{"id":"bookings","title":"1 upcoming visit","count":1,"next":"bashy storefront bookings"}]}
```
exit: 0

### S-16
Closing an order that does not exist fails.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront close 0000000000000000000000000000000000000000000000000000000000000000 --url http://127.0.0.1:18190
```
exit: 1

### S-17
Staff close the order when it is picked up.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront close 2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc --url http://127.0.0.1:18190 --json
{"id":"2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc","message":"Reservation closed."}
```
exit: 0

### S-18
The closed order reads back closed.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront orders --url http://127.0.0.1:18190 --json
[{"id":"2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc","status":"closed","name":"Ana","contact":"ana@example.com","lines":[{"id":"planter","name":"Ceramic planter","quantity":2,"price_cents":1800}],"total_cents":3600,"created_at":"..."}]
```
exit: 0

### S-19
Staff remove the booking.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront remove bookings $(STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront bookings --url http://127.0.0.1:18190 --json | bashy jq -r '.[0].id') --url http://127.0.0.1:18190 --json
{"id":"...","message":"Removed."}
```
exit: 0

### S-20
Staff remove the order.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront remove orders 2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc --url http://127.0.0.1:18190 --json
{"id":"2352da7280f1decc3acf1ba84eb945c9fc2b7b541094e1d0992dbffd1b6664cc","message":"Removed."}
```
exit: 0

### S-21
No records remain.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront list bookings --url http://127.0.0.1:18190 --json
[]
```
exit: 0

### S-22
An unknown kind is refused before the server is asked.
```console
$ STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront list widgets --url http://127.0.0.1:18190
```
exit: 1

### S-23
An unknown verb is refused.
```console
$ bashy storefront bogus --url http://127.0.0.1:18190
```
exit: 1

### S-25
Any caller reports a problem or a wish with `report`: it is filed in the owner's issue list for the app (on the owner's machine directly; from another host through the app's site MCP).
```console
$ BASHY_HOME=./.contract-home bashy storefront report "The storefront page is slow" --url http://127.0.0.1:18190 >/dev/null && BASHY_HOME=./.contract-home bashy todo list --app storefront --all --json | bashy jq -c 'select(.t == "node") | .attrs | {kind, title}'
{"kind":"bug","title":"The storefront page is slow"}
```
exit: 0

### S-26
Ordering on the page answers with the order: its items, the total, cash at pickup, the pickup place and the opening hours.
```console
$ curl -sf --data 'name=Ana&contact=ana@example.com&qty_planter=2&qty_basket=1' http://127.0.0.1:18190/order > .contract-page.html; grep -oE '2 × Ceramic planter|1 × Woven basket|\$36\.00|\$15\.00|\$51\.00|Pay in cash when you pick up|Test shop, side door|Monday 10:00–17:00' .contract-page.html
2 × Ceramic planter
$36.00
1 × Woven basket
$15.00
$51.00
Pay in cash when you pick up
Test shop, side door
Monday 10:00–17:00
```
exit: 0

### S-27
The seller sees the buyer's order number on the staff page, and it starts the order's id.
```console
$ n=$(grep -oE 'class="number">[a-f0-9]{8}<' .contract-page.html | cut -c16-23); curl -sf -u staff:pass1 http://127.0.0.1:18190/staff | grep -c "class=\"number\">$n<"; STOREFRONT_STAFF_PASSCODE=pass1 bashy storefront orders --url http://127.0.0.1:18190 --json | bashy jq --arg n "$n" '.[0].id | startswith($n)'
1
true
```
exit: 0

### S-24
Stop the server.
```console
$ kill $(cat .contract.pid) 2>/dev/null; rm -rf .contract.pid .contract-data .contract-home .contract-page.html .contract-serve.log bin; echo stopped
stopped
```
exit: 0
