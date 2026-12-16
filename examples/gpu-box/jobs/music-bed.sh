#!/usr/bin/env bash
# gpu-box job: music-bed SECONDS "PROMPT" ["LYRICS"]
# One track, instrumental or, with LYRICS, sung by the model's own voice, from ACE-Step 1.5 (MIT, pinned commit) through its
# local REST API, the same recipe as examples/oss-rods/song-acestep.bsh.
# Proven 2026-12-15 and 16: a track in under a minute. With lyrics ask for 40 s
# or more: a 24 s take stayed instrumental, a 40 s take sang from about 9 s.
# The job cannot tell whether a voice is there: listen before building on it.
# Output: ~/music/bed.wav.
set -euo pipefail
SECS=${1:?seconds}; PROMPT=${2:?prompt}; LYRICS=${3:-}
PIN=ca1e85fe9430179831e6bc6be790c332190a3866
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/music && cd ~/music
command -v ffmpeg >/dev/null || { sudo apt-get update -qq && sudo apt-get install -y -qq ffmpeg; }
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d ACE-Step-1.5 ] || git clone -q https://github.com/ACE-Step/ACE-Step-1.5.git
cd ACE-Step-1.5 && git checkout -q "$PIN" && uv sync -q
export ACESTEP_INIT_LLM=false
curl -fsS --max-time 5 http://localhost:18001/v1/models >/dev/null 2>&1 || nohup uv run acestep-api --port 18001 > ../api.log 2>&1 &
for i in $(seq 1 120); do curl -fsS --max-time 5 http://localhost:18001/v1/models >/dev/null 2>&1 && break; sleep 5; done
curl -fsS --max-time 5 http://localhost:18001/v1/models >/dev/null || { echo "API_NOT_UP"; tail -15 ../api.log; exit 1; }
SECS=$SECS PROMPT=$PROMPT LYRICS=$LYRICS python3 - <<'PY'
import json, os, time, urllib.request
base = "http://localhost:18001"
def post(path, payload):
    req = urllib.request.Request(base + path, data=json.dumps(payload).encode(), headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=600) as r: body = json.load(r)
    if body.get("code") != 200: raise RuntimeError(f"{path}: {body}")
    return body["data"]
task = post("/release_task", {"prompt": os.environ["PROMPT"], "lyrics": os.environ.get("LYRICS", ""), "audio_format": "wav", "audio_duration": float(os.environ["SECS"]), "seed": 436})
tid = task.get("task_id", task.get("id"))
for _ in range(300):
    time.sleep(6)
    res = post("/query_result", {"task_id_list": [tid]})
    items = res if isinstance(res, list) else res.get("results", res.get("tasks", []))
    st = items[0] if items else {}
    status = st.get("status", st.get("code", 0))
    if status == 1:
        result = st.get("result", [])
        result = json.loads(result) if isinstance(result, str) else result
        if isinstance(result, dict): result = [result]
        url = st.get("file") or (st.get("files") or [""])[0] or (result[0].get("file", "") if result else "")
        if url.startswith("/"): url = base + url
        with urllib.request.urlopen(url, timeout=600) as r, open(os.path.expanduser("~/music/bed.wav"), "wb") as f: f.write(r.read())
        got = (result[0].get("lyrics") or "") if result else ""
        print(f"TRACK_OK lyrics_sent={len(os.environ.get('LYRICS', ''))} lyrics_used={len(got)} metas={result[0].get('metas') if result else None}"); break
    if status == 2: raise RuntimeError(f"generation failed: {st}")
else: raise RuntimeError("timed out")
PY
ffprobe -v error -show_entries format=duration -of csv=p=0 ~/music/bed.wav
