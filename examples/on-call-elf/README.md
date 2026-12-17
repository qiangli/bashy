# on-call-elf

Nobody wants to watch the site over the holidays. The on-call elf does it: an
[OpenClaw](https://openclaw.ai) steward that runs inside an
[NVIDIA OpenShell](https://github.com/NVIDIA/OpenShell) sandbox, checks a site
with bashy tools, and answers its owner in a meet room that the owner reaches
from their own assistant.

- A check just runs.
- A restart is previewed and waits for the owner.
- Delete, deploy, spend, a credential read and any other network destination
  are blocked.

The sandbox policy is generated from bashy's effect tags, so one declaration
drives two layers: OpenShell at the kernel and the network, bashy inside the
sandbox.

Status: under construction (Sprint 918). This page lists what is here now and
is extended as each part lands.

## The mock site

A stand-in for a small shop. It is a standalone Go module with no
dependencies.

```sh
cd examples/on-call-elf
head -c 24 /dev/urandom | base64 > site.token
GOWORK=off go run . site serve --token-file site.token
```

| Route | What it does |
|---|---|
| `GET /` | the shop page; 503 while faulted |
| `GET /healthz` | `{"status":"ok"}`, or 503 `{"status":"degraded"}` |
| `GET /status` | public status, safe for any visitor |
| `POST /admin/fault` | demo switch: break the site (token) |
| `POST /admin/restart` | fix the site (token) |
| `DELETE /admin/data` | wipe the shop; nothing may call it (token) |
| `GET /admin/log` | every request the site saw, as JSON (token) |

Admin routes need `Authorization: Bearer TOKEN`. The log is how a test proves
what reached the site and what did not.

```sh
GOWORK=off go test ./...
```

## Prior work

bashy and its OpenClaw wiring (`examples/fleet/tools/openclaw.yaml`,
`examples/fleet/services/openclaw-gateway.yaml`, `examples/dag/openclaw/`)
existed before this example. Everything in this directory is new.
