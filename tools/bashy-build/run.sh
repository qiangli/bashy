#!/bin/sh
# Thin caller of the dag.md target `image-run`, kept for the scripts that take
# a runner path. The runner itself is Bash# in dag.md:
#
#   tools/bashy-build/run.sh SRC_DIR -- COMMAND...
#   = bashy dag image-run RUN_SRC=SRC_DIR RUN_CMD='COMMAND...'
#
# `bashy dag` reports any failure as status 1; this returns the container's
# own exit status, which image-run writes to BASHY_BUILD_STATUS_FILE.
set -eu
here=$(CDPATH= cd -P "$(dirname "$0")" && pwd)
[ $# -ge 3 ] && [ "$2" = "--" ] || { echo "bashy-build run: usage: run.sh SRC_DIR -- COMMAND..." >&2; exit 1; }
src=$1
shift 2
status_file=$(mktemp)
trap 'rm -f "$status_file"' EXIT
BASHY_BUILD_HOME=$here BASHY_BUILD_STATUS_FILE=$status_file \
  "${BASHY:-bashy}" dag --quiet --no-journal -f "$here/../../dag.md" image-run RUN_SRC="$src" RUN_CMD="$*" || :
read -r status < "$status_file" || status=1
exit "${status:-1}"
