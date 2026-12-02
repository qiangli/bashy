# ntfy phone delivery for Bashy bell alerts

The ntfy route sends a single-line subject of up to 256 UTF-8 bytes. It accepts
the same subject-only events and `NTFY_URL` / `NTFY_TOPIC` settings as the
agent-hub ntfy sink. V10 probes `bashy ntfy status --json` for a boolean
`configured`, then writes one JSON object to `bashy ntfy send --json`. The
object carries `subject`, `kind`, `ref` (`meet:ROOM` or `approval:ID`), and
optional `approve_id`. A successful HTTP publish returns
`{"ok":true,"state":"sent",...}`.

## Install and subscribe

Use Bashy and curl on the host. The route uses ntfy's HTTP API and adds no Go
dependencies or bundled server. Run the registration script again whenever you
move its directory.

```sh
bashy examples/comms/ntfy/register.sh
bashy ntfy setup --server https://ntfy.example.com --topic member-alerts \
  --reply-topic member-replies --base-url https://portal.example.com \
  --token-secret ntfy/host/token
```

For an authenticated ntfy server, store the host bearer token with
`bashy secret set ntfy/host/token` using the vault prompt or stdin.
`setup` keeps its progress and `doctor --json` checks topic read access.
Subscribe to the alert topic in the official ntfy app, then run
`bashy ntfy setup --confirm-subscribed`. Subscribe to the reply topic as
well if you want the listener's replies. `--base-url` points to the portal
that serves the signed-in reference handoff at `/comms/c/<ref>`.

For instant push on iOS, configure `upstream-base-url: https://ntfy.sh` on
your self-hosted server. The upstream relay forwards a wake-up with a message ID
and topic hash. The phone fetches the content directly from your server.
[ntfy relay configuration](https://docs.ntfy.sh/config/#ios-instant-notifications)

## Quick actions

ntfy is a delivery route. An ntfy event names a topic and no publisher, and
every account that can read a topic sees the whole notification, including
its actions and the server's cached copy. A notification therefore carries no
credential, and a tap or a message on a topic never settles a request.
[ntfy access control](https://docs.ntfy.sh/config/#access-control)

Approval alerts use three `view` actions: **Approve**, **Deny** and **Open**.
Each opens the handoff page for that request, `/comms/c/approval%3AID` on the
portal. The member signs in there and the portal records the decision for that
member and that request. The `#decision=approve` or `#decision=deny` fragment
tells the page which button was tapped. It stays in the browser and decides
nothing. Without `--base-url` an approval alert is delivered with its subject
and no actions.

`send` refuses a preset or hook that adds an HTTP request action, headers,
URL credentials, or the value of `NTFY_TOKEN`. The host token authenticates
the publish request and stays on the host.

```sh
bashy ntfy listen --json
```

The listener reads the reply topic. For `/approve ID`, `/deny ID` or
`/meet ROOM TEXT` it replies on that topic with the same handoff and reports
`state: handoff`. It does not call Meet, because several members can share a
private topic and any of them could have written the message. It ignores other
text. Use ntfy access control to keep alert subjects among the intended
readers. It does not identify a member.

ntfy allows three actions per notification. On other alerts, `send --capsule`
or `send --copy-text` can add a redacted **Copy** action in the Android app and
ntfy web app where supported. Use **Open** for the browser handoff on iOS.
[ntfy action buttons](https://docs.ntfy.sh/publish/#action-buttons)

## Compose and shape

```sh
bashy ntfy --skill
bashy ntfy --contract
bashy ntfy poll --once --since 10m --json
bashy ntfy poll --once --json | bashy --bashsharp examples/comms/lib/listen.bsh --channel ntfy --json
```

`poll` reads the ntfy JSON subscription and writes feed envelopes as JSONL.
Envelopes carry `transport_authenticated: false` and the sender
`ntfy-topic:TOPIC`. `listen` composes the poller with the comms router, which
sends authenticated channels to Meet and answers ntfy with the handoff. Use
one listener per reply topic and a separate `NTFY_STATE_DIR` for independent consumers. To check
registration and the route with a local fake server, run
`GOWORK=off go -C examples/comms test -v ./...` on a gate host.

Edit `presets.json` or use `NTFY_PRESETS_FILE` for action labels and templates,
priority and tags, and kind-to-topic routing. Set `NTFY_HOOKS_FILE` for the
`ntfy_shape_topic`, `ntfy_shape_priority`, `ntfy_shape_tags`, and
`ntfy_shape_actions` hooks. Actions are limited to `view` and `copy`. The
listener also accepts `LISTEN_HOOKS_FILE` for
`listen_allow_sender` and `listen_format_reply`.
