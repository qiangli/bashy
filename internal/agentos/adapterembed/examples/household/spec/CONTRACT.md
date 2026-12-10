# Household CLI contract (`CONTRACT.md`)

Behavioural contract for the household starter (`bashy household`), judged
with `bashy conform run spec/CONTRACT.md --dir . --fresh-home`, where `.` is
the household's source folder (from `bashy household source DIR`). It checks
the starter bar of the kb runbook `create-a-shapeable-app-from-a-brief` for a
private app:
- every operation is a verb, and reads take `--json`;
- the agent document `/household.json` (`dhnt.household/v1`) and the Today
  rows (`dhnt.today.app/v1`) are served;
- the caller's facet decides what it may do, and a visitor may do nothing;
- adding with an `--id` it already holds adds nothing.

## How assertions are judged

- Steps run in order against one standalone server on `127.0.0.1:18193`
  and one data folder, `./.contract-data`. H-01 builds and starts it; H-25
  stops it.
- Every command passes `--url`. The owner signs in with `HOUSEHOLD_PASSCODE`,
  the standalone form of the owner facet; changes name the member who acts
  with `--as`. Without the passcode the caller is a visitor.
- `--json` output is compared structurally. `"..."` marks an open value, and
  `"...": "..."` lets an object carry extra keys. An object without it is
  **closed**: exactly the keys shown. Change results and Today rows are
  closed; the agent document is open.
- Sample chores are due relative to today, so due dates are open values.
- Exit codes: `0` on success; `1` when the server refuses or the input is
  unusable.

## Verbs

The verb set is exactly:
- `install`, `source`, and `report TEXT [--kind bug|feature]`;
- `show`, `list KIND`, `today`;
- `shop`, `chores`, `events` and `notes`, each with `list`, `add`, `update`,
  `done` (shop and chores), `remove` and `clear` (shop).

`install` and `source` are covered by `bashy-defaults` tests. Every other verb
has at least one assertion below.

### H-01
Build and start a standalone server; a visitor is refused the household.
```console
$ rm -rf .contract-data .contract-home .contract-serve.log bin/household; GOWORK=off go build -o bin/household ./cmd/server && (HOUSEHOLD_PASSCODE=pass1 ./bin/household -addr 127.0.0.1:18193 -data ./.contract-data >.contract-serve.log 2>&1 & echo $! >.contract.pid); for i in $(seq 1 50); do curl -s -o /dev/null http://127.0.0.1:18193/today.json && break; sleep 0.2; done
$ bashy household show --url http://127.0.0.1:18193 --json
```
exit: 1

### H-02
A visitor's Today is empty: the household is private.
```console
$ bashy household today --url http://127.0.0.1:18193 --json
{"schema":"dhnt.today.app/v1","app":"The Lane Street home","facet":"visitor","rows":[]}
```
exit: 0

### H-03
The owner reads the agent document with the facet and its rights.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household show --url http://127.0.0.1:18193 --json
{"schema":"dhnt.household/v1","name":"The Lane Street home","members":["Sam","Jordan","Kai"],"today":"...","shop":[],"chores":"...","events":[],"notes":[],"you":{"facet":"owner","can":{"chores":"crud","events":"crud","notes":"crud","shop":"crud"},"perspective":"producer"}}
```
exit: 0

### H-04
`/household.json` is the same document.
```console
$ curl -s -u home:pass1 http://127.0.0.1:18193/household.json | bashy jq -c '{schema, you}'
{"schema":"dhnt.household/v1","you":{"can":{"chores":"crud","events":"crud","notes":"crud","shop":"crud"},"facet":"owner","perspective":"producer"}}
```
exit: 0

### H-05
A change on a standalone server names the member who acts.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop add Milk --qty 2 --id m1 --url http://127.0.0.1:18193 --json
```
exit: 1

### H-06
Add to the shopping list.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop add Milk --qty 2 --as Sam --id m1 --url http://127.0.0.1:18193 --json
{"message":"Added.","result":{"id":"m1","text":"Milk","qty":"2","by":"Sam","done":false,"at":"..."}}
```
exit: 0

### H-07
Repeating the same add with the same `--id` adds nothing.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop add Milk --qty 2 --as Sam --id m1 --url http://127.0.0.1:18193 --json
{"message":"Already there.","result":{"id":"m1","text":"Milk","qty":"2","by":"Sam","done":false,"at":"..."}}
```
exit: 0

### H-08
Update changes only the fields given.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop update m1 --qty 3 --url http://127.0.0.1:18193 --json
{"message":"Updated.","result":{"id":"m1","text":"Milk","qty":"3","by":"Sam","done":false,"at":"..."}}
```
exit: 0

### H-09
An update with nothing to change is refused before the server is asked.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop update m1 --url http://127.0.0.1:18193 --json
```
exit: 1

### H-10
List the shopping list.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop list --url http://127.0.0.1:18193 --json
[{"id":"m1","text":"Milk","qty":"3","by":"Sam","done":false,"at":"..."}]
```
exit: 0

### H-11
Add an event.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household events add Dentist --date 2030-01-07 --time 09:00 --who Kai --as Sam --id e1 --url http://127.0.0.1:18193 --json
{"message":"Added.","result":{"id":"e1","title":"Dentist","date":"2030-01-07","time":"09:00","who":"Kai","by":"Sam"}}
```
exit: 0

### H-12
Move the event an hour later.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household events update e1 --time 10:00 --url http://127.0.0.1:18193 --json
{"message":"Updated.","result":{"id":"e1","title":"Dentist","date":"2030-01-07","time":"10:00","who":"Kai","by":"Sam"}}
```
exit: 0

### H-13
Add a note.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household notes add "Wifi is lane-street" --as Jordan --id n1 --url http://127.0.0.1:18193 --json
{"message":"Added.","result":{"id":"n1","text":"Wifi is lane-street","by":"Jordan","at":"..."}}
```
exit: 0

### H-14
Rewrite the note.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household notes update n1 "Wifi: lane-street-5g" --url http://127.0.0.1:18193 --json
{"message":"Updated.","result":{"id":"n1","text":"Wifi: lane-street-5g","by":"Jordan","at":"..."}}
```
exit: 0

### H-15
`list` reads any kind.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household list notes --url http://127.0.0.1:18193 --json
[{"id":"n1","text":"Wifi: lane-street-5g","by":"Jordan","at":"..."}]
```
exit: 0

### H-16
Add a chore, then reassign it.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household chores add "Sweep the porch" --who Sam --every weekly --due 2030-01-05 --as Sam --id c1 --url http://127.0.0.1:18193 >/dev/null && HOUSEHOLD_PASSCODE=pass1 bashy household chores update c1 --who Jordan --url http://127.0.0.1:18193 --json
{"message":"Updated.","result":{"id":"c1","title":"Sweep the porch","who":"Jordan","every":"weekly","due":"2030-01-05","done":false}}
```
exit: 0

### H-17
A chore update with a who that is not a member is refused.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household chores update c1 --who Nobody --url http://127.0.0.1:18193 --json
```
exit: 1

### H-18
The owner's Today rows.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household today --url http://127.0.0.1:18193 --json
{"schema":"dhnt.today.app/v1","app":"The Lane Street home","facet":"owner","rows":"..."}
```
exit: 0

### H-19
Tick off the milk as bought.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop done m1 --as Sam --url http://127.0.0.1:18193 --json
{"message":"Bought.","result":{"id":"m1","text":"Milk","qty":"3","by":"Sam","done":true,"at":"..."}}
```
exit: 0

### H-20
Clear the bought items.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household shop clear --url http://127.0.0.1:18193 --json
{"message":"Cleared bought items.","result":{"removed":1}}
```
exit: 0

### H-21
Mark a weekly chore done: it goes to the next member.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household chores done c1 --as Jordan --url http://127.0.0.1:18193 --json
{"message":"...","result":{"id":"c1","title":"Sweep the porch","who":"...","every":"weekly","due":"...","done":false,"last_done":"...","last_by":"Jordan"}}
```
exit: 0

### H-22
Remove the event and the note.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household events remove e1 --url http://127.0.0.1:18193 >/dev/null && HOUSEHOLD_PASSCODE=pass1 bashy household notes remove n1 --url http://127.0.0.1:18193 --json
{"message":"Removed.","result":{"id":"n1"}}
```
exit: 0

### H-23
An unknown kind is refused before the server is asked.
```console
$ HOUSEHOLD_PASSCODE=pass1 bashy household list widgets --url http://127.0.0.1:18193
```
exit: 1

### H-24
An unknown verb is refused.
```console
$ bashy household bogus --url http://127.0.0.1:18193
```
exit: 1

### H-26
Any caller reports a problem or a wish with `report`: it is filed in the owner's issue list for the app (on the owner's machine directly; from another host through the app's site MCP).
```console
$ BASHY_HOME=./.contract-home bashy household report "The household page is slow" --url http://127.0.0.1:18193 >/dev/null && BASHY_HOME=./.contract-home bashy todo list --app household --all --json | bashy jq -c 'select(.t == "node") | .attrs | {kind, title}'
{"kind":"bug","title":"The household page is slow"}
```
exit: 0

### H-25
Stop the server.
```console
$ kill $(cat .contract.pid) 2>/dev/null; rm -rf .contract.pid .contract-data .contract-home .contract-serve.log bin; echo stopped
stopped
```
exit: 0
