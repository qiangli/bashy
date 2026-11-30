#!/bin/sh
set -eu
directory=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
exec "${BASHY:-bashy}" commands add toolbox \
    --set "exec.0=$directory/bin/toolbox" \
    --set 'synopsis=Attach, grant and call external MCP tools' --set caps.0=json \
    --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net
