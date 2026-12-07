---
id: 403416874eb7
kind: task
title: 'one install type: bashy update always builds the lean build, so it would replace an engines build; standardize on one build (bash and Bash#, the POSIX coreutils, yoke core built in)'
seq: 3457
status: todo
priority: p1
created: 2026-12-07T23:06:46.918982Z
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
