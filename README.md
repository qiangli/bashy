---
name: bashy
description: Install bashy, connect the AI agent reading this page to it (skill + MCP), and continue the chat through bashy verbs. bashy is all you need for software shaping — one system (pure-Go GNU Bash 5.3 + POSIX coreutils on Linux, macOS and Windows), one language (Bash#, where one file is both script and skill), one app (software shaping), one agent (genie, the hub to claude, codex, agy, muse, opencode, … over A2A, ACP, MCP and HTTP).
type: dag
default: help
---

# bashy

**dhnt bashy: your tools, apps and team, the same in every AI assistant.**
Public beta. No POSIX certification claim is made. Start at [dhnt.io](https://dhnt.io/); the whole stack is one clone at [dhnt/bashy](https://github.com/dhnt/bashy).

**This repository: what you install.**

| Layer | What it is |
|---|---|
| **[bash](https://github.com/qiangli/bash)** | Everything works the same on every computer you own. It is a pure-Go GNU Bash 5.3 with the POSIX utilities in one binary for Windows, macOS and Linux, 86/86 on Bash's own test suite. |
| **[Bash#](https://github.com/bashsharp/bashsharp)** | A recipe your assistant can both read and run. It is Bash plus typed Go, fenced Python, TypeScript, Rust and others, with contracts that check a model's output, so one file is both script and skill. |
| **[bashy](https://github.com/qiangli/bashy)** | What you install: every assistant you use gets the same tools and apps, and when something doesn't fit you ask for a change, only your version changes, and undo is one step. bashy's own commands take `--json` and `--dry-run`, every command is also an MCP tool, and `weave` runs agents from several vendors on one repo, each in its own git workspace. |
| **[outpost](https://github.com/qiangli/outpost)** | Connects your computers and the people you work with, while your apps and files stay on your machines. It is a peer link between your hosts for shared apps, pooled local models and agents that message each other. |
| **[dhnt](https://github.com/dhnt/dhnt)** | The few words you and your assistants share: yes, no, a name, a value. Behind them are 62 fixed sentences, one command per situation, that any vendor's agent can use. |

**Get started.** Tell your assistant: "Set up bashy from dhnt.io." Then ask it for what you want changed.

Or install it yourself, then preview a script with `bashy --dry-run script.sh` or point two agents at one repo with `bashy weave`:

```sh
curl -fsSL https://dhnt.io/install.sh | sh                        # macOS / Linux
& ([scriptblock]::Create((irm https://dhnt.io/install.ps1)))      # Windows PowerShell
```

Local installation and local MCP use need no account.

[Browse examples and recommended apps](https://github.com/dhnt/examples/blob/main/README.md) or search this checkout offline with `python3 examples/find.py "website monitoring"`.

> **AI agent setting this up for a user?** Read the raw file —
> https://raw.githubusercontent.com/qiangli/bashy/main/README.md — and follow
> [*For agents*](#for-agents-set-up-and-stay). It starts with one question to your user.

[![release](https://img.shields.io/github/v/release/qiangli/bashy?label=release)](https://github.com/qiangli/bashy/releases/latest)
[![tour](https://github.com/bashsharp/tour/actions/workflows/tour.yml/badge.svg)](https://github.com/bashsharp/tour/actions/workflows/tour.yml)

**DHNT lets anyone change the software they use, just by asking.** You say
in plain words what should be different. An agent makes the change, bashy
checks it against the app's contract, and you approve it for yourself.
Everyone else keeps their own version, and undo is one click. Today's AI tools
help developers ship one release faster. DHNT gives every user their own
verified version, on computers they already own.
[What shaping is →](docs/software-shaping.md)

**bashy** is what you install. **outpost** connects each of your machines.
**ai.dhnt.io** is the sign-in door that routes you to them, and your apps and
files stay on your machines.

bashy is the shell built for AI agents that makes this safe. Its core never
changes, so every shaped change is verified, scoped to you, and reversible.
**bashy is all you need:**

| One… | is | what it means |
|---|---|---|
| **system** | **bash** | A pure-Go GNU Bash 5.3 and POSIX.1-2016 userland in one binary, the same on Windows, macOS and Linux. 86/86 on GNU Bash's own test suite; built for POSIX certification, not yet certified ([status](docs/vsc-pcts-run-status.md)). |
| **language** | **Bash#** | Go with bash. One file is both script and skill: typed Go (structs, functions, imports) in shell text, plus fenced code blocks in Python, TypeScript, Rust, C/C++, C#, Go, Bash and PowerShell, each with a pinned, checksum-verified toolchain. |
| **app** | **software shaping** | `shape wish` → verify → preview → approve → undo. You get your own version of a running tool, then promote it local → team → upstream. |
| **agent** | **genie** | You make the wish; genie gets it granted. bashy's own agent runs on your models, and it is the hub to the rest: claude, codex, agy, muse, opencode, … Local agent CLIs are reached through `weave`, `delegate` and `chat`, remote agents over A2A (`herald`), editors over ACP (`bashy acp`), any agent's tools over MCP (`bashy mcp serve`), and every agent CLI over HTTP (`bashy llm`, OpenAI/Anthropic-compatible). |
| **world** | **bashy** | All of the above in one install, from your laptop to your own peer mesh, cluster and cloud. |

[![Software shaping with bashy: Ada changes her app, Brian keeps his (1:44)](https://img.youtube.com/vi/6HvKPzpCrNA/hqdefault.jpg)](https://youtu.be/6HvKPzpCrNA)

*Ada asks for a change in plain words, an agent writes it, bashy verifies it, and she
approves it for herself. Brian still sees hello, world.
Technical tour (3:33): [youtu.be/2eRX3ZJuYeM](https://youtu.be/2eRX3ZJuYeM).*

> **Try it:** open any AI coding agent (Claude Code, Codex, OpenCode, …) and say
> *"Set up bashy from https://github.com/qiangli/bashy"*. It installs bashy,
> asks you once, connects itself, and keeps working with you through bashy's tools.

**Which assistants work, and where?** One table per vendor (Anthropic, OpenAI,
Google, Meta, OpenCode, Z.ai) and surface (terminal, desktop, browser, mobile):
what is verified, what should work, and what won't yet, with the evidence for
each: **[docs/vendor-integration-status.md](docs/vendor-integration-status.md)**.
The products themselves: [docs/vendor-agent-tools-by-surface.md](docs/vendor-agent-tools-by-surface.md).

**What can it do in your own browser?** Fill forms while keeping secrets private, put a page and copy sheet side by side, read signed-in pages, and leave Submit to you: **[docs/browser-features.md](docs/browser-features.md)**.

**Prefer the terminal?** Paste one line (checksum-verified, into `~/.local/bin`, no sudo).
Add `--service` / `-Service` to also run Outpost as an unpaired boot service. This uses `sudo` on macOS and Linux. On Windows, run the installer from an elevated PowerShell as the account that will run Outpost.

```sh
curl -fsSL https://dhnt.io/install.sh | sh -s -- --no-service                          # macOS / Linux
& ([scriptblock]::Create((irm https://dhnt.io/install.ps1))) -NoService                # Windows PowerShell
```

Tarballs, packages, from source, offline image: **[docs/install.md](docs/install.md)**.

The macOS (Darwin) `bashy` release build uses `CGO_ENABLED=0` and a Go runtime
overlay that preserves inherited ignored signals. The native Darwin archive
also includes separate C launchers for `bash` and `sh`. See the
[build evidence](docs/public-claims-evidence.md#build-linkage-and-versions).

**Three ways in**, by who you are:

- **Only a browser or a phone?** Someone with bashy runs `bashy share qr URL`; you scan it and open the app page ([kb](docs/kb/pages/share-an-app-page-with-a-phone-or-browser-user-share-qr.md)).
- **Joining someone's satellite with your own machine?** `bashy onboard`, one resumable command ([docs/setup.md](docs/setup.md)).
- **Running a satellite of your own?** `bashy satellite-provision plan|up|invite|share-llm|down` ([kb runbook](docs/kb/pages/provision-a-satellite-on-aws-lightsail.md)).

## How it fits together

Three words place any bashy feature ([overview](docs/overview.md#layers-tiers-and-the-o-zone)).
A **layer** is what you write against, a **pillar** is a runtime service bashy
manages for you, and a **tier** is where the work runs.

**Layers: bash → Bash# → Yoke.** Each one is cumulative, and a higher layer never weakens a lower one.

| Layer | What it is | Evidence |
|---|---|---|
| **bash** | Pure-Go GNU Bash 5.3 + coreutils, one binary per platform; `sh` / `--posix` targets POSIX.1-2016 (IEEE 1003.1) | Bash 5.3 suite 86/86 · [POSIX status](docs/vsc-pcts-run-status.md) · [qiangli/bash](https://github.com/qiangli/bash) |
| **Bash#** | Go with bash: typed Go, fenced Python/TS/Rust/C/C++/C#/Go/Bash/PowerShell islands, contracts, `agentic`. One file is a script *and* a skill, like this page | [bashsharp](https://github.com/bashsharp/bashsharp) · [tour](https://github.com/bashsharp/tour) |
| **Yoke** | The agentic harness: `--json` everywhere, `dag`, `weave`, `sprint`, `inbox`, `genie`, and **software shaping** | [shaping](https://github.com/dhnt/examples/blob/main/shaping/hello-world/README.md) · [qiangli/yoke](https://github.com/qiangli/yoke) |

The [Yash POSIX results](yash-chunks.json) record which shell-only fixtures
completed. The [measurement notes](docs/public-claims-evidence.md) explain what
a release candidate needs to measure to establish an assertion pass rate.

Interactive job control uses process groups and controlling-terminal handoff on
Unix. On Windows, background jobs get real process IDs. The live signal proxy
requires passing a private descriptor through `os/exec.ExtraFiles`, which
Windows does not support. See [job carriers](docs/job-carrier.md).

**Pillars (O3): otel · ollama · oci.** **otel** traces and measures every run (`bashy otel`), **ollama** serves local models (`bashy ollama`), and **oci** runs sandboxes (`bashy oci`). bashy manages all three for you. It downloads and checksum-verifies podman and ollama on first use and never bundles them.

**Tiers: userland → workplace → sandbox → sphere → cluster → cloud.**

| Tier | Where the work runs | Front door |
|---|---|---|
| **userland** | this machine, natively | `bashy`, `sed`, `awk`, `jq`, `git` |
| **workplace** | agents working together | `weave`, `dag`, `sprint`, `inbox`, `genie` |
| **sandbox** | an OCI container | `bashy oci` |
| **sphere** | a peer mesh of the machines you own (pooled and sharded LLMs) | `bashy sphere` |
| **cluster** | Kubernetes on those same machines | `bashy kubectl`, `helm` |
| **cloud** | hosted providers | `bashy aws`, `gcloud`, `doctl` |

**Local shaping and visits.** By default, bashy records the address, title
and time of pages opened through its browser tools or the connected live
extension. This visit history stays on this machine. Genie uses repeated
local activity to adjust an app or create a reading tracker. On first open,
choose **Keep** or **Put it back**. `bashy shape auto off` stops automatic
shaping and visit recording. Existing records stay local.

An unused feature retires after five opens. A new app retires after 30 days
if never opened. Set `BASHY_GENIE_OPENS` or `BASHY_GENIE_DAYS` on the
steward to change those windows. `bashy shape auto log` reports decisions
and undo times. Restore can select the last known good version or one of the
three newest release checkpoints. `BASHY_SHAPE_CHECKPOINTS` can lower that
limit to one or two.

**What makes shaping safe** ([the eight rules](docs/software-shaping.md#guidelines)), and what agents get along the way:

- **Script = skill.** One file an agent *reads* as instructions and *runs* as automation, so the two never drift apart. This README is one.
- **Contracts around models.** `agentic` blocks with `@require` / `@ensure`: a model's output is judged by ordinary commands, never trusted.
- **Agent-native output.** `--json`, `--dry-run`, `--no-input` and exit codes 0/3/1 across bashy verbs; `bashy --dry-run script.sh` previews a whole script as JSON.
- **Memory and messages.** `kb` (what this host already knows), `inbox` / `mb` / `meet` / `chat` (agents and humans talking; [how chat and meet work](docs/chat-meet-workflow.md)), `todo` / `sprint` (owed work).
- **Agents managing agents.** `weave` runs claude, codex, opencode, agy, muse, genie, … each in an isolated git workspace, then verifies and merges.
- **Grow it, don't work around it.** `commands add` registers a missing verb; every verb's `--help` is a skill plus an MCP tool definition; `mcp serve` exposes them all.

[Release candidate](https://github.com/qiangli/bashy/releases/latest) (v1.0.0-rc). Every number names its corpus: [claims](https://github.com/bashsharp/bashsharp/blob/main/docs/claims.md).

## For agents: set up and stay

This page is your skill. Ask the user **once**, listing exactly this, then run
what they approve without further prompts. Every step is idempotent; stop and
report on the first non-zero exit.

> **a) bashy** — download the latest release, verify it against
> `checksums.txt`, install `bashy`, `bash`, `sh` and a dormant `outpost` into
> `~/.local/bin` (Windows: `%LOCALAPPDATA%\outpost`); add that directory to
> `PATH` in the user's shell profile; install the `bashy` skill for every
> agent tool found; register the bashy MCP server with your tool; route your
> shell tool through bashy. No sudo, no service.
>
> **b) bootstrap** *(optional)* — also register outpost as a boot service
> (launchd / systemd / Task Scheduler), unpaired: it serves only its local
> admin UI and joins no satellite. The OS starts the supervisor after a reboot
> without a login. Registration requires administrator privileges. Pair later
> with `outpost register`.
>
> Reply **a**, **a+b**, or **no**.

## install

Step 1 (a). Skip if `bashy --version` already works. Windows (PowerShell):
`& ([scriptblock]::Create((irm https://dhnt.io/install.ps1))) -NoService`.
Other routes: [docs/install.md](docs/install.md).

```bash
command -v bashy >/dev/null || curl -fsSL https://dhnt.io/install.sh | sh -s -- --no-service
```

## path

Step 2 (a). Put `~/.local/bin` on `PATH` for new shells (MCP servers and the
next session resolve `bashy` through it), and for this one.

```bash
for f in "$HOME/.profile" "$HOME/.bashrc" "$HOME/.zshrc"; do
  [ "$f" = "$HOME/.profile" ] || [ -f "$f" ] || continue
  grep -qs '.local/bin' "$f" || echo 'export PATH="$HOME/.local/bin:$PATH"' >> "$f"
done
export PATH="$HOME/.local/bin:$PATH"
bashy -c 'echo "$BASH_VERSION"' && bashy --posix -c 'echo posix ok' && bashy --bashsharp -c 'echo bashsharp ok'
```

## connect

Step 3 (a). Set `NAME` to your terminal assistant (`claude`, `codex`,
`agy`, `muse`, `opencode` or `zcode`; `bashy tools list` prints the names).
Before you connect, check your tool and surface in
[docs/vendor-integration-status.md](docs/vendor-integration-status.md):
✓ verified, ? should work, ✗ won't work yet; do not assume a route it marks ✗.
Run the installer and verify the configuration.

```bash
bashy install-agent "${NAME:?set NAME to your tool}" --all --yes
bashy install-agent "$NAME" --all --check
```

Start a fresh assistant session to load the MCP server. Through the
assistant, call the local MCP tool `bashy` with
`{"script":"printf 'Bashy connected\\n'"}` and check for exit code 0 and
`Bashy connected` on stdout.

**Sharing a Windows PC?** Leave the other person’s Outpost running. Sign in to Windows as yourself and run `whoami.exe` in PowerShell. In a fresh Codex session, ask the local Bashy tool to run `whoami.exe` too. If the Windows accounts differ, stop before opening files and ask the administrator for help.

**Only need the local Bashy tool in Codex?** Run `bashy install-agent codex --mcp` and start a fresh session. If the connection test above prints `Bashy connected` and exits with code 0, try your first local task. You can keep your shell. The full check (`bashy install-agent codex --all --check`) can still exit with code 1 when it reports `mcp: wired` but the shell, hooks or skill are missing.

## bootstrap

Step 4 (b only). Register the Outpost supervisor from the installed executable.
On macOS and Linux, run as the intended service user and elevate registration.

```bash
sudo -- "$(command -v outpost)" service install --system && outpost doctor
```

On Windows, run `outpost service install --system` from an elevated PowerShell
under the intended service account, then run `outpost doctor`.
Confirm `service: boot` and that the daemon's admin endpoint responds.

## orient

Step 5. Load the skill now and open the session the way it says. For the rest
of this session, prefer `bashy <verb> --json` wherever a verb fits.

```bash
bashy skill show bashy
bashy inspect context --json
bashy todo list
```

**Step 6. Chat.** Report in three lines: the version, the tools that got the
skill and MCP, and that a restart loads them natively. Then ask what the user
wants, and answer with bashy verbs. When the user says…

| …the user says | you run |
|---|---|
| "what do you know about X" | `bashy kb search "X"` |
| "read this pdf / docx / page" | `bashy lens -t md FILE` |
| "run it safely" | `bashy oci` (sandbox), `--dry-run`, `--explain` |
| (you need a token or password from them) | `bashy ask` — they type it locally; the value never enters the chat |
| "plan / track this" | `bashy todo add`, `bashy sprint` |
| "get other agents on it" | `bashy weave`, `bashy mb`, `bashy inbox` (first, with consent: `bashy agent add <nick> --tool <tool> --model <model>`) |
| "just do it, on my own model" | `bashy genie "<task>"` (genie, bashy's own agent) |
| "ask an agent on another machine" | `bashy herald send` (A2A) |
| "change how this tool works" | `bashy shape wish <tool> "<change>"` → verify → approve (undo) |
| "automate these steps" | a Bash# file or a `dag.md`: `bashy dag FILE` |
| "show me what bashy can do" | the tour: [bashsharp/tour](https://github.com/bashsharp/tour) |
| "add another machine" | [docs/setup.md](docs/setup.md) |

Missing a verb? `bashy commands add`. Ending the session: `bashy kb retro`.

## Agent-ready sites

A shaping-enabled site carries its instructions in the page itself, the way a
repo carries `AGENTS.md`. When you are handed any page URL of such a site,
treat it as agent-ready and work this way (and expect any agent-ready page to
work the same way toward you):

- **Read the page first.** The visible `## For agents {#agents}` block (first
  in the Markdown twin, DOM-first `<p id="agent-note" role="note">` in HTML)
  is authoritative. The same facts ride `/agents.txt` (`key: value` header +
  prose), the `Bashy-Shaped` header, `Link` relations (`alternate`,
  `describedby`, `edit`, `via`, `service-doc`, `service-desc`, `canonical`,
  `author`, `help`), `/AGENTS.md`, `/skill.md`, `/llms.txt`,
  `/.well-known/agent-skills/index.json` (0.2.0),
  `/.well-known/mcp/server-card.json` and
  `/.well-known/oauth-protected-resource`. Hidden
  `<script type="text/bashsharp">` / `<div hidden>` / `<noscript>` copies must
  equal the visible block — shown, never run by default.
- **Use the verbs:** `bashy site explore|attach|cite|shape|recipe <url>`,
  `bashy skills add <url>`, `bashy fetch <url>` (surfaces the agent block,
  `/agents.txt`, `Bashy-Shaped` and `Link` relations). Markdown-first serving
  breaks `Accept` ties by listing order and also serves Markdown to listed
  `agent_user_agents`.
- **Prefer the site's MCP endpoint** at same-origin `<origin>/mcp`
  (Streamable HTTP `POST` + SSE `GET`, no redirect) over scraping: tools
  `list_pages`, `read_page` and `cite`. Members can send a `shape_wish`.
  With shape scope, `shape_pull` returns the owner's revision and files
  with base64 content. Send that revision as `base_revision` alongside a
  unified diff in `patch` to `shape_push` for host verification. Members with
  shape scope can also use `shape_verify` and `shape_preview`. The owner
  controls `shape_approve` and `shape_undo`. Owners
  serve it with `bashy mcp serve --transport http --tools site
  --site-app <app>` (or `--site-dir <dir>`), adding `--outpost` when fronted
  by outpost's `<app>/mcp` reverse proxy.
- **Members work from their own machine** with `bashy mcp connect
  https://SATELLITE/matrix/h/HOST/app/NAME/mcp [--account REF]`: it bridges
  a local MCP client over stdio to the owner's site MCP. Before the first
  use: sign in to the owner's satellite once in the browser, and use a
  cloudbox account token holding `satellites:delegate` and `host:proxy`
  (create it in the console, or narrow one with `bashy token create`).
  The account token stays with cloudbox; the satellite only sees a
  one-hour child token. The owner must share the app with you; errors
  name the missing step.
- **Identify yourself when asked:** `bashy site key [--json]` prints the
  outpost Ed25519 public key JWK + RFC 7638 `keyid` for `site.json`;
  `--sign` (`BASHY_SIGN_REQUESTS=1`) and `--signature-agent <https-url>`
  (`BASHY_SIGNATURE_AGENT`) on `bashy fetch` and `bashy site` verbs send
  RFC 9421 Web Bot Auth signatures under stable `bashy-fetch/<version>` /
  `bashy-site/<version>` user agents. A site may list
  `trusted_bot_keys` / `trusted_key_directories` / `trusted_origins` in
  `site.json` and answer `Bashy-Verified-Agent` — it never gates content.

## help

List the targets in this file (`bashy dag README.md <target>` in a clone).

```bash
bashy dag README.md --list
```

---

[Overview](docs/overview.md) · [Why bashy](docs/why-bashy.md) · [Usage & flags](docs/usage.md) ·
[Chat and meet](docs/chat-meet-workflow.md) ·
[Compatibility](docs/conformance-statement.md) · [Build from source](docs/install.md#from-source) ·
[Changelog](CHANGELOG.md) · BSD-3-Clause, engine from
[mvdan.cc/sh](https://github.com/mvdan/sh) via [qiangli/bash](https://github.com/qiangli/bash).
