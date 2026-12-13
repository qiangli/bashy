#!/bin/sh
# Thin caller of the dag.md rolling-chain targets (Bash#, run by bashy dag):
#
#   build.sh seed VERSION BINARY           = bashy dag roll-seed VERSION=… BINARY=…
#   build.sh roll NEW_VERSION SOURCES_DIR  = bashy dag roll VERSION=… SOURCES=…
#
# Only the image.lock values to commit are printed on stdout.
set -eu
here=$(CDPATH= cd -P "$(dirname "$0")" && pwd)
case "${1:-} $#" in
  "seed 3") set -- roll-seed VERSION="$2" BINARY="$3" ;;
  "roll 3") set -- roll VERSION="$2" SOURCES="$3" ;;
  *) echo "bashy-build build: usage: build.sh seed VERSION BINARY | roll NEW_VERSION SOURCES_DIR" >&2; exit 1 ;;
esac
BASHY_BUILD_HOME=$here exec "${BASHY:-bashy}" dag --quiet --no-journal -f "$here/../../dag.md" "$@"
