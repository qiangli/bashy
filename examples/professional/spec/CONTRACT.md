# Professional CLI contract (`CONTRACT.md`)

Behavioural contract for the professional starter (`bashy professional`),
judged with `bashy conform run spec/CONTRACT.md --dir . --fresh-home`, where
`.` is the professional's source folder (from `bashy professional source
DIR`). It checks the starter bar of the kb runbook
`create-a-shapeable-app-from-a-brief`:
- every operation is a verb, and reads take `--json`;
- the agent document `/pro.json` (`dhnt.professional/v1`) and the Today rows
  (`dhnt.today.app/v1`) are served;
- the caller's facet decides what it may do;
- a booking or inquiry returns a `dhnt.order/v1` receipt, and spends only the
  approved `--max-cents`;
- records read as data with lowercase keys.

## How assertions are judged

- Steps run in order against one standalone server on `127.0.0.1:18192`
  and one data folder, `./.contract-data`. P-01 builds and starts it; P-24
  stops it.
- Every command passes `--url`. The professional signs in with
  `PRO_PASSCODE`, the standalone form of the owner facet. Without it the
  caller is a visitor.
- `--json` output is compared structurally. `"..."` marks an open value, and
  `"...": "..."` lets an object carry extra keys. An object without it is
  **closed**: exactly the keys shown. Receipts, record views, update results
  and Today rows are closed; the agent document is open.
- Open slots are relative to today, so a booking takes the last open slot
  and slot values are open.
- Request ids are 64 lowercase hex characters: `7dc9…c193` for the booking
  and `c75d…43cb` for the inquiry.
- Exit codes: `0` on success; `1` when the server refuses or the input is
  unusable.

## Verbs

The verb set is exactly:
- `install`, `source`, and `report TEXT [--kind bug|feature]`;
- `profile`, `slots`, `options [set|clear]`, `list KIND`, `today`;
- `book`, `inquire`;
- `requests`, `confirm`, `decline`, `done`, `update KIND ID`,
  `remove KIND ID`.

`install` and `source` are covered by `bashy-defaults` tests. Every other verb
has at least one assertion below.

### P-01
Build and start a standalone server; a visitor reads the agent document.
```console
$ rm -rf .contract-data .contract-home .contract-serve.log bin/professional; GOWORK=off go build -o bin/professional ./cmd/server && (PRO_PASSCODE=pass1 ./bin/professional -addr 127.0.0.1:18192 -data ./.contract-data >.contract-serve.log 2>&1 & echo $! >.contract.pid); for i in $(seq 1 50); do curl -sf http://127.0.0.1:18192/pro.json >/dev/null && break; sleep 0.2; done
$ bashy professional profile --url http://127.0.0.1:18192 --json
{"schema":"dhnt.professional/v1","professional":{"name":"Alex Moreno","...":"..."},"services":"...","options":[{"id":"bookable","label":"Only services you can book"}],"you":{"facet":"visitor","can":{"bookings":"c","inquiries":"c"},"perspective":"consumer"},"...":"..."}
```
exit: 0

### P-02
`slots --json` lists the open slots.
```console
$ bashy professional slots --url http://127.0.0.1:18192 --json | bashy jq -c 'length > 0'
true
```
exit: 0

### P-03
`options` lists the views the owner offers visitors.
```console
$ bashy professional options --url http://127.0.0.1:18192
bookable	Only services you can book
```
exit: 0

### P-04
An option the owner does not offer is refused.
```console
$ bashy professional options set bogus --url http://127.0.0.1:18192
```
exit: 1

### P-05
`options set` keeps a choice and `options clear` removes it.
```console
$ bashy professional options set bookable --url http://127.0.0.1:18192 >/dev/null && bashy professional options clear --url http://127.0.0.1:18192
Cleared your options.
```
exit: 0

### P-06
A visitor's Today rows.
```console
$ bashy professional today --url http://127.0.0.1:18192 --json
{"schema":"dhnt.today.app/v1","app":"Alex Moreno","facet":"visitor","rows":[{"id":"slots","title":"...","count":"...","next":"bashy professional slots"}]}
```
exit: 0

### P-07
A visitor may not read bookings.
```console
$ bashy professional list bookings --url http://127.0.0.1:18192 --json
```
exit: 1

### P-08
A booking whose rate is above the approved `--max-cents` is refused.
```console
$ s=$(bashy professional slots --url http://127.0.0.1:18192 --json | bashy jq -r '.[-1]'); bashy professional book --service review --date "${s% *}" --time "${s#* }" --max-cents 0 --name Ana --contact ana@example.com --url http://127.0.0.1:18192
```
exit: 1

### P-09
A visitor books the free intro call in the last open slot and gets a receipt.
```console
$ s=$(bashy professional slots --url http://127.0.0.1:18192 --json | bashy jq -r '.[-1]'); bashy professional book --service intro-call --date "${s% *}" --time "${s#* }" --max-cents 0 --name Ana --contact ana@example.com --id 7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193 --url http://127.0.0.1:18192
{"schema":"dhnt.order/v1","id":"7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193","kind":"booking","status":"open","created_at":"...","slot":"...","lines":[{"id":"intro-call","name":"Intro call","kind":"session","quantity":1,"price_cents":0}],"currency":"USD","total_cents":0}
```
exit: 0

### P-10
A visitor sends an inquiry with a brief.
```console
$ bashy professional inquire --service project --brief "Pipeline audit" --name Bo --contact bo@example.com --id c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb --url http://127.0.0.1:18192
{"schema":"dhnt.order/v1","id":"c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb","kind":"inquiry","status":"open","created_at":"...","lines":[{"id":"project","name":"Fixed-scope project","kind":"project","quantity":1,"price_cents":0}],"currency":"USD","total_cents":0}
```
exit: 0

### P-11
Retrying the inquiry with the same id returns the same receipt.
```console
$ bashy professional inquire --service project --brief "Pipeline audit" --name Bo --contact bo@example.com --id c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb --url http://127.0.0.1:18192
{"schema":"dhnt.order/v1","id":"c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb","kind":"inquiry","status":"open","created_at":"...","lines":[{"id":"project","name":"Fixed-scope project","kind":"project","quantity":1,"price_cents":0}],"currency":"USD","total_cents":0}
```
exit: 0

### P-12
The owner's CLI needs the owner facet.
```console
$ bashy professional requests --url http://127.0.0.1:18192 --json
```
exit: 1

### P-13
The owner reads every request as data with lowercase keys, oldest first.
```console
$ PRO_PASSCODE=pass1 bashy professional requests --url http://127.0.0.1:18192 --json
[{"id":"7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193","kind":"booking","status":"open","slot":"...","name":"Ana","contact":"ana@example.com","brief":"","lines":[{"id":"intro-call","name":"Intro call","kind":"session","quantity":1,"price_cents":0}],"total_cents":0,"created_at":"..."},{"id":"c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb","kind":"inquiry","status":"open","slot":"","name":"Bo","contact":"bo@example.com","brief":"Pipeline audit","lines":[{"id":"project","name":"Fixed-scope project","kind":"project","quantity":1,"price_cents":0}],"total_cents":0,"created_at":"..."}]
```
exit: 0

### P-14
The owner's Today rows.
```console
$ PRO_PASSCODE=pass1 bashy professional today --url http://127.0.0.1:18192 --json
{"schema":"dhnt.today.app/v1","app":"Alex Moreno","facet":"owner","rows":[{"id":"requests","title":"2 open requests","count":2,"next":"bashy professional requests"}]}
```
exit: 0

### P-15
The owner edits an inquiry's brief.
```console
$ PRO_PASSCODE=pass1 bashy professional update inquiries c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb --brief "Pipeline audit, two weeks" --url http://127.0.0.1:18192 --json
{"id":"c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb","status":"","message":"Request updated."}
```
exit: 0

### P-16
The owner confirms the booking.
```console
$ PRO_PASSCODE=pass1 bashy professional confirm 7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193 --url http://127.0.0.1:18192 --json
{"id":"7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193","status":"confirmed","message":"Request confirmed."}
```
exit: 0

### P-17
The owner marks the booking done through `update`.
```console
$ PRO_PASSCODE=pass1 bashy professional update bookings 7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193 --status done --url http://127.0.0.1:18192
Request done.
```
exit: 0

### P-18
A finished request cannot be declined.
```console
$ PRO_PASSCODE=pass1 bashy professional decline 7dc96f776c8423e57a2785489a3f9c43fb6e756876d6ad9a9cac4aa4e72ec193 --url http://127.0.0.1:18192
```
exit: 1

### P-19
The edited inquiry reads back with its new brief.
```console
$ PRO_PASSCODE=pass1 bashy professional list inquiries --url http://127.0.0.1:18192 --json
[{"id":"c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb","kind":"inquiry","status":"open","slot":"","name":"Bo","contact":"bo@example.com","brief":"Pipeline audit, two weeks","lines":[{"id":"project","name":"Fixed-scope project","kind":"project","quantity":1,"price_cents":0}],"total_cents":0,"created_at":"..."}]
```
exit: 0

### P-20
The owner declines the inquiry.
```console
$ PRO_PASSCODE=pass1 bashy professional decline c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb --url http://127.0.0.1:18192
Request c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb is declined.
```
exit: 0

### P-21
The owner removes the inquiry.
```console
$ PRO_PASSCODE=pass1 bashy professional remove inquiries c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb --url http://127.0.0.1:18192 --json
{"id":"c75de8c1b7c3ae5252091267a736a9bf57001d80e82668b3cb3cd09e2f6a43cb","message":"Request removed."}
```
exit: 0

### P-22
An unknown kind is refused before the server is asked.
```console
$ PRO_PASSCODE=pass1 bashy professional list widgets --url http://127.0.0.1:18192
```
exit: 1

### P-23
An unknown verb is refused.
```console
$ bashy professional bogus --url http://127.0.0.1:18192
```
exit: 1

### P-25
Any caller reports a problem or a wish with `report`: it is filed in the owner's issue list for the app (on the owner's machine directly; from another host through the app's site MCP).
```console
$ BASHY_HOME=./.contract-home bashy professional report "The professional page is slow" --url http://127.0.0.1:18192 >/dev/null && BASHY_HOME=./.contract-home bashy todo list --app professional --all --json | bashy jq -c 'select(.t == "node") | .attrs | {kind, title}'
{"kind":"bug","title":"The professional page is slow"}
```
exit: 0

### P-24
Stop the server.
```console
$ kill $(cat .contract.pid) 2>/dev/null; rm -rf .contract.pid .contract-data .contract-home .contract-serve.log bin; echo stopped
stopped
```
exit: 0
