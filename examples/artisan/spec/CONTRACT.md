# Artisan CLI contract (`CONTRACT.md`)

Behavioural contract for the artisan starter (`bashy artisan`), judged with
`bashy conform run spec/CONTRACT.md --dir . --fresh-home`, where `.` is the
artisan's source folder (from `bashy artisan source DIR`). It checks the
starter bar of the kb runbook `create-a-shapeable-app-from-a-brief`:
- every operation is a verb, and reads take `--json`;
- the agent document `/artisan.json` (`dhnt.artisan/v1`) and the Today rows
  (`dhnt.today.app/v1`) are served;
- the caller's facet decides what it may do;
- a request returns a `dhnt.order/v1` receipt, and retrying with the same
  `--id` creates nothing new;
- records read as data with lowercase keys.

## How assertions are judged

- Steps run in order against one standalone server on `127.0.0.1:18191`
  and one data folder, `./.contract-data`. A-01 builds and starts it; A-26
  stops it.
- Every command passes `--url`. The artisan signs in with `ARTISAN_PASSCODE`,
  the standalone form of the owner facet. Without it the caller is a visitor.
- `--json` output is compared structurally. `"..."` marks an open value, and
  `"...": "..."` lets an object carry extra keys. An object without it is
  **closed**: exactly the keys shown. Receipts, record views and Today rows
  are closed; the agent document is open.
- Request ids are 64 lowercase hex characters. The contract uses one fixed
  id, so a retry can be checked.
- Exit codes: `0` on success; `1` when the server refuses or the input is
  unusable.

## Verbs

The verb set is exactly:
- `install`, `source`, and `report TEXT [--kind bug|feature]`;
- `profile`, `options [set|clear]`, `list KIND`, `today`;
- `request`, `follow`;
- `requests`, `followers`, `close`, `update`, `remove KIND ID`.

`install` and `source` are covered by `bashy-defaults` tests. Every other verb
has at least one assertion below.

### A-01
Build and start a standalone server; a visitor reads the agent document.
```console
$ rm -rf .contract-data .contract-home .contract-serve.log bin/artisan; GOWORK=off go build -o bin/artisan ./cmd/server && (ARTISAN_PASSCODE=pass1 ./bin/artisan -addr 127.0.0.1:18191 -data ./.contract-data >.contract-serve.log 2>&1 & echo $! >.contract.pid); for i in $(seq 1 50); do curl -sf http://127.0.0.1:18191/artisan.json >/dev/null && break; sleep 0.2; done
$ bashy artisan profile --url http://127.0.0.1:18191 --json
{"schema":"dhnt.artisan/v1","artisan":{"name":"Sam Rivera","...":"..."},"works":"...","offers":"...","options":[{"id":"available","label":"Only offers still available"}],"you":{"facet":"visitor","can":{"followers":"c","requests":"c"},"perspective":"consumer"},"...":"..."}
```
exit: 0

### A-02
`options` lists the views the owner offers visitors.
```console
$ bashy artisan options --url http://127.0.0.1:18191
available	Only offers still available
```
exit: 0

### A-03
`options set` keeps the visitor's choice in their bashy home.
```console
$ bashy artisan options set available --url http://127.0.0.1:18191
```
exit: 0

### A-04
An option the owner does not offer is refused.
```console
$ bashy artisan options set bogus --url http://127.0.0.1:18191
```
exit: 1

### A-05
`options clear` removes the choice.
```console
$ bashy artisan options clear --url http://127.0.0.1:18191
Cleared your options.
```
exit: 0

### A-06
A visitor's Today rows.
```console
$ bashy artisan today --url http://127.0.0.1:18191 --json
{"schema":"dhnt.today.app/v1","app":"Sam Rivera","facet":"visitor","rows":[{"id":"offers","title":"4 offers available","count":4,"next":"bashy artisan profile"}]}
```
exit: 0

### A-07
A visitor may not read requests.
```console
$ bashy artisan list requests --url http://127.0.0.1:18191 --json
```
exit: 1

### A-08
A request whose offers cost more than the approved `--max-cents` is refused.
```console
$ bashy artisan request --offer field-notebook=2 --max-cents 100 --name Ana --contact ana@example.com --url http://127.0.0.1:18191
```
exit: 1

### A-09
A request with an id that is not 64 hex characters is refused before the server is asked.
```console
$ bashy artisan request --offer field-notebook=2 --max-cents 9600 --name Ana --contact ana@example.com --id r1 --url http://127.0.0.1:18191
```
exit: 1

### A-10
A visitor requests two notebooks at the approved total and gets a receipt.
```console
$ bashy artisan request --offer field-notebook=2 --max-cents 9600 --name Ana --contact ana@example.com --brief "two please" --id 82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828 --url http://127.0.0.1:18191
{"schema":"dhnt.order/v1","id":"82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828","kind":"request","status":"open","created_at":"...","lines":[{"id":"field-notebook","name":"Field notebook","kind":"product","quantity":2,"price_cents":4800}],"currency":"USD","total_cents":9600}
```
exit: 0

### A-11
Retrying the same request with the same id returns the same receipt and creates nothing new.
```console
$ bashy artisan request --offer field-notebook=2 --max-cents 9600 --name Ana --contact ana@example.com --brief "two please" --id 82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828 --url http://127.0.0.1:18191
{"schema":"dhnt.order/v1","id":"82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828","kind":"request","status":"open","created_at":"...","lines":[{"id":"field-notebook","name":"Field notebook","kind":"product","quantity":2,"price_cents":4800}],"currency":"USD","total_cents":9600}
```
exit: 0

### A-12
A visitor follows the artisan.
```console
$ bashy artisan follow --name Bo --contact bo@example.com --url http://127.0.0.1:18191
{"message":"You now follow Sam Rivera.","status":"following"}
```
exit: 0

### A-13
The owner's CLI needs the owner facet.
```console
$ bashy artisan requests --url http://127.0.0.1:18191 --json
```
exit: 1

### A-14
The owner reads requests as data with lowercase keys.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan requests --url http://127.0.0.1:18191 --json
[{"id":"82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828","status":"open","name":"Ana","contact":"ana@example.com","brief":"two please","lines":[{"id":"field-notebook","name":"Field notebook","kind":"product","quantity":2,"price_cents":4800}],"total_cents":9600,"created_at":"..."}]
```
exit: 0

### A-15
The owner reads followers as data, each with its id.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan followers --url http://127.0.0.1:18191 --json
[{"id":"c828d6b93b6a","name":"Bo","contact":"bo@example.com","since":"..."}]
```
exit: 0

### A-16
`list` gives the same views.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan list followers --url http://127.0.0.1:18191 --json
[{"id":"c828d6b93b6a","name":"Bo","contact":"bo@example.com","since":"..."}]
```
exit: 0

### A-17
The owner's Today rows.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan today --url http://127.0.0.1:18191 --json
{"schema":"dhnt.today.app/v1","app":"Sam Rivera","facet":"owner","rows":[{"id":"requests","title":"1 open request","count":1,"next":"bashy artisan requests"},{"id":"followers","title":"1 follower","count":1,"next":"bashy artisan followers"}]}
```
exit: 0

### A-18
The owner updates a request's brief.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan update 82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828 --brief "three please" --url http://127.0.0.1:18191 --json
{"id":"82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828","message":"Request updated."}
```
exit: 0

### A-19
The owner closes a request.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan close 82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828 --url http://127.0.0.1:18191 --json
{"id":"82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828","message":"Request closed."}
```
exit: 0

### A-20
The closed request shows its new status and brief.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan list requests --url http://127.0.0.1:18191 --json
[{"id":"82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828","status":"closed","name":"Ana","contact":"ana@example.com","brief":"three please","lines":[{"id":"field-notebook","name":"Field notebook","kind":"product","quantity":2,"price_cents":4800}],"total_cents":9600,"created_at":"..."}]
```
exit: 0

### A-21
The owner reopens it.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan update 82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828 --status open --url http://127.0.0.1:18191
Request updated.
```
exit: 0

### A-22
The owner removes a follower.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan remove followers c828d6b93b6a --url http://127.0.0.1:18191 --json
{"id":"c828d6b93b6a","message":"Follower removed."}
```
exit: 0

### A-23
The owner removes a request.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan remove requests 82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828 --url http://127.0.0.1:18191 --json
{"id":"82f3e9c695dc6b8d1b11818d5701919e286de8d47f7c3eb3100c485f79e57828","message":"Request removed."}
```
exit: 0

### A-24
An unknown kind is refused before the server is asked.
```console
$ ARTISAN_PASSCODE=pass1 bashy artisan remove widgets c828d6b93b6a --url http://127.0.0.1:18191
```
exit: 1

### A-25
An unknown verb is refused.
```console
$ bashy artisan bogus --url http://127.0.0.1:18191
```
exit: 1

### A-27
Any caller reports a problem or a wish with `report`: it is filed in the owner's issue list for the app (on the owner's machine directly; from another host through the app's site MCP).
```console
$ BASHY_HOME=./.contract-home bashy artisan report "The artisan page is slow" --url http://127.0.0.1:18191 >/dev/null && BASHY_HOME=./.contract-home bashy todo list --app artisan --all --json | bashy jq -c 'select(.t == "node") | .attrs | {kind, title}'
{"kind":"bug","title":"The artisan page is slow"}
```
exit: 0

### A-26
Stop the server.
```console
$ kill $(cat .contract.pid) 2>/dev/null; rm -rf .contract.pid .contract-data .contract-home .contract-serve.log bin; echo stopped
stopped
```
exit: 0
