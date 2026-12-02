---
id: b54af0cd2818
kind: bug
title: 'managed gh adapter rejects --json the GitHub CLI accepts (bashy: --json unsupported for gh)'
seq: 3374
status: todo
priority: p1
labels:
    - release
created: 2026-12-02T16:39:58.924296Z
---

Found by the rc.43 release (2026-12-02): the bashy-release skill-script runs under
`bashy --bashsharp`; its `gh release view TAG --json ...` failed with
`bashy: --json unsupported for gh` (rc 2). Reproduced: inside bashy (and its
`sh -c`), `command -v gh` prints `gh` (bashy's verb), not the GitHub CLI path.

Root cause (product): bashy manages `gh` as an optional adapter
(internal/agentos/adapter_dispatch.go:210, `"gh": {"optional", "gh"}`), and the
common-options layer (internal/agentos/common_options.go:223) treats `--json` as
a bashy common option the adapter does not declare natively, so it refuses it.
The GitHub CLI accepts `--json` on most subcommands (`release view`, `run list`,
`pr view`, ...). Scripts that call `gh ... --json` work in bash and fail in bashy.

rc.43 worked around it in the skill only (cloudbox 970a63b: the skill calls the
binary through `$GH` = `type -P gh`). The product fix is after rc.43:
- gh's native `--json` passes through to the GitHub CLI (declare it native for
  gh, or pass unknown-to-the-adapter flags through for managed foreign CLIs);
- regression test: inside bashy, `gh release view <tag> -R <repo> --json isDraft`
  (with a fake gh on PATH that records argv) receives `--json isDraft` unchanged.
