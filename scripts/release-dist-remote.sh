# Run by the gate's bashy. Keep the fresh tree and outputs for review.
set -euo pipefail
tag=$1 commit=$2 module=$3
root=$(mktemp -d "${TMPDIR:-/tmp}/bashy-dist.XXXXXXXX")
echo "release source and evidence root: $root"
cd "$root"
git clone "https://$module.git" bashy
git -C bashy checkout --detach "$commit"
printf '{"tag":"%s","sources":{"bashy":{"path":"bashy","commit":"%s"}' "$tag" "$commit" > dist-inputs.json
for name in bash outpost yoke; do
  sibling=${module%/*}/$name
  version=$(awk -v m="$sibling" '$1==m {print $2} $1=="require" && $2==m {print $3}' bashy/go.mod)
  [[ -n $version ]] || { echo "missing $sibling pin" >&2; exit 1; }
  rev=$version
  [[ $version =~ -([0-9a-f]{12})$ ]] && rev=${BASH_REMATCH[1]}
  git clone "https://$sibling.git" "$name"
  git -C "$name" checkout --detach "$rev"
  sha=$(git -C "$name" rev-parse HEAD)
  printf ',"%s":{"path":"%s","commit":"%s"}' "$name" "$name" "$sha" >> dist-inputs.json
done
printf '}}\n' >> dist-inputs.json
git -C yoke submodule update --init external/ollama/src external/podman/src
cd bashy
image() { bashy dag image-run "RUN_SRC=$root" "RUN_CMD=$1"; }
image 'set -e; for m in bashy bashy/tools/release bash outpost yoke; do (cd /work/$m && GOWORK=off go mod download); done'
image 'cd /work/bashy && mkdir -p bin && CGO_ENABLED=0 go build -buildvcs=false -o bin/bashy-build-preflight ./tools/bashy-build/preflight'
verify='set -e; for m in bashy bashy/tools/release bash outpost yoke; do (cd /work/$m && GOWORK=off go mod verify); done'
image "$verify"
bashy dag dist "DIST_SOURCE_ROOT=$root"
image "$verify"
image 'cd /work/bashy && test -s /work/dist/release-assets.json && LOCAL_DIST_MANIFEST=/work/dist/release-assets.json LOCAL_RELEASE_GATE_OUT=/work/receipt /bashy dag receipt'
echo "Review $root/dist and $root/receipt/evidence.json"
