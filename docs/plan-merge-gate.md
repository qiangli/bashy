# Plan: the per-merge contained gate

Sprint 850, story 4194. Operator guide: `tools/bashy-build/README.md`, "Merge gate".

## Why

The bashy-only build environment was not exercised for months. Gaps landed
one at a time and surfaced together in the rc.52 contained build: `install
-o/-g`, `tar -J`, `git checkout -B` / `submodule` / detached clone, `fetch -o`
newline, `rev-parse REV:PATH`, the strict `sh` built-in PATH rule, the `$0`
anchor, the jq adapter needing Go, purego dynamic linking. A gate that runs
on every merge to main shows each one the day it lands.

## What was built

1. `dag.md` `contained-gate` (host) and `contained-gate-image` (in the locked
   image): warm the caches, build the candidate's preflight sealed, run the
   preflight in mode `dist`, build the static linux/amd64 bashy sealed, `go
   vet` and cheap tests sealed, then `bashy self image` and the airgap smoke
   through `bashy podman`. The exit status is the verdict.
2. `tools/mergegate`, run by `dag.md` `merge-gate`: the poller, its ledger and
   the optional commit status. Service unit: `tools/mergegate/merge-gate.service.yaml`.
3. `.github/workflows/airgap-image.yml` is `workflow_dispatch` only and no
   longer scrubs podman and docker off PATH.
4. Both gate targets are in the preflight inventory, active in mode `dist`,
   so the preflight checks the commands the gate itself runs.

## Decisions

- **The dist preflight needs a four-repo source root.** Mode `dist` reads
  `dist-inputs.json` and clean checkouts of `bashy`, `bash`, `outpost` and
  `yoke` at full commits. The poller builds that root per commit; sibling
  commits come from the candidate's `go.mod` pins (the commit prefix of a
  pseudo-version, else the tag), which is the graph a standalone build uses.
  The tag is the placeholder `v0.0.0-dev`; nothing is published.
- **A warm step with network, before the sealed steps.** The preflight
  requires every module in the cache volume with `GOPROXY=off`. Without a
  warm-up each pin bump would fail the gate until someone preloaded the
  cache. `GATE_WARM=0` restores the strict preloaded-runner behaviour.
- **The candidate's own preflight is built in the image.** The gate host has
  no Go on PATH (the preflight refuses a PATH with anything but bashy), and a
  staged preflight would lag the commit under test.
- **No PATH scrub for the engine.** On Linux `bashy podman` selects the
  pinned podman-static regardless of PATH (`optional/podman`,
  `podmanSource`); the preflight already refuses the overrides.
- **The poller uses only git commands bashy serves natively**: `clone`,
  `fetch origin`, `rev-parse`, `log --first-parent --format=%H -n N`,
  `reset --hard`, `status --porcelain`. Measured on rc.51: `rev-list`,
  `clone --no-checkout` and `init --bare` are not served, and `checkout
  --detach` fails in a copied `.git`. A fresh checkout is therefore a copy of
  the mirror's `.git` plus `reset --hard`.
- **A verdict is final.** `fail` and `error` entries are not retried by the
  poll (a deterministic failure would otherwise rerun every five minutes);
  `run -sha` gates a commit again. An entry left at `running` is retried.
- **Cheap sealed tests**: `go vet ./cmd/bashy ./cmd/bash
  ./tools/bashy-build/...`, `go test ./tools/bashy-build/preflight/...` and
  the poller's module. `GATE_VET_PKGS` / `GATE_TEST_PKGS` (through
  `GATE_IMAGE_ARGS`) change the selection.

## Not proven on the dev box

No containers run on the dev box, so these are for the gate host at review:

- the whole gate end to end in the locked image, and its warm duration
  against the ten-minute target;
- `go mod download` in every warmed module directory, and the nFPM install;
- removal of a run tree owned by the image's user under rootless podman (the
  poller falls back to `bashy podman unshare rm -rf` and says how to remove
  it otherwise);
- the poller tests inside the image, where `bashy` is the image's release.
