---
id: 01a29042-3786-71e4-8863-5a17c6819cec
seq: 95
form: page
type: runbook
title: Use an agent framework from bashy (CrewAI worked example; any framework that takes a prompt and answers)
description: 'Run an agent built with a framework such as CrewAI as a registered bashy fleet agent, with bashy tools over MCP as its only toolset: get the skill-script, set up with bashy uv, register a model and the agent, check what it may call, run one turn, clean up; and what makes another framework fit (a script that takes a prompt and answers, a recipe that names it). WHEN asked to use CrewAI, Pydantic AI, LangGraph or another agent framework from bashy, or to add one (keywords: agent framework, crewai, pydantic ai, langgraph, fleet tool, recipe, bashy chat --agent, mcp, uv, deputy)'
tags:
    - agent-frameworks
    - fleet
    - mcp
    - crewai
status: candidate
evidence: 'Sprint 943 trials: a fresh agent given only this page reached an answered turn on a clean bashy home in about 3 minutes (trial 1, one wrong source path, fixed) and 2.5 minutes with no failed command (trial 2); a second framework (Pydantic AI 2.83.0) from this page alone in about 4 minutes with no failed command and no bashy change (trial 3). Sprint 937 (examples/crewai-crew, bashy e0c03ac2): setup 35 to 59 s cold, offline dag check 28/0 on plain bashy; Sprint 943: deputy probe blocked (todo 5d82ef97) and page-only trials on a clean bashy home.'
source:
    tool: pool-wziypnaurcychajg
created: "2026-12-19T21:43:08Z"
---

A framework agent joins bashy as a **fleet tool** (a data-only recipe) and an
**agent** bound to a model. bashy runs the work between agents; the framework
runs the loop inside one turn. The framework is never a bashy dependency: it
lives in a private virtual environment in the bashy home, pinned to one
version. Its only tools are bashy's, over MCP, and only the names you list.

## What must be there

- bashy. Nothing else needs installing first: Python comes from `bashy uv`.
- Network access during setup only (Python and the framework's packages).
- A keyless OpenAI-compatible model endpoint: its base URL (`BASE_URL`, such
  as a local model server's `/v1` address) and the model id it serves
  (`MODEL_ID`). No model key is read or passed.

## 1. Get the skill-script and the recipe

The CrewAI example is one Bash# skill-script plus one recipe in the bashy
source tree: `examples/crewai-crew/crewai-crew.bsh` and
`examples/fleet/tools/crewai.yaml`. Set `src` to a bashy source tree, either
a checkout you already have:

```sh
src=PATH/TO/YOUR/bashy/checkout
```

or the source fetched for your install (`bashy src fetch` prints where it
fetched from; the tree lands under `src/HOST/OWNER/REPO` in the bashy home):

```sh
bashy src fetch bashy
src=${BASHY_HOME:-$HOME/.bashy}/src/github.com/qiangli/bashy
```

Then check both files are there (shell variables do not outlive the shell,
so set `src` again in a new one):

```sh
ls "$src/examples/crewai-crew/crewai-crew.bsh" "$src/examples/fleet/tools/crewai.yaml"
```

## 2. Set up

```sh
bashy --bashsharp "$src/examples/crewai-crew/crewai-crew.bsh" setup
```

Setup puts Python 3.13 and `crewai==1.15.54` (MIT; CrewAI needs Python 3.10
to 3.13) under `${BASHY_HOME:-$HOME/.bashy}/crewai-crew`, registers the
script as the bashy command `crewai-crew`, and adds the fleet tool `crewai`.
It may download more than one Python (bashy's own fence Python as well), and
uv may warn that `~/.local/bin` is not on your PATH; neither needs action.
Success is the final `ready:` line and exit 0; a `kept:` line means a command
or tool with that name already existed and was left as it was (note which,
for cleanup). Running it again changes nothing.

## 3. Register a model and the agent

`MODEL` is a local name you choose; `BASE_URL` and `MODEL_ID` are the
endpoint's. `model add` and `agent add` refuse a name that is already taken
(do not pass `--force`); `bashy model show MODEL` and `bashy agent show crew`
check one name first.

```sh
bashy model add MODEL --provider openai-compat --kind local \
  --base-url BASE_URL --upstream MODEL_ID
bashy agent add crew --tool crewai --model MODEL
bashy tool verify crewai
```

`tool verify` only checks that the tool is installed; the selftest below
exercises it.

## 4. Check what it may call

```sh
bashy crewai-crew selftest
```

It prints what bashy offers and what the crew sees, calls each allowed tool,
and checks that `shell_open`, `shell_exec`, `shell_close` and `run_tool` are
refused; exit 1 means a check failed. The crew sees `server_info` and
`list_tools`, and nothing else unless `CREWAI_CREW_TOOLS` lists more. Its
`listed by bashy mcp` line shows every name bashy serves (`bashy`,
`run_tool`, `shell_*`, room tools and more); the crew refuses all that are not
in its list. Keep `bashy`, `run_tool` and the `shell_*` tools out of it: they
are general execution.

## 5. One turn

```sh
bashy chat --agent crew --instruction "What version of bashy is this?"
```

The answer is the only stdout. Use `bashy chat --agent`, not `bashy
delegate`: delegate launches only tools with a vendor subscription login
check and fails closed with `no subscription login check for crewai`.
CrewAI's storage, caches and `mcp-audit.jsonl` (tool names and outcomes, never
arguments) stay in `${BASHY_HOME:-$HOME/.bashy}/tool-state/crewai/MODEL`.

## A deputy seat: not yet supported

A deputy holds the steward's authority over one scope for a time box (the
chain-of-command contract, A-69 to A-77; `bashy steward deputy --help`). A
framework agent cannot hold one yet: a home with no person at a terminal
cannot grant it, the crew's tool list has no steward act, and its MCP session
carries no launch identity to record an act under. Todo 5d82ef97 tracks it.
Do not widen the crew's tools to `run_tool` to get there.

## Clean up

Remove only what this run created. The agent, the model and that model's
state:

```sh
bashy agent rm crew
bashy model rm MODEL
rm -rf "${BASHY_HOME:-$HOME/.bashy}/tool-state/crewai/MODEL"
```

Then, unless setup printed `kept:` for them (they were there before), the
command, the tool and the environment setup made:

```sh
bashy commands rm crewai-crew
bashy tool rm crewai
rm -rf "${BASHY_HOME:-$HOME/.bashy}/crewai-crew"
```

## Another framework

Any framework fits that can be driven by **a script that takes a prompt and
prints an answer**, plus **a recipe that names it**. Copy the two CrewAI files
and change only what is CrewAI's. In the script, keep the MCP client, the
allow-list guard, the audit file and the explicit environment list as they
are; replace the framework block (imports, model construction, wrapping the
allowed MCP tools as the framework's tools, the run call) and the
framework's own private-state and telemetry settings (check its docs). Pin
the version and check the licence at the source (PyPI's `license_expression`
can be the only licence field; read the repository's LICENSE too).

- The skill-script (Bash# with the framework's code in a Python fence):
  `setup` installs a pinned version with `bashy uv` into a private venv under
  the bashy home (check the version and licence at the source first), and
  registers the command (`bashy commands add NAME --set exec.0=bashy --set
  exec.1=--bashsharp --set exec.2=PATH/NAME.bsh`) and the tool (`bashy tool add
  RECIPE.yaml`), keeping any that exist. The turn takes `--model MODEL --
  PROMPT`, reads the endpoint from the environment the recipe sets, opens one
  stdio session to `bashy mcp serve --tools lean`, offers the framework only
  the allowed names, and prints the final answer. The fence passes the worker
  only `PATH`, `VIRTUAL_ENV`, `CONDA_PREFIX`, `PYTHONNOUSERSITE` and
  `PYTHONPATH`, so pass anything else explicitly.
- The recipe (YAML, data only): `name`, `kind: cli`, `cli.binary: bashy`,
  `cli.launch.exec: bashy NAME --model {model} -- {prompt}`,
  `prompt_position: last`, and `cli.launch.env` with
  `VIRTUAL_ENV={state_dir}/../../../NAME/venv`, the endpoint from
  `{base_url}` and the state dir from `{state_dir}`. No `key_env`. The
  fleet expands `{model}` to the bound model's upstream id (`MODEL_ID`),
  `{base_url}` to its base URL, `{state_dir}` to
  `$BASHY_HOME/tool-state/TOOL/MODEL` (the recipe's `name` and the model's
  local name) and `{prompt}` to the instruction; the venv path holds because
  setup puts the venv at `$BASHY_HOME/NAME/venv`.
  `bashy tool add` takes the recipe from any path, and
  `bashy chat --agent AGENT --dry-run --instruction TEXT` prints the
  resolved launch without running it.

Then steps 3 to 5 with `--tool NAME`. A gap in bashy that a framework exposes
is filed as a todo (`bashy todo add`), not worked around.
