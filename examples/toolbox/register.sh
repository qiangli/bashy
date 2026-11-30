#!/bin/sh
set -eu
directory=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
exec "${BASHY:-bashy}" commands add toolbox \
    --set "exec.0=$directory/bin/toolbox" \
    --set 'synopsis=Detect, grant and call external tools and skills' --set caps.0=json \
    --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net
