#!/usr/bin/env bash
# gpu-box job: wan-talk IMAGE AUDIO OUT.mp4 "PROMPT" [STEPS]
# A clip of the subject in IMAGE speaking or singing AUDIO: mouth and body
# follow the sound, and the clip is as long as the audio. Works for people
# and animals. Wan 2.2 S2V-14B (code and weights Apache-2.0, read at source
# 2026-12-15, source commit 1ea34ff4). One NVIDIA GPU with 80 GB, 60 GB of
# disk for the weights. STEPS defaults to 40; each 5 s of audio is one segment
# of STEPS steps at about 20 s a step. Settings: TALK_SIZE (an area, default 832*480; the
# clip takes the image's aspect ratio), TALK_SEED.
set -euo pipefail
IMG=${1:?image}; AUDIO=${2:?audio}; OUT=${3:?out.mp4}; PROMPT=${4:?prompt}; STEPS=${5:-40}
WAN_COMMIT=1ea34ff48f87168174e12956e200b1d908b1c5ff
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/talk "$(dirname "$OUT")" && cd ~/talk
BIG=$HOME/talk
for d in /ephemeral /mnt /data; do
  [ -d "$d" ] && [ "$(df -Pk "$d" | awk 'NR==2{print $4}')" -gt "$(df -Pk "$HOME" | awk 'NR==2{print $4}')" ] && { sudo mkdir -p "$d/talk" && sudo chown "$USER" "$d/talk" && BIG=$d/talk; break; }
done
command -v ffmpeg >/dev/null || { sudo apt-get update -qq && sudo apt-get install -y -qq ffmpeg; }
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d Wan2.2 ] || git clone -q https://github.com/Wan-Video/Wan2.2.git
git -C Wan2.2 checkout -q "$WAN_COMMIT"
# flash_attn is optional and slow to build: route every direct call to Wan's
# own PyTorch attention fallback (local copy only, upstream untouched).
# (grep finds nothing on a second run, which is not a failure)
{ grep -rlE '^from \.+[a-z_.]*attention import flash_attention$' Wan2.2/wan || true; } | while read -r f; do
  sed -i -E 's/^(from \.+[a-z_.]*attention import) flash_attention$/\1 attention as flash_attention/' "$f"
done
[ -d venv ] || uv venv --python 3.11 venv
grep -v -iE '^(flash_attn|#)' Wan2.2/requirements.txt > req.txt
uv pip install --python venv/bin/python -q torch torchvision torchaudio --index-url "${TORCH_INDEX:-https://download.pytorch.org/whl/cu128}"
uv pip install --python venv/bin/python -q -r req.txt "huggingface_hub[cli]" decord librosa peft einops soundfile
[ -f "$BIG/Wan2.2-S2V-14B/.complete" ] || { HF_HOME=$BIG/hf venv/bin/hf download Wan-AI/Wan2.2-S2V-14B --local-dir "$BIG/Wan2.2-S2V-14B" >/dev/null && touch "$BIG/Wan2.2-S2V-14B/.complete"; }
ffmpeg -v error -y -i "$AUDIO" -ac 1 -ar 16000 in.wav
t0=$SECONDS
( cd Wan2.2 && ../venv/bin/python generate.py --task s2v-14B --size "${TALK_SIZE:-832*480}" --ckpt_dir "$BIG/Wan2.2-S2V-14B/" \
    --offload_model True --convert_model_dtype --base_seed "${TALK_SEED:-7}" --sample_steps "$STEPS" --prompt "$PROMPT" \
    --image "$IMG" --audio "$HOME/talk/in.wav" --save_file "$HOME/talk/raw.mp4" ) > talk.log 2>&1 \
  || { echo "render failed:"; grep -vE '^\s*$' talk.log | grep -m1 -B2 -A8 -E 'Error|Traceback'; tail -3 talk.log; exit 1; }
# keep the picture, lay the original audio under it at full quality
ffmpeg -v error -y -i raw.mp4 -i "$AUDIO" -map 0:v -map 1:a -c:v copy -c:a aac -b:a 192k -shortest "$OUT"
echo "talk seconds=$((SECONDS-t0)) $(ffprobe -v error -show_entries stream=codec_type,width,height,duration -of csv=p=0 "$OUT" | tr '\n' ' ')"
