# Run in the disposable network-disabled build stage. Bootstrap from
# the previous image's Go tree (or the verified seed tree for roll-seed).
set -euo pipefail
previous=$1
src=$2
target=$3
version=$4
BASHY_EXE=$5
[[ -x $previous/bin/go && ! -e $target ]] || { echo "invalid Go bootstrap or occupied output" >&2; exit 1; }
export CGO_ENABLED=0 GOTOOLCHAIN=local GOENV=off GOPROXY=off GOWORK=off
export GOMAXPROCS=4
mkdir -p "$target"
target=$(cd "$target" && pwd -P)
for stage in first second; do
  dir=$target/$stage
  mkdir -p "$dir"
  tar -C "$dir" -xzf "$src"
  (
    cd "$dir/go/src"
    export GOROOT_BOOTSTRAP="$previous" GOCACHE="$dir/cache"
    "$BASHY_EXE" make.bash
    cd ..
    [[ $(bin/go version) == "go version go$version linux/amd64" ]] || { echo "unexpected Go version" >&2; exit 1; }
    [[ -x bin/gofmt && -x pkg/tool/linux_amd64/compile && -x pkg/tool/linux_amd64/link ]]
    LC_ALL=C sha256sum bin/* pkg/tool/linux_amd64/* > "$dir/manifest"
  )
  previous=$dir/go
done
cmp "$target/first/manifest" "$target/second/manifest" || { echo "Go bootstrap fixed point failed" >&2; exit 1; }
cp "$target/second/manifest" "$target/second/go/GO-FIXED-POINT.sha256"
