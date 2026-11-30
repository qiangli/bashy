#!/bin/sh
set -eu
# On Windows bashy reports $0 with backslashes and dirname splits on / only
# (bashy todo filed 2026-11-30); normalise before taking the folder.
self=$(printf '%s\n' "$0" | sed 's#\\#/#g')
# pwd -W (Windows only) gives the C:/ form: bashy's Go loader cannot find
# toolbox's go.mod from a /c/ path outside the folder (Sprint 756 A1).
directory=$(CDPATH='' cd -- "$(dirname -- "$self")" && { pwd -W 2>/dev/null || pwd -P; })
exec "${BASHY:-bashy}" commands add toolbox \
    --set "exec.0=$directory/bin/toolbox" \
    --set 'synopsis=Detect, grant and call external tools and skills' --set caps.0=json \
    --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net
