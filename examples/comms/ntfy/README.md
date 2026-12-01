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
  --token-secret ntfy/host/token --sender member-phone
```

For an authenticated ntfy server, store the host bearer token with
`bashy secret set ntfy/host/token` using the vault prompt or stdin.
`setup` keeps its progress and `doctor --json` checks topic read access.
Subscribe to the alert topic in the official ntfy app, then run
`bashy ntfy setup --confirm-subscribed`. Subscribe to the reply topic as
well if you want acknowledgements or want to publish `/meet ROOM TEXT` from
the client. `--base-url` points to the portal that serves the reference
handoff at `/comms/c/<ref>`.

For instant push on iOS, configure `upstream-base-url: https://ntfy.sh` on
your self-hosted server. The upstream relay forwards a wake-up with a message ID
and topic hash. The phone fetches the content directly from your server.
[ntfy relay configuration](https://docs.ntfy.sh/config/#ios-instant-notifications)

## Quick actions and pairing

A public topic can deliver alerts. For two-way actions, use HTTPS and
configure ntfy with `auth-default-access: deny-all`. Give the host service
account read/write on the route topics. Give the phone member read access to
alerts and read/write on that member's reply topic. Reserve both topics for the
same member. ntfy events do not identify their publishers, so Bashy binds
the reply topic to the configured sender and ignores sender tags.
[ntfy access control](https://docs.ntfy.sh/config/#access-control)

Generate a **separate** token for an ntfy account with write access only to the
reply topic. Store it in the Bashy vault and pass it to the V10 delivery process
as `NTFY_ACTION_TOKEN`, for example using `bashy secret exec
ntfy/phone-action/token=NTFY_ACTION_TOKEN -- bashy notify ...`. The HTTP action
must carry that credential so a phone can post back. Everyone who can read the
alert can recover it, including from the server's cache. Keep alert readers
restricted to the intended member and trusted host. The host token stays on
the host. Without the action token, approval alerts can still carry **Open**.

```sh
bashy ntfy listen --json
# One-time pairing: send a quick action from the phone and read its pair code.
bashy app pair approve CODE --allow approve,control
```

Meet uses the pairing grant to process `/approve ID` and `/deny ID` with the
`approve` scope and `/meet ROOM TEXT` with the `control` scope. Use only the
scopes the member needs. The listener returns short acknowledgements to the
reply topic. An unpaired member gets a pairing code from Meet. Rejected
pairings remain blocked. Quick actions run without a model call.

ntfy allows three actions per notification. Approval alerts use **Approve**,
**Deny**, and **Open** when configured. On other alerts, `send --capsule` or
`send --copy-text` can add a redacted **Copy** action in the Android app and ntfy
web app where supported. Use **Open** for the browser handoff on iOS.
[ntfy action buttons](https://docs.ntfy.sh/publish/#action-buttons)

## Compose and shape

```sh
bashy ntfy --skill
bashy ntfy --contract
bashy ntfy poll --once --since 10m --json
bashy ntfy poll --once --json | bashy --bashsharp examples/comms/lib/listen.bsh --channel ntfy --json
```

`poll` reads the ntfy JSON subscription and writes feed envelopes as JSONL.
`listen` composes the poller with the Meet router. Use one listener per reply
topic and a separate `NTFY_STATE_DIR` for independent consumers. To check
registration and the route with a local fake server, run
`GOWORK=off go -C examples/comms test -v ./...` on a gate host.

Edit `presets.json` or use `NTFY_PRESETS_FILE` for action labels and templates,
priority and tags, and kind-to-topic routing. Set `NTFY_HOOKS_FILE` for the
`ntfy_shape_topic`, `ntfy_shape_priority`, `ntfy_shape_tags`, and
`ntfy_shape_actions` hooks. The listener also accepts `LISTEN_HOOKS_FILE` for
`listen_allow_sender` and `listen_format_reply`.
