# examples/fleet — custom model, tool and agent definitions

bashy's built-in fleet lists hold only curated entries. Everything else is a
**custom** definition: you add it yourself with `bashy tool add`,
`bashy model add` or `bashy agent add`, and it lives in your local store. This
folder holds ready-made definitions for those, and doubles as the test corpus
for the add path.

```sh
bashy tool add examples/fleet/tools/qwen-code.yaml
bashy tool list --custom
bashy tool verify qwen-code
```

`tools/codync.yaml` is a different kind of custom tool: it is a declarative
adapter for a running local Codync host, not a launcher or a download recipe.
Its commands use the typed HTTP transport against the host's loopback API and
read the documented bearer token from `~/.codync/token`. The companion
`services/codync-host.yaml` owns the Apache-2.0 v2.13.2 host artifact and its
release digests. `codync-host status` is the availability probe; a binary on
`PATH` alone is not enough. The header records the `codync-host mcp team`
stdio server and the reverse `bashy acp` bot direction. It remains unverified
until the manager records the live-host, MCP-team, reverse-ACP, and remote
gates.

`tools/pi.yaml` runs the Pi coding agent, which has no permission system of its
own, confined by `bashy contain`. Set it up with the
[Pi agent example](../pi-agent/README.md).

aider, cline, gemini, goose, hermes and openclaw were built-in seeds until
2026-10-09; their retired built-in entries keep the names, and
`bashy tool add` takes them over without `--force` (re-checked in Sprint 671).

## Layout

| Folder | Holds |
|---|---|
| `tools/` | third-party agent CLIs: how bashy launches each one headless |
| `models/` | models outside the curated list: older generations, local Ollama tags, OpenAI-compatible endpoints |
| `agents/` | `tool:model` bindings outside the curated L3–L5 families |

## File header

Every file starts with a comment block. It records:

- **source** and license
- **install** command
- **add** line: the exact `bashy … add` command
- **models**: how the tool picks a model and an endpoint
- **status**: either `verified: <date> on <tool version>` (with the e2e record it came from) or `unverified`, with the reason

A file is stamped verified only after a live run of the bashy agent e2e lane passed. That run uses bashy delegate, a real model, and a task with a pass/fail check.

## Launch contract fields these examples use

A custom tool definition can carry everything a third-party CLI needs, so
nothing about a specific CLI lives in bashy's code:

- **`key_env`** names the env var that receives the bound model's
  credential, e.g. `OPENAI_API_KEY`, whatever the model's `api_key_ref` is.
- **`env`** holds `KEY=VALUE` pairs. Values may use `{model}`, `{base_url}`,
  `{base_url_origin}`, `{base_url_path}` and `{state_dir}`. A tool that
  reads its model from the environment declares `{model}` here.
- **`setup`** is a Bash# snippet bashy runs before every launch. Use it
  to write the CLI's provider config into `{state_dir}` (bashy's private
  per-binding copy, so your own config of that CLI is never touched).
- **`{model}`** may also sit inside an argument, e.g. `-m bashy/{model}`.
- **`min_context`** is the smallest context window the CLI accepts. A binding
  to a model declaring less is refused up front with both numbers.
- **`integration:`** (top level) declares how the CLI takes skills and
  instructions: a `detect` path, skill roots, instruction files, the MCP
  location, and `shell_env`. `bashy skill export bashy --tool NAME`
  installs the bashy skill into those roots and adds a bashy-managed
  pointer block to the instruction files. `--user` does the same for every
  tool it detects.

Copilot CLI and Grok Build ship in the fleet catalog. Launch them with `bashy copilot` and `bashy grok`.

## Tool status (2026-10-09)

**How verified:** live runs with `bashy delegate` on macOS arm64 against
three endpoints: an OpenAI-compatible cloud endpoint (glm-5.3), local
Ollama (qwen3.5:9b), and the bashy model door (qwen3:8b). Each tool got two
tasks: `pong` (the endpoint answers) and `calc` (fix a one-line bug; its test
must pass). Per-tool results are in each file's header.

| Tool | Status |
|---|---|
| mini-swe-agent, openhands, cline | verified, all six runs pass |
| qwen-code, goose, crush, forge | verified; only `calc` via the door's qwen3:8b fails |
| hermes | verified on cloud and Ollama; it needs a 64K context window, more than the door's qwen3:8b offers |
| openclaw, aider | verified for `pong`; partial `calc` (see the file headers) |
| droid | unverified: they need a vendor account |
| junie, gemini | unverified: they need a vendor account or a protocol shim |

Definitions here must be safe to publish. Never put real hostnames, tokens,
vault values or private endpoints in them; use `127.0.0.1` or the vendor's
public URL, and name credentials only by `api_key_ref`.
