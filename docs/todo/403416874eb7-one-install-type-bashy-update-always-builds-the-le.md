---
id: 403416874eb7
kind: task
title: 'one install type: bashy update always builds the lean build, so it would replace an engines build; standardize on one build (bash and Bash#, the POSIX coreutils, yoke core built in)'
seq: 3457
status: done
priority: p1
created: 2026-12-07T23:06:46.918982Z
closed: 2026-12-08T00:37:07.909322Z
---

Owner, 2026-12-07: `bashy update` must not change what kind of install a machine has, and there should be only one kind: bash and Bash#, the POSIX-required coreutils, and yoke core built in. Standardize and simplify.

Found the same day on the dev box: genie could not take a job because the installed build is the lean one, with no local model engine, and no model was named.

Facts checked:

1. `examples/update/update.bsh` always runs `dag build` (the lean build); the engines build comes only from `dag build-host`. An update on a machine holding an engines build would replace it with the lean one without saying so. That is the defect.
2. On the dev box nothing changed kind: the binary before and after the update of 12-07 is the same size, both lean.

To decide in a written plan before any code (a build and packaging change across the release, the installer, update and the engines code is a mass change under the umbrella rules):

- what the one build contains;
- what happens to the engines build and the features only it has (local models, the VM);
- whether an engine is fetched on first use, so genie works with no hosted model (`engines_common.go` already marks some engines as provisionable from the lean build);
- what genie does on a machine with neither.

Small repair until then: update records and keeps the build kind it found, and says which kind it installed.

## Owner decision, 2026-12-07 (later the same day)

"Forget about the lean build. One build." There is one bashy build. The word "lean" and the choice between two kinds go away.

Inspection the same day:

- Two build tags make the second kind today: `bashy_engines` (podman and ollama linked in process; cgo; not cross-platform) and `bashy_obs` (the observability stack, about 193 MB). They are set only by `dag build-host` and the host-release script and workflow.
- Every released binary on every platform, the installer and `bashy update` already produce the build without those tags. So that build is the one build; nothing has to change for a person who installed a release.
- 22 Go files (about 4,800 lines) carry the tags; nine places in `dag.md`, seven scripts and two workflows name them.
- On macOS the build without the tags reports no way to fetch a local model engine (`probeOllamaEngine` returns only "lean"); elsewhere `Provisionable` exists.

What "one build" then means, to be confirmed in the plan:

1. The tagged variants are removed as build kinds: `build-host`, the host-release lane, the tag matrix, and the tagged halves of the 22 files.
2. What only they had becomes something the one build fetches and runs on first use, as it already does for other managed externals: a local model engine, the VM for the cluster tier, the observability stack. Until that exists for a platform, the verb refuses and names a route that works (a hosted model for genie).
3. Product text stops saying "lean build" or "engines build" (genie's refusal, the ollama status field, help, docs).
4. `bashy update` needs no kind to preserve.

This is a mass change under the umbrella rules (a build, release and packaging change across many files): it gets its own sprint and a written plan before code. The plan must say which platforms lose a working feature between the removal and the on-demand replacement, and order the stories so none does.

## Owner, 2026-12-07: keep it simple

"Just have the update to the regular build. KISS/MVP." So no removal sprint and no plan: `bashy update`, the installer and every release already produce the regular build, and that is the one build. Nothing is removed. Done here: genie's refusal no longer speaks of a lean or an engines build; it names the route that works on the regular build (a hosted model). The tagged host build stays in the tree as a developer option and is not offered to anyone. Closed.
