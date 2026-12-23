# Account surface: registered-command rule (experimental)

## Rule

Every connection to an external service goes through a registered `bashy` command that takes `--account`. Only that command turns a credential reference (`secret:`, `env:`, `profile:`, `ssh-key:`) into a value, for one invocation, inside its own process. No verb returns a credential value to an agent session.

## Callers that must keep working

- **A person** at an interactive terminal can inspect accounts, run `account discover` / `account refresh`, and explicitly reveal a vault value (`secret show`, `secret env`) when stdin is a real TTY and not marked as an agent session.
- **A dispatched agent** runs registered commands with `--account`, receives scrubbed child environments (no vault-projected or credential-shaped env vars), and is refused plaintext reveal verbs.
- **The outpost's own services** authenticate portal requests via signed outpost headers (`cloudOwnerVerified`), never by the bare presence of `X-Forwarded-Prefix`, and read account metadata/snapshots without raw credential values.
- **A script** calls `account` subcommands with `--json` for structured envelopes and stable, secret-free error codes (`ClassifyError`), with non-zero exit on partial or total failure.

## Assertions (MVP scope)

1. **Masking on `--account` paths (A-1).** Every path that accepts or resolves an account reference never prints the account's secret value:
   - `account add`, `account list`, `account show`, `account resolve --for`, `account discover`, `account refresh` emit references and safe metadata only (`credential_ref`), never plaintext values.
   - `secret exec` passes the value only to the child process boundary; caller output is checked against the canary sentinel.
   - `fleet.ResolveAccountSelection` returns a safe `AccountSelection` plus the in-process value only for registered front doors (`connect --account`, `social` circle store).
2. **Closed raw paths in agent sessions (A-2).**
   - `secrets.ScrubAgentEnv` removes both vault-projected variable names and credential-shaped names (`*_API_KEY`, `*_TOKEN`, `*_SECRET`, etc.) from spawned agent child environments, failing closed when no vault map is loaded.
   - `secrets.CheckReveal` refuses plaintext reveal in agent sessions (`BASHY_PRINCIPAL=dhnt:agent/*`, `BASHY_AGENT_ID`, `BASHY_AGENT_BINDING`) and when stdin is non-interactive. Note: a session that carries only `BASHY_AGENT` (without the three markers above) is caught by the non-interactive check when stdin is piped, and `BASHY_AGENT` is checked separately in `pkg/secrets/levels.go`.
   - Verbs checked:
     - `secret show NAME` — calls `CheckReveal` (refused).
     - `secret env` — calls `CheckReveal` (refused).
     - `secret key export FILE` / `secret key import FILE` — call `CheckReveal` (refused).
     - `account resolve ID --for OP` — returns `credential_ref` only, never a plaintext value.
   - No verb in `pkg/accounts` or `pkg/secrets` checked here returns a raw secret value in an agent session.

## Prior art (short note)

- **Inside bashy:** `yoke/pkg/accounts/materialize.go` (`SelectFor` / `Materialize`), `yoke/pkg/secrets/firewall.go` (`ScrubAgentEnv`), `yoke/pkg/secrets/reveal.go` (`CheckReveal`), and `yoke/pkg/secrets/envredact.go` (`EnvValueRedactor`) already implement per-invocation resolution, deny-by-default env scrubbing, and reveal refusal.
- **Outside common practice:** Secret injection at exec time (e.g. 1Password CLI `op run`, Doppler `doppler run`, HashiCorp Vault `envconsul`) keeps secrets out of agent/parent shells and transcripts; deny-by-default env scrubbing follows least-privilege process isolation.
- **Known pitfalls:** Fail-open env filtering when a vault map is absent or unreadable; trusting proxy headers without signature verification; forwarding raw provider/storage `err.Error()` text containing lock paths or token fragments.
- **Taken / not taken:** Taken — executable contract tests against the existing in-process mechanisms. Not taken — separate gatekeeper daemon, forward proxy, or tunnels (deferred unless an OS-level isolation requirement arises).

## Deferred checks (backlog)

Checks 3 (scanning logs, board, and commits for in-use values), 4 (per-use audit record), and 5 (inventory of services reached without a registered command) are deferred out of the sprint #953 MVP scope.

The Go tests beside this file exercise assertions A-1 and A-2.
