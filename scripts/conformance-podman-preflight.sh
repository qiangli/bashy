# Shared by the sealed gate and direct conformance image builds.
conformance_podman_preflight() {
  [ "$(uname -s)" = Linux ] || return 0
  if command -v iptables >/dev/null 2>&1 || command -v nft >/dev/null 2>&1; then
    return 0
  fi

  local dir tool
  for dir in "$@"; do
    for tool in iptables nft; do
      if [ -f "$dir/$tool" ] && [ -x "$dir/$tool" ]; then
        printf 'Podman network setup needs iptables or nft. %s is in %s but is missing from PATH.\n' "$tool" "$dir" >&2
        printf '%s\n' 'Run this command, then rerun the same command you started with:' \
          '  export PATH="$PATH:/usr/sbin:/sbin"' >&2
        return 2
      fi
    done
  done
  return 0
}
