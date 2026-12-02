#!/usr/bin/env bash
# Run with BASHY_BIN pointing to the candidate. Only the narration and upload
# subprocesses are replaced. The renderer still uses ffmpeg and real PNGs.
set -euo pipefail

repo=$(cd "$(dirname "$0")/../../.." && pwd)
candidate=${BASHY_BIN:-$(command -v bashy)}
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
export BASHY_HINTS=off
export SHOWCASE_FIXTURE="$scratch" BASHY_SHOWCASE_BASHY_BIN="$scratch/fake-door"
cat > "$BASHY_SHOWCASE_BASHY_BIN" <<'PY'
#!/usr/bin/env python3
import json
import os
from pathlib import Path
import subprocess
import sys

args = sys.argv[1:]
root = Path(os.environ["SHOWCASE_FIXTURE"])
if args[0] == "narrate":
    assert args[1:5] == ["--route", "oss", "--json", "--out"]
    output = Path(args[5]) / "voice.wav"
    request = json.loads(Path(args[6]).read_text())
    assert request["text"]
    with (root / "narration.log").open("a") as log:
        print(request["text"], file=log)
    subprocess.run(["ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i",
                    "sine=frequency=440:sample_rate=48000:duration=0.2", str(output)], check=True)
    print(json.dumps({"outcome": "success", "outputs": [{"path": str(output), "media_type": "audio/wav"}]}))
elif args[:2] == ["approve", "request"]:
    operation = args[args.index("--") + 1:]
    (root / "approval.json").write_text(json.dumps({
        "state": "pending", "argv": operation, "expires": "2099-01-01T00:00:00Z",
    }))
    print('{"id":"fixture-id"}')
elif args == ["approve", "show", "fixture-id", "--json"]:
    print((root / "approval.json").read_text())
elif args[:2] == ["google", "youtube-upload"]:
    assert Path(json.loads(args[2].split(":=", 1)[1])).stat().st_size
    with (root / "upload.log").open("a") as log:
        print(args[4], file=log)
else:
    raise AssertionError(args)
PY
chmod +x "$BASHY_SHOWCASE_BASHY_BIN"

showcase() { "$candidate" --bashsharp "$repo/examples/showcase/showcase.bsh" "$@"; }
refused() {
    local expected=$1
    shift
    if showcase "$@" >"$scratch/refusal.log" 2>&1; then
        echo "expected refusal: $*" >&2
        exit 1
    fi
    cat "$scratch/refusal.log"
    grep -Fq -- "$expected" "$scratch/refusal.log"
}

demo="$scratch/demo with spaces"
showcase init "$demo"
refused 'File exists' init "$demo"
showcase preview "$demo"
test -s "$demo/preview/contact-sheet.png"
test "$(find "$demo/preview" -name 'shot-*.png' | wc -l | tr -d ' ')" = 3
showcase preview "$demo" --short
test "$(find "$demo/preview-short" -name 'shot-*.png' | wc -l | tr -d ' ')" = 2

showcase render "$demo"
test "$(wc -l < "$scratch/narration.log" | tr -d ' ')" = 3
grep -Fq 'Here is one idea for a friendlier neighborhood library.' "$scratch/narration.log"
ffprobe -v error -show_entries stream=codec_name:format=duration:format_tags=title -of json "$demo/concept.mp4" |
    python3 -c 'import json,sys; video=json.load(sys.stdin); assert {s["codec_name"] for s in video["streams"]} == {"h264","aac"}; assert 9.9 <= float(video["format"]["duration"]) < 10.5; assert "(Concept draft)" in video["format"]["tags"]["title"]'
showcase render "$demo" --short
test -s "$demo/concept-short.mp4"

showcase publish "$demo" --to youtube --dry-run | python3 -c 'import json,sys; plan=json.load(sys.stdin); assert plan["dry_run"] and "privacy=unlisted" in plan["argv"] and not plan["requires_approval"]'
BASHY_OFFLINE=1 refused 'requires network access' publish "$demo" --to youtube --account creator@example.test
refused 'awaits the creator' publish "$demo" --to youtube --privacy public --account creator@example.test
public=(publish "$demo" --to youtube --privacy public --approval fixture-id)
refused 'needs a current creator approval' "${public[@]}" --account creator@example.test
python3 - "$scratch/approval.json" <<'PYTHON'
import json
from pathlib import Path
import sys

path = Path(sys.argv[1])
approval = json.loads(path.read_text())
approval.update(state="allow", decision={"via": "human"})
path.write_text(json.dumps(approval))
PYTHON
refused '--approval is for an explicitly public upload' publish "$demo" --to youtube --account creator@example.test --approval fixture-id
refused 'needs a current creator approval' "${public[@]}" --account other@example.test
test ! -e "$scratch/upload.log"
showcase "${public[@]}" --account creator@example.test
printf 'different cut' >> "$demo/concept.mp4"
refused 'needs a current creator approval' "${public[@]}" --account creator@example.test
showcase publish "$demo" --short --to youtube --account creator@example.test
diff -u <(printf 'privacy=public\nprivacy=unlisted\n') "$scratch/upload.log"
# Exercise the remaining layouts by adding a thread, a title card and an
# image sourced from the initial preview.
cp "$demo/preview/shot-001.png" "$demo/fixture.png"
python3 - "$demo/storyboard.yaml" <<'PYTHON'
from pathlib import Path
import sys

path = Path(sys.argv[1])
story = path.read_text()
shots = """
  - {id: notes, kind: thread, text: Discuss the change, narration: '', seconds: 1, messages: [Try a large sign, Ask the visitors]}
  - {id: result, kind: caption, text: One small change can make a difference, narration: '', seconds: 1}
  - {id: still, kind: image, text: A snapshot of the plan, narration: '', seconds: 1, image: fixture.png}
"""
path.write_text(story.replace("\nshort:", shots + "short:"))
PYTHON
showcase preview "$demo"
test "$(find "$demo/preview" -name 'shot-*.png' | wc -l | tr -d ' ')" = 6
echo 'showcase smoke passed'
