#!/usr/bin/env bash
# Register `bashy site-check` (passive site review).
set -euo pipefail
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
runner=${BASHY_BIN:-bashy}
"$runner" commands add site-check \
  --set "exec.0=$runner" --set exec.1=--bashsharp --set "exec.2=$here/site-check.bsh" \
  --set synopsis='Review a site’s HTTP and TLS configuration and verify ownership' \
  --set group=platform \
  --set effects.0=read --set effects.1=write --set effects.2=exec --set effects.3=net
echo 'Registered the site-check custom command; run: bashy site-check --help'
