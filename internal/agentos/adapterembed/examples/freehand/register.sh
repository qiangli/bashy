#!/usr/bin/env bash
# Register `bashy freehand` (the Freehand agent harness with bashy as its shell).
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
runner=${BASHY_BIN:-bashy}
"$runner" commands add freehand \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$here/freehand.bsh" \
  --set synopsis='Run the Freehand agent harness with bashy as its shell, and compare shells under it' \
  --set group=agents \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net
echo 'Registered the freehand custom command; run: bashy freehand --help'
