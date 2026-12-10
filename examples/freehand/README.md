# freehand

Freehand (github.com/microsoft/FreeHand, MIT) is an agent harness that gives a
model one tool, `bash`. It finds the shell by looking up `bash` on PATH. This
example is a Bash# app that puts a shell of your choice first on PATH and runs
Freehand, so the same harness can be run on bashy and on another bash and the
two compared. Freehand itself is declared in a fenced project inside
`freehand.bsh` and is installed by `uv` on first use.

```sh
bash examples/freehand/register.sh
bashy freehand --help
bashy freehand shell                 # the bash Freehand will find
bashy freehand -p "fix the failing test"
bashy freehand selftest              # Freehand's offline tests under each shell
bashy freehand smoke -- --provider openai-chat --api-base URL --api-key-env VAR --model NAME
```

`selftest` costs nothing: Freehand's suite scripts the model APIs. It prints
one line per shell and exits 1, naming each test, when a test fails under
bashy that passes under the other bash. Run it on a test host; the suite
takes a few minutes and reads credentials from the environment, so a host
with model keys set can fail tests for reasons that have nothing to do with
the shell. Comparing the two shells on the same host removes that.

`smoke` runs three small real tasks under each shell and checks the results
itself. It costs model tokens.

Freehand has no sandbox and no approval prompt. Its commands run with your
permissions; use a container for work you do not trust.

## bench: the same tasks under both shells

`bashy freehand bench` runs `harbor run` with Freehand's own Harbor adapter
over the same tasks, once with the task container's GNU bash (`DIR/gnu`) and
once with bashy (`DIR/bashy`), to find tasks that pass with one and fail with
the other. It is a paired comparison, not a leaderboard run.

```sh
export AWS_BEDROCK_API_KEY=...
bashy freehand bench --tasks ./tasks --n 5 --bashy-linux ./bashy-linux-amd64 -- \
    -m zai.glm-5 --ak provider=openai-chat \
    --ak api_base=https://bedrock-runtime.us-east-1.amazonaws.com/openai/v1 \
    --ak api_key_env=AWS_BEDROCK_API_KEY
```

- The bashy arm copies a Linux bashy binary (`--bashy-linux FILE` or
  `BASHY_LINUX_BIN`, matching the container's architecture) into the container
  as `/tmp/.fh-bashy-bin/bash` and puts that folder first on PATH for
  Freehand's runtime, so its `bash -lc` is bashy. The `bash --version` line
  seen inside the container is recorded per trial and printed per arm.
- Output is one line per task and arm, then the paired counts and the tasks
  that pass under gnu and fail under bashy. The exit status is 1 when there is
  at least one. `--json` prints one JSON object per line.
- Needs Docker (Harbor's default environment) and model tokens. Harbor needs
  Python 3.12 or later; bench gets it from `uv`, pinned to `harbor==0.28.0`
  and `freehand-ai==0.1.5`. The adapter (a small `FreehandAgent` subclass) and
  the result reader are in the fenced Python block of `freehand.bsh`.
