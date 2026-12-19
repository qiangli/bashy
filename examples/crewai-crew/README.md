# CrewAI crew

Run a [CrewAI](https://github.com/crewAIInc/crewAI) crew as a bashy fleet
agent. The crew answers through `bashy chat --agent`, and its only tools are
bashy's, over MCP.

- CrewAI is optional. It lives in a private virtual environment in the bashy
  home, pinned to `crewai==1.15.54` (MIT), and is never a bashy dependency.
- The crew sees two read-only bashy tools by default: `server_info` and
  `list_tools`. The shell tools and `run_tool` are refused before they reach
  bashy, and each refusal is written to an audit file.
- bashy runs the work between agents. CrewAI runs the loop inside one turn.

## Files

| File | What it is |
| --- | --- |
| `crewai-crew.bsh` | The one script: `setup`, the turn the fleet launches, and `selftest`. The CrewAI code is in its Python fence. |
| `../fleet/tools/crewai.yaml` | The fleet tool recipe, data only. |
| `fakemodel/` | A scripted OpenAI-compatible endpoint for the check, Go standard library only. |
| `dag.md` | `check`: the offline proof against the fake model. |

## Requirements

- bashy. Nothing else needs installing first.
- Network access during setup only, for Python and PyPI.
- CrewAI 1.15.54 supports Python 3.10 to 3.13, not 3.14 or later. Setup
  installs Python 3.13 through `bashy uv`.

## Set up

From the repository root:

```sh
bashy --bashsharp examples/crewai-crew/crewai-crew.bsh setup
```

Setup writes only to `crewai-crew/` in the bashy home (`$BASHY_HOME`, or
`~/.bashy`): Python 3.13 in `python/` and `crewai==1.15.54` in `venv/`. It
registers the script as the bashy command `crewai-crew` and adds the fleet
tool `crewai`. A command or tool with either name that already exists is
kept, not replaced, and setup says so. Running it again changes nothing that
is already in place. To
undo it, delete that directory and run `bashy commands rm crewai-crew`.

## Register an agent

Bind the crew to a keyless OpenAI-compatible model that has a base URL:

```sh
bashy model add MODEL --provider openai-compat --kind local \
  --base-url http://127.0.0.1:11434/v1 --upstream MODEL_ID
bashy agent add crew --tool crewai --model MODEL
bashy tool verify crewai
bashy crewai-crew selftest
```

`selftest` opens the MCP session, prints what bashy offers and what the crew
sees, calls each allowed tool, and checks that `shell_open`, `shell_exec`,
`shell_close` and `run_tool` are refused. It exits 1 if any check fails, or if
no allowed tool is offered.

The crew uses keyless endpoints only, such as a local model server. It reads
and passes no model key.

## Use

```sh
bashy chat --agent crew --instruction "What version of bashy is this?"
```

`bashy delegate` does not reach this agent: it only launches tools that have a
vendor subscription login check, and fails closed with `no subscription login
check for crewai`. `bashy delegate crew --dry-run "..."` still shows the
command the fleet would run.

The fleet launches `bashy crewai-crew --model MODEL -- PROMPT` with
`VIRTUAL_ENV` set to the environment setup made. Everything after
`--` is the prompt, even text that looks like an option. The model endpoint
comes only from the bound model's base URL. The binding's private state
directory holds CrewAI's storage and caches, and `mcp-audit.jsonl`. The audit
file records tool names and outcomes, never arguments or results.

To give the crew more tools, set `CREWAI_CREW_TOOLS` to a comma-separated list
of names from `bashy mcp tools --tools lean`. The MCP server runs without
`--allow`, so destroy, spend, credential and privileged effects stay closed.
Adding `run_tool` or a `shell_*` name gives the crew general execution.

## Known limits

- CrewAI 1.15.54 hard-codes `/tmp` for two things that `TMPDIR` does not
  move: a lock file named `crewai:HASH.lock`, and a private (mode 0700)
  directory for large tool results, which it removes when the turn ends.
- `bashy delegate` does not launch this agent (see Use).

## Check it offline

`dag.md` runs the whole path against the fake model, with no network and no
key. It runs after setup. It switches to a fresh registry (`XDG_CONFIG_HOME`) and
`BASHY_HOME`, links in only the prepared `crewai-crew` directory, runs setup
there, binds
the agent to the fake model, runs two rounds of turns through
`bashy chat --agent crew`, and checks that the caller's registry and bashy
home are unchanged. It prints one PASS or FAIL line per assertion:

```sh
bashy dag -f examples/crewai-crew/dag.md check
```

Each round has these turns:

- a pong
- `server_info` and `list_tools` called through MCP
- a refused `shell_exec` and a refused `run_tool`
- a tool result followed by a `shell_exec` attempt
- a prompt that starts with `--base-url`, which stays literal

## Prior work

The recipe follows the OpenClaw, Hermes and mini-SWE-agent recipes in
`examples/fleet/tools`. Only CrewAI's documented interfaces are used: the
`LLM` class with `base_url`, and the `crewai.tools.tool` decorator. The MCP
client is about 30 lines in the Python fence. No upstream code is copied.
