# Pi agent

Run the [Pi coding agent](https://github.com/earendil-works/pi) (MIT) as a
bashy fleet agent. It answers through `bashy chat --agent pi`, has bashy as a
skill, and works in one project folder.

- Pi is pinned to `@earendil-works/pi-coding-agent` 1.11.0 in the script's
  package block. bashy npm puts it in that block's own private folder, with
  install scripts off. It is never installed globally.
- Pi has no permission system: it runs what the model asks for. So bashy
  confines every turn by default.
- Your own Pi settings, sign-ins and sessions (`~/.pi`) are not used.

## Files

| File | What it is |
| --- | --- |
| `pi-agent.bsh` | The one script: `setup`, and the turn the fleet launches. |
| `../fleet/tools/pi.yaml` | The fleet tool recipe, data only. |
| `dag.md` | `check`: the offline proof against a fake model. |

## Set up

From the repository root, with network access for npm (about 165 MB):

```sh
bashy --bashsharp examples/pi-agent/pi-agent.bsh setup
```

Setup installs Pi, writes the bashy skill to `pi-agent/skills` in the bashy
home, registers the command `pi-agent` and adds the fleet tool `pi`. It keeps
registrations that already exist. Run it again after a
change to the package block, or after moving this folder.

Then bind a model that this machine serves, and add the agent:

```sh
bashy model add my-local --provider openai-compat --kind local \
  --base-url http://127.0.0.1:11434/v1 --upstream MODEL_NAME
bashy agent add pi --tool pi --model my-local
bashy chat --agent pi --cwd PROJECT --instruction "Explain what this project does."
```

## What a turn may do

| | Confined (default) | `PI_AGENT_CONFINED=no` |
| --- | --- | --- |
| Write | the working folder and a temporary home that is removed | any file you can write |
| Read your home folder | only the working folder, if it is in there | everything, keys included |
| Network | the model's port on this machine | everything |

**Confined.** The turn runs inside `bashy contain`. Pi can still change or
delete anything in the working folder, including `.git` and its hooks, so
commit first and read the diff before you run what it wrote.

**Unconfined.** `PI_AGENT_CONFINED=no` removes all of that protection. A
mistaken model, or text it reads in a file, can then use your files, keys and
network as you. Use it only on a machine or account with nothing to lose. It
is also the only way to use a model that another machine serves.

## Check

```sh
bashy dag -f examples/pi-agent/dag.md check
```

It takes about a minute and needs no network, account or key. It proves the
turn, that the prompt stays literal text, the bashy skill, and each refusal in
the table above.

## Limits

- Keyless OpenAI-compatible models only. No key is read or passed.
- One prompt, one answer: no session is kept between turns.
- Pi's extensions, MCP servers and project settings are off, and so are its
  version check and model catalog refresh.
- Checked on macOS arm64 with a fake model. Linux and real models are not
  checked. Where `bashy contain` is not supported, a confined turn is refused.
