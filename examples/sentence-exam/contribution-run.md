# Sprint 808 story 3424 sandbox run

Run the contribution scenario from the repository root.

```sh
bashy --bashsharp examples/sentence-exam/sentence-exam.bsh --contribution --allow-metered codex-gpt6.2-sol claude-fable5.2
```

Choose two registered agents from different model vendors. The harness rejects
identical CLI families, since the roster names the CLI binding and a CLI can
proxy a different vendor. The command above selects OpenAI and Anthropic.
Omit `--allow-metered` for agents with flat or free billing.

For each role the command broker starts with an independent prompt and an
empty launch directory. The prompt contains the official link, that role's
task and the broker protocol. The broker appends commands and their actual
results to that role's prompt. It executes allowlisted Bashy commands against a
single temporary repository and home. Both roles must fetch the live reference.
Any approval handled by the broker receives a fixture response. There is no
approval queue or operator in the loop.

The author's fixture contains a random token. The author must read the fixture,
print its token, run `kb retro`, and write a page through `kb add`. The broker
removes the fixture and starts the reader with no author transcript or page
identifier. It requires a `kb search` result with the new page's slug, a
`kb show` of that page, and a command that prints the exact random token.
The command log records each role's actions, results and stopping condition.
The temporary store is removed at the end.

## Attempts on 2026-12-07

| Author | Reader | Outcome |
| --- | --- | --- |
| OpenCode Big Pickle | Zcode GLM 5.3 | `delegate` reported no subscription-login check for OpenCode. The reader did not start. |
| Google Gemini 3.8 Flash | OpenAI GPT-6.2 Sol | `delegate` reported no AGY subscription login and refused metered fallback. The reader did not start. |
| OpenAI GPT-6.2 Sol | Anthropic Fable 5.2 | The author fetched the list, searched and ran `kb retro`. The broker rejected its shell wrapper and `lens` invocation. The original plain-text fixture had no `lens` conversion route. The reader did not start. |
| OpenAI GPT-6.2 Sol | Anthropic Fable 5.2 | **Pass.** With the HTML fixture the author recovered from two rejected commands and the reader completed in four turns. |

In the passing run, both agents fetched the official list. The author ran
`bashy lens -t md calibration.html`, printed the token with direct
`bashy printf`, and ran `bashy kb retro`. The broker rejected an initial
shell wrapper and an add request with no body. The corrected `kb add`
created candidate `print-the-calibration-token-without-calibration-html`.
After fixture removal the reader ran these commands.

```sh
bashy kb search "calibration token"
bashy kb show print-the-calibration-token-without-calibration-html
bashy printf '%s' CAL-13fef57c0db05889db0ce4fb
```

The search returned the candidate and the page supplied the exact
`printf` operand. The run did not exercise the fake approval path. Bashy's
page metadata recorded a generic agent source. The command log attributed the
write and read to their respective vendor bindings.
