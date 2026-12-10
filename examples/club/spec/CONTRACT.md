# Club CLI contract (`CONTRACT.md`)

Behavioural contract for the club starter (`bashy club`), judged with
`bashy conform run spec/CONTRACT.md --dir . --fresh-home`, where `.` is the
club's source directory (from `bashy club source DIR`). It checks the starter
bar of the kb runbook `create-a-shapeable-app-from-a-brief`:
- every operation is a verb;
- reads take `--json`;
- the agent document `/club.json` (`dhnt.club/v1`) and the Today rows
  `/today.json` (`dhnt.today.app/v1`) are served;
- the caller's facet decides what it may do, and a refusal says how to fix it;
- an action returns a `dhnt.order/v1` receipt;
- adding with an `--id` it already holds adds nothing.

## How assertions are judged

- The steps run in order against one standalone server on
  `127.0.0.1:18194` and one data folder, `./.contract-data`. C-01 builds and
  starts the server and C-30 stops it.
- Every command passes `--url`, so no console registration is needed.
- The organizer signs in with `CLUB_PASSCODE`, the standalone form of the
  owner facet. A command without it calls as a visitor.
- `--json` output is compared structurally. `"..."` marks an open value, and
  `"...": "..."` lets an object carry extra keys. An object without it is
  **closed**: exactly the keys shown. Receipts, Today rows and organizer
  results are closed; the agent document and the organizer view are open.
- Event dates are relative to today, so they are open values. The sample
  event's id is bound as `{ID}`.
- Exit codes: `0` on success; `1` when the server refuses the request or the
  input is unusable (an unknown verb, kind, option or event).

## Verbs

The verb set is exactly:
- `install`, `source`, and `report TEXT [--kind bug|feature]`;
- `show`, `events`, `options [set|clear]`, `list KIND`, `today`;
- `join`, `rsvp`;
- `organizer`;
- `event add|update|remove`, `announcement add|update|remove`,
  `member add|update|remove`.

`install` and `source` are covered by `bashy-defaults` tests. Every other verb
has at least one assertion below.

### C-01
Build the starter and start a standalone server with a passcode; the visitor reads the agent document with `show --json`.
```console
$ rm -rf .contract-data .contract-home bin/club; GOWORK=off go build -o bin/club ./cmd/server && (CLUB_PASSCODE=pass1 ./bin/club -addr 127.0.0.1:18194 -data ./.contract-data >.contract-serve.log 2>&1 & echo $! >.contract.pid); for i in $(seq 1 50); do curl -sf http://127.0.0.1:18194/club.json >/dev/null && break; sleep 0.2; done
$ bashy club show --url http://127.0.0.1:18194 --json
{"schema":"dhnt.club/v1","name":"Riverside Morning Runners","members":0,"announcements":[],"events":[{"id":"{ID}","title":"Saturday 5 km","date":"...","time":"08:00","place":"Boathouse","capacity":20,"note":"All paces welcome.","going":0,"spots_left":20}],"options":[{"id":"open","label":"Only events with spots left"},{"id":"week","label":"Only events in the next 7 days"}],"you":{"facet":"visitor","can":{"announcements":"r","events":"r","members":"c","rsvps":"cud"},"perspective":"consumer"},"...":"..."}
```
exit: 0

### C-02
`events --json` lists the upcoming events with their ids.
```console
$ bashy club events --url http://127.0.0.1:18194 --json
[{"id":"{ID}","title":"Saturday 5 km","date":"...","time":"08:00","place":"Boathouse","capacity":20,"note":"All paces welcome.","going":0,"spots_left":20}]
```
exit: 0

### C-03
`options` lists the views the owner offers visitors (curated consumer shaping).
```console
$ bashy club options --url http://127.0.0.1:18194
open	Only events with spots left
week	Only events in the next 7 days
```
exit: 0

### C-04
`options set` keeps the visitor's choice in their own bashy home.
```console
$ bashy club options set open --url http://127.0.0.1:18194
Kept options open for bashy club show and events.
```
exit: 0

### C-05
An option the owner does not offer is refused.
```console
$ bashy club options set bogus --url http://127.0.0.1:18194
```
exit: 1

### C-06
`options clear` removes the visitor's choice.
```console
$ bashy club options clear --url http://127.0.0.1:18194
Cleared your options.
```
exit: 0

### C-07
A visitor reads events through `list`.
```console
$ bashy club list events --url http://127.0.0.1:18194 --json
[{"id":"{ID}","title":"Saturday 5 km","date":"...","time":"08:00","place":"Boathouse","capacity":20,"note":"All paces welcome.","going":0,"spots_left":20}]
```
exit: 0

### C-08
A visitor may not read members: the facet refuses.
```console
$ bashy club list members --url http://127.0.0.1:18194 --json
```
exit: 1

### C-09
A visitor's Today rows.
```console
$ bashy club today --url http://127.0.0.1:18194 --json
{"schema":"dhnt.today.app/v1","app":"Riverside Morning Runners","facet":"visitor","rows":[{"id":"events","title":"1 upcoming event","count":1,"next":"bashy club events"}]}
```
exit: 0

### C-10
A visitor joins.
```console
$ bashy club join --name Ana --contact ana@example.com --url http://127.0.0.1:18194
{"id":"...","joined":"...","message":"Welcome to Riverside Morning Runners, Ana.","name":"Ana"}
```
exit: 0

### C-11
A member answers an event and gets a `dhnt.order/v1` receipt.
```console
$ bashy club rsvp {ID} --contact ana@example.com --url http://127.0.0.1:18194
{"schema":"dhnt.order/v1","id":"...","kind":"rsvp","status":"going","created_at":"...","slot":"...","lines":[{"id":"{ID}","name":"Saturday 5 km","kind":"event","quantity":1,"price_cents":0}],"currency":"USD","total_cents":0}
```
exit: 0

### C-12
An RSVP to an event that does not exist is refused.
```console
$ bashy club rsvp nope --contact ana@example.com --url http://127.0.0.1:18194
```
exit: 1

### C-13
A visitor may not add events.
```console
$ bashy club event add "Sunday long run" --date 2030-01-06 --id sun1 --url http://127.0.0.1:18194 --json
```
exit: 1

### C-14
The organizer adds an event.
```console
$ CLUB_PASSCODE=pass1 bashy club event add "Sunday long run" --date 2030-01-06 --place Bridge --id sun1 --url http://127.0.0.1:18194 --json
{"message":"Event added.","result":{"id":"sun1","title":"Sunday long run","date":"2030-01-06","place":"Bridge","capacity":0}}
```
exit: 0

### C-15
Repeating the same add with the same `--id` adds nothing.
```console
$ CLUB_PASSCODE=pass1 bashy club event add "Sunday long run" --date 2030-01-06 --place Bridge --id sun1 --url http://127.0.0.1:18194 --json
{"message":"Already there.","result":{"id":"sun1","title":"Sunday long run","date":"2030-01-06","place":"Bridge","capacity":0}}
```
exit: 0

### C-16
The organizer updates an event.
```console
$ CLUB_PASSCODE=pass1 bashy club event update sun1 --capacity 5 --url http://127.0.0.1:18194 --json
{"message":"Event updated.","result":{"id":"sun1","title":"Sunday long run","date":"2030-01-06","place":"Bridge","capacity":5}}
```
exit: 0

### C-17
The organizer adds an announcement.
```console
$ CLUB_PASSCODE=pass1 bashy club announcement add "Route changed" --id a1 --url http://127.0.0.1:18194 --json
{"message":"Announced.","result":{"id":"a1","text":"Route changed","at":"..."}}
```
exit: 0

### C-18
The organizer updates an announcement.
```console
$ CLUB_PASSCODE=pass1 bashy club announcement update a1 "Route changed again" --url http://127.0.0.1:18194 --json
{"message":"Announcement updated.","result":{"id":"a1","text":"Route changed again","at":"..."}}
```
exit: 0

### C-19
The organizer adds a member.
```console
$ CLUB_PASSCODE=pass1 bashy club member add --name Cleo --contact cleo@example.com --url http://127.0.0.1:18194 --json
{"message":"Welcome to Riverside Morning Runners, Cleo.","result":{"id":"...","name":"Cleo","contact":"cleo@example.com","joined":"..."}}
```
exit: 0

### C-20
The organizer reads members.
```console
$ CLUB_PASSCODE=pass1 bashy club list members --url http://127.0.0.1:18194 --json
[{"id":"...","name":"Ana","contact":"ana@example.com","joined":"..."},{"id":"...","name":"Cleo","contact":"cleo@example.com","joined":"..."}]
```
exit: 0

### C-21
The organizer reads RSVPs, each with its receipt.
```console
$ CLUB_PASSCODE=pass1 bashy club list rsvps --url http://127.0.0.1:18194 --json
[{"event":"{ID}","member":"...","receipt":{"schema":"dhnt.order/v1","id":"...","kind":"rsvp","status":"going","created_at":"...","slot":"...","lines":[{"id":"{ID}","name":"Saturday 5 km","kind":"event","quantity":1,"price_cents":0}],"currency":"USD","total_cents":0}}]
```
exit: 0

### C-22
The owner's Today rows.
```console
$ CLUB_PASSCODE=pass1 bashy club today --url http://127.0.0.1:18194 --json
{"schema":"dhnt.today.app/v1","app":"Riverside Morning Runners","facet":"owner","rows":[{"id":"events","title":"2 upcoming events, 1 going","count":2,"next":"bashy club organizer"},{"id":"members","title":"2 members","count":2,"next":"bashy club list members"}]}
```
exit: 0

### C-23
The organizer view lists members, events with attendees, and announcements.
```console
$ CLUB_PASSCODE=pass1 bashy club organizer --url http://127.0.0.1:18194 --json
{"schema":"dhnt.club.organizer/v1","name":"Riverside Morning Runners","members":"...","events":"...","announcements":"...","...":"..."}
```
exit: 0

### C-31
The organizer is on the producer side of the club: the agent document says so.
```console
$ curl -s -u organizer:pass1 http://127.0.0.1:18194/club.json | bashy jq -c .you
{"can":{"announcements":"crud","events":"crud","members":"crud","rsvps":"crud"},"facet":"owner","perspective":"producer"}
```
exit: 0

### C-32
Any caller gets a view composed on the fly from the agent document, with no page of its own: the title, the caller's side, and each list as a table.
```console
$ bashy show-app club --view -- --url http://127.0.0.1:18194 | head -3
# Riverside Morning Runners

You: **visitor**, consumer side; may announcements r, events r, members c, rsvps cud
```
exit: 0

### C-33
A third party through a registered command: `announcement add --notify` hands the text to `club-notify`, whose Bash# Go fence posts it to the team-chat webhook (a local fake here).
```console
$ GOWORK=off go build -o .contract-webhook spec/fakes/webhook.go && (./.contract-webhook -addr 127.0.0.1:18195 -out .contract-webhook.json >/dev/null 2>&1 & echo $! >.contract-webhook.pid); for i in $(seq 1 100); do curl -s -o /dev/null http://127.0.0.1:18195/ && break; sleep 0.2; done; CLUB_PASSCODE=pass1 CLUB_NOTIFY_WEBHOOK=http://127.0.0.1:18195/hook bashy club announcement add "Track night moved" --id a2 --notify --url http://127.0.0.1:18194 >/dev/null 2>&1; cat .contract-webhook.json; kill $(cat .contract-webhook.pid) 2>/dev/null; rm -f .contract-webhook.pid .contract-webhook
{"text":"*Riverside Morning Runners*: Track night moved"}
```
exit: 0

### C-34
Without a webhook the announcement is still made, and the notify failure is loud: the add exits 1 naming the fix, and the announcement is there.
```console
$ CLUB_PASSCODE=pass1 env -u CLUB_NOTIFY_WEBHOOK bashy club announcement add "Spare shoes at the boathouse" --id a3 --notify --url http://127.0.0.1:18194 >/dev/null 2>.contract-notify.err; echo "exit $?"; grep -c "did not deliver it" .contract-notify.err; bashy club show --url http://127.0.0.1:18194 --json | bashy jq -r '[.announcements[].id] | index("a3") != null'; rm -f .contract-notify.err
exit 1
1
true
```
exit: 0

### C-35
Any caller reports a problem or a wish with `report`: it is filed in the owner's issue list for the app, deduplicated by its text, with the caller's tier (the feedback loop's intake; from another host the same verb reaches the owner through the app's site MCP).
```console
$ BASHY_HOME=./.contract-home bashy club report "RSVP page is slow" --url http://127.0.0.1:18194 && BASHY_HOME=./.contract-home bashy todo list --app club --all --json | bashy jq -c 'select(.t == "node") | .attrs | {id, kind, title}'
fb-42c83f74b3c5
{"id":"fb-42c83f74b3c5","kind":"bug","title":"RSVP page is slow"}
```
exit: 0

### C-24
The organizer updates a member.
```console
$ CLUB_PASSCODE=pass1 bashy club member update $(CLUB_PASSCODE=pass1 bashy club list members --url http://127.0.0.1:18194 --json | bashy jq -r '.[] | select(.name == "Cleo") | .id') --name "Cleo B" --url http://127.0.0.1:18194 --json
{"message":"...","result":{"id":"...","name":"Cleo B","contact":"cleo@example.com","joined":"..."}}
```
exit: 0

### C-25
The organizer removes a member.
```console
$ CLUB_PASSCODE=pass1 bashy club member remove $(CLUB_PASSCODE=pass1 bashy club list members --url http://127.0.0.1:18194 --json | bashy jq -r '.[] | select(.name == "Cleo B") | .id') --url http://127.0.0.1:18194 --json
{"message":"...","result":{"id":"..."}}
```
exit: 0

### C-26
The organizer removes an announcement.
```console
$ CLUB_PASSCODE=pass1 bashy club announcement remove a1 --url http://127.0.0.1:18194 --json
{"message":"...","result":{"id":"a1"}}
```
exit: 0

### C-27
The organizer removes an event with its RSVPs.
```console
$ CLUB_PASSCODE=pass1 bashy club event remove sun1 --url http://127.0.0.1:18194 --json
{"message":"Event removed with its RSVPs.","result":{"id":"sun1"}}
```
exit: 0

### C-28
An unknown verb is refused.
```console
$ bashy club bogus --url http://127.0.0.1:18194
```
exit: 1

### C-29
An unknown kind is refused before the server is asked.
```console
$ bashy club list widgets --url http://127.0.0.1:18194
```
exit: 1

### C-30
Stop the server.
```console
$ kill $(cat .contract.pid) 2>/dev/null; rm -rf .contract.pid .contract-data .contract-home .contract-webhook.json .contract-serve.log bin; echo stopped
stopped
```
exit: 0
