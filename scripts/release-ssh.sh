# Sourced by release-dist and release-qa on the manager.
release_ssh() {
  local lane=$1 host=$2 command=$3 limit=${BASHY_RELEASE_LANE_TIMEOUT:-20m} rc
  local -a transport
  case ${BASHY_RELEASE_SSH:-ssh} in
    ssh) transport=(ssh -o BatchMode=yes -- "$host");;
    'bashy outpost ssh') transport=("$BASHY" outpost ssh "$host" --);;
    *) echo 'BASHY_RELEASE_SSH must be ssh or "bashy outpost ssh"' >&2; return 2;;
  esac
  "$BASHY" timeout -s KILL "$limit" "${transport[@]}" "$command" && return 0
  rc=$?
  if [[ $rc == 124 ]]; then echo "release lane $lane timed out after $limit" >&2; fi
  return "$rc"
}
