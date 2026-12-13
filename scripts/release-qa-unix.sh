set -euo pipefail
os=$1 tag=$2 commit=$3
[[ $(uname -s | tr A-Z a-z) == "$os" ]]
scratch=$(mktemp -d)
conf=/etc/containers/containers.conf
plant=
as_root=()
if [[ $os == linux && $EUID != 0 ]]; then as_root=(sudo -n); fi
cleanup() {
  if [[ -n ${plant:-} ]]; then
    if [[ $conf -ef $plant ]]; then "${as_root[@]}" rm -f "$conf"; fi
    "${as_root[@]}" rm -f "$plant"
  fi
  rm -rf "$scratch"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
export HOME="$scratch" BASHY_HOME="$scratch/.bashy"
curl -fsSL https://dhnt.io/install.sh -o "$scratch/install.sh"
sh "$scratch/install.sh" --no-service --version "$tag" --dir "$scratch/bin"
bin=$scratch/bin/bashy
version=$("$bin" --version)
[[ $version == *"bashy-${tag%-dev} "* || $version == *"bashy-${tag%-dev}" ]]
[[ $("$bin" -c 'echo $((6*7))') == 42 ]]
"$bin" src fetch bashy
checkout=$("$bin" src path bashy)
cd "$checkout"
[[ $("$bin" git rev-parse HEAD) == "$commit" ]]
"$bin" dag qa "BASHY_TEST_VERSION=$tag"
if [[ $os == linux ]]; then
  "$bin" oci run --rm --network=none docker.io/library/busybox:1.37 true
  if [[ ! -e $conf && ! -L $conf ]]; then
    "${as_root[@]}" mkdir -p /etc/containers
    plant=$("${as_root[@]}" mktemp "$conf.XXXXXX")
    printf '[network]\nfirewall_driver = "iptables"\n' | "${as_root[@]}" tee "$plant" >/dev/null
    "${as_root[@]}" chmod 644 "$plant"
    "${as_root[@]}" ln "$plant" "$conf"
  fi
  "$bin" oci run --rm --network=bridge docker.io/library/busybox:1.37 sh -ec 'ip route | grep -q "^default "'
fi
