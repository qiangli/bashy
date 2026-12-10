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
