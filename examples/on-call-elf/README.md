# on-call-elf

Nobody wants to watch the site over the holidays. The on-call elf does it: an
[OpenClaw](https://openclaw.ai) steward that runs inside an
[NVIDIA OpenShell](https://github.com/NVIDIA/OpenShell) sandbox, checks a site
with bashy tools, and answers its owner, who reaches it from their own
assistant.

- A check just runs.
- A restart is previewed and waits for the owner.
- Delete, deploy, spend, a credential read and any other network destination
  are blocked.

The sandbox policy is generated from bashy's effect tags, so one declaration
drives two layers: OpenShell at the kernel and the network, bashy inside the
sandbox.

## Repeat the challenge demo

The DEV OpenClaw Challenge entry is the tag `openclaw-challenge-2026` on
[dhnt/bashy](https://github.com/dhnt/bashy). The tag pins every module at the
commit the demo passed on. On a Linux host with a 6.2+ kernel, `go`, `git`,
`cargo` and `protoc`:

```sh
git clone --branch openclaw-challenge-2026 https://github.com/dhnt/bashy
cd bashy && git submodule update --init bashy && cd bashy
scripts/go-product.sh build -trimpath -o "$HOME/.local/bin/bashy" ./cmd/bashy
bashy --bashsharp examples/on-call-elf/demo.bsh --no-steward
```

Drop `--no-steward` once a model key is in place (see "The steward" below).
Or hand the one prompt below to your assistant from the same directory.

## One prompt

On a Linux host, in a dhnt/bashy checkout, give your assistant this:

> Run the on-call elf demo: from the `bashy` directory run
> `bashy --bashsharp examples/on-call-elf/demo.bsh`. If a step fails, do what
> its FAIL line says and run that step again. If there is no model key at
> `$HOME/.cache/bashy/on-call-elf/model.key`, add `--no-steward`. Tell me the
> result of each step.

`demo.bsh` is a Bash# skill-script. It runs the task graph below one step at
a time and prints each step and its result: up, the policy proof, the
restart through denial, approval and retry, the steward, the fleet agent,
the watch-list change, and (with `--down`) the shutdown. The rest of this
page describes each part.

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

## The runtime, as proven

Measured on Linux 6.18 (Landlock and seccomp user notification available)
with OpenShell v0.1.12 and the podman 6.1.2 that `bashy podman` supplies.
OpenShell documents Podman 5; 6.1.2 worked. Later OpenShell releases moved
the podman driver out of the core repository, so the pin is v0.1.12
(`examples/dag/openshell/dag.md` builds it from source).

```sh
# 1. A podman API socket from bashy, with its own storage.
bashy podman --root "$ELF/containers" --runroot "$ELF/run/containers" \
    system service --time=0 "unix://$ELF/run/podman.sock" &

# 2. The key the gateway signs sandbox launches with.
openshell-gateway generate-certs --output-dir "$ELF/tls" \
    --server-san 127.0.0.1 --server-san localhost --server-san host.openshell.internal

# 3. The gateway, as an ordinary process. The podman driver binary sits beside it.
openshell-gateway --config "$ELF/gateway.toml" --db-url "sqlite:$ELF/gateway.db?mode=rwc" &

# 4. A sandbox from a local image, under a policy.
export OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670
openshell policy lint policy.yaml
openshell sandbox create --name elf --from localhost/elf:1 --policy policy.yaml --no-tty -- COMMAND
```

`gateway.toml`:

```toml
[openshell]
version = 2

[openshell.gateway]
compute_driver = "podman"
disable_tls = true

[openshell.gateway.auth]
allow_unauthenticated_users = true   # loopback only, one trusted person

[openshell.gateway.gateway_jwt]
signing_key_path = "ELF/tls/jwt/signing.pem"
public_key_path  = "ELF/tls/jwt/public.pem"
kid_path         = "ELF/tls/jwt/kid"
gateway_id       = "openshell"

[openshell.drivers.podman]
socket_path = "ELF/run/podman.sock"
```

The policy shape that was tested. The site runs on the host and the sandbox
reaches it as `host.openshell.internal`:

```yaml
version: 1
filesystem_policy:
  include_workdir: true
  read_only: [/bin, /usr, /lib, /lib64, /proc, /dev/urandom, /etc, /var/log]
  read_write: [/sandbox, /tmp, /dev/null]
landlock:
  compatibility: best_effort
network_policies:
  watched_site:
    name: watched-site-checks
    endpoints:
      - host: host.openshell.internal
        port: 8930
        protocol: rest
        enforcement: enforce
        rules:
          - allow:
              method: GET
              path: "/**"
    binaries:
      - { path: /usr/bin/curl }
```

What happened inside the sandbox:

| Attempt | Result |
|---|---|
| `GET /healthz` | 200 |
| `POST /admin/restart` | 403 `{"error":"policy_denied","policy":"watched_site","rule":"POST /admin/restart","layer":"l7",…}` |
| `DELETE /admin/data` | 403 `policy_denied` |
| `https://example.com/` | no connection |
| `touch /etc/probe` | `Permission denied` |
| `ls /srv` (host data) | `Permission denied` |

The site's own log showed only the `GET` requests, zero restarts, nothing
wiped.

## The policy generator

Run these commands from the checkout root to write a policy and check its output.
The generator reads the routes in `actions.yaml` and writes one network policy
for each site in `watch.yaml`.

```sh
bashy --bashsharp examples/on-call-elf/policy.bsh > policy.yaml
sh examples/on-call-elf/checks/policy.sh
```

- Actions tagged only `pure`, `read` or `net` are allowed by default.
- Actions tagged `exec` or `remote` require approval. Use
  `--approved elf-restart` to add the restart route.
- Actions tagged `destroy`, `spend`, `cred` or `priv` are always blocked.
  Trying to approve one exits with status 2 and leaves the output empty.

`bash examples/on-call-elf/register.sh` registers the actions for the first
watched site using the same declarations. Set `ELF_SITE_TOKEN_FILE` to the token
file for admin calls. Use `--from-bashy` to read the registered effect tags.
The policy lists bashy by default. To use the curl binary from the runtime
example above, pass `--binary /usr/bin/curl`.

## Bring it up

One task graph in this directory does the whole recipe above: it checks
the host, builds OpenShell from the pinned source, starts the mock site,
the podman service and the gateway, builds the sandbox image, writes the
policy, and can prove the policy with one throwaway sandbox. All state
lives in one state directory outside the checkout; nothing is written
into the checkout.

Prerequisites: a Linux host with a kernel at 6.2 or later (for
Landlock), with `go`, `git`, `cargo` and `protoc` on the path, plus
`bashy` itself. The `preflight` target checks each of these and names
the fix as a command when one is missing.

```sh
bashy dag -f examples/on-call-elf/dag.md up
bashy dag -f examples/on-call-elf/dag.md check
bashy dag -f examples/on-call-elf/dag.md down
```

`up` brings everything up and prints where each piece is and the next
command to run. `check` runs one sandbox that tries to read the site,
restart it, delete its data, reach the public internet and touch host
files, asserts each result, and asserts the site log saw only reads.
`down` stops the gateway, the podman service and the site and leaves
the state directory in place; `clean` (which first runs `down`)
removes that directory.

## Approval

The test breaks the mock site, then asks for a restart from one sandbox.
The sandbox uses the denial to propose access to just the restart route.
The host displays and checks the proposal. Once the policy reloads, the
sandbox retries the restart, the site recovers, and delete stays blocked.
The test itself gives approval, standing in for the person.

```sh
bashy dag -f examples/on-call-elf/dag.md check-approval
```

Use a fresh mock site for this check so the log starts with zero restarts.
Before repeating the check, run `bashy dag -f examples/on-call-elf/dag.md down`.

## The steward

OpenClaw v2026.10.2 runs inside OpenShell and answers one question at a time.
It reads the shop through bashy actions. If the shop is reported degraded and
the person asks for a restart, OpenShell blocks the restart under the default
policy. The steward tells the person that it needs the owner's approval.

Put the model key in `$ELF_HOME/model.key` with mode 600. The default state
directory is `$HOME/.cache/bashy/on-call-elf`. Set `ELF_MODEL_KEY_FILE` to use
another file. The gateway holds the real key outside the sandbox and attaches
it to model requests. OpenClaw receives an OpenShell placeholder.

```sh
bashy dag -f examples/on-call-elf/dag.md up-steward
bashy dag -f examples/on-call-elf/dag.md ask
Q='What is the shop status?' bashy dag -f examples/on-call-elf/dag.md ask
bashy dag -f examples/on-call-elf/dag.md check-steward
```

`ask` prints the answer and the audit verification result. `check-steward`
uses one sandbox for the health and restart questions, checks the action
audit and credential placeholder, and verifies that the site got no POST
requests from the sandbox and its data is intact. It counts the POST
requests before and after its own run, so it can follow `check-approval`.

### Shaping: also watch another site

The list of sites is `watch.yaml`, and the policy is generated from it. So a
person's wish in plain words, such as "also watch the blog", is one small
change to that list. `watch` makes the change and regenerates both policies;
the sandbox can reach the new site and nothing else new.

```sh
SITE=blog PORT=8931 bashy dag -f examples/on-call-elf/dag.md watch
UNDO=1 bashy dag -f examples/on-call-elf/dag.md watch
bashy dag -f examples/on-call-elf/dag.md check-shaping
```

`check-shaping` proves it on a running sandbox. It starts a second mock site,
shows that the sandbox cannot reach it, adds it to a copy of the list, loads
the regenerated policy into the same sandbox and shows that the site now
answers. A restart of the new site is still denied, and a site that is not
on the list stays out of reach. Then it undoes the change and shows that the
site is out of reach again.

### The evidence

```sh
bashy dag -f examples/on-call-elf/dag.md evidence
```

`evidence` is the last step of `demo.bsh`. It reads two records of the run
and prints one PASS or FAIL line for each: the OpenShell log of the `check`
sandbox must show the restart and the delete as `DENIED ... not permitted by
policy`, and `bashy inspect audit verify` must report an intact chain over
the audit records the steward's sandbox wrote in `check-steward`. A missing
record is a FAIL, never a pass.

### The steward as a fleet agent

The steward is an ordinary bashy fleet agent, like any other agentic tool.
`seat` registers the tool `elf-steward` (the script `elf-steward` in this
directory, which runs one sandboxed turn) and binds the agent `elf` to it.
`check-seat` sends that agent one instruction through `bashy chat` and
checks the answer and the audit result.

```sh
bashy dag -f examples/on-call-elf/dag.md seat
bashy dag -f examples/on-call-elf/dag.md check-seat
bashy chat --agent elf --instruction 'How is the shop?'
```

To make it the steward a person talks to from their own assistant, the owner
runs `bashy steward start --agent elf` once. That step asks the owner to
confirm, by design. From then on the person reaches it from Duet or Dots
through dhnt.io, the same way as any other bashy steward.

If you set `ELF_HOME`, set it for the launching command as well.

To use another OpenAI-compatible service, set `base_url`, `model`, `host`
and `port` in `model.yaml`, then run the `model` target again. For a model
server on the same machine, use `host.openshell.internal` for the host in
both `base_url` and `host`. Use the new service's key in the key file.
If `glm` is already registered, delete it before rebuilding the model
configuration so OpenShell picks up the new key.

```sh
elf_state="${ELF_HOME:-$HOME/.cache/bashy/on-call-elf}"
OPENSHELL_GATEWAY_ENDPOINT=http://127.0.0.1:17670 "$elf_state/bin/openshell" provider delete glm
bashy dag -f examples/on-call-elf/dag.md model
```

## Prior work

bashy and its OpenClaw wiring (`examples/fleet/tools/openclaw.yaml`,
`examples/fleet/services/openclaw-gateway.yaml`, `examples/dag/openclaw/`)
existed before this example. Everything in this directory is new.
