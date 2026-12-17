#!/bin/sh
# Change the list of sites the elf watches. This is the change a person asks
# for in plain words ("also watch the blog"); the policy is generated from
# the list, so the sandbox can reach a site only after it is listed here.
#   sh watch.sh add NAME PORT [HOST]   add a site; the previous list is kept
#   sh watch.sh undo                   put the previous list back
#   sh watch.sh list                   print the list
# ELF_WATCH names the list file (default: watch.yaml next to this script).
set -eu
here=$(dirname "$0")
watch=${ELF_WATCH:-$here/watch.yaml}
run='sh examples/on-call-elf/watch.sh'
die() { printf 'FAIL: %s; fix: %s\n' "$1" "$2" >&2; exit 1; }
[ -r "$watch" ] || die "the watch list $watch is missing" "restore it: git checkout examples/on-call-elf/watch.yaml"
case ${1:-} in
  list) cat "$watch" ;;
  add)
    name=${2:-} port=${3:-} host=${4:-host.openshell.internal}
    case $name in
      ''|*[!a-z0-9_-]*|[!a-z]*) die "the site name must be lowercase letters, digits, - or _, starting with a letter" "$run add blog 8931" ;;
    esac
    case $port in
      ''|*[!0-9]*) die "the port must be a number from 1 to 65535" "$run add $name 8931" ;;
    esac
    [ "$port" -ge 1 ] && [ "$port" -le 65535 ] || die "the port must be a number from 1 to 65535" "$run add $name 8931"
    case $host in
      ''|*[!A-Za-z0-9.-]*) die "the host must be a DNS name or address" "$run add $name $port host.openshell.internal" ;;
    esac
    ! grep -q "^- name: $name\$" "$watch" || die "the site $name is already on the list" "$run list"
    cp "$watch" "$watch.prev" || die "cannot keep the previous list at $watch.prev" "check the folder is writable: ls -ld $(dirname "$watch")"
    printf -- '- name: %s\n  host: %s\n  port: %s\n' "$name" "$host" "$port" >> "$watch"
    echo "watch: added $name ($host:$port); undo with: $run undo" ;;
  undo)
    [ -f "$watch.prev" ] || die "there is no previous list to put back" "$run list"
    mv "$watch.prev" "$watch"
    echo "watch: the previous list is back" ;;
  *) die "unknown task" "$run add NAME PORT [HOST], $run undo or $run list" ;;
esac
