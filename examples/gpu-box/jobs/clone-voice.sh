#!/usr/bin/env bash
# gpu-box job: clone-voice REFERENCE OUT.wav "TEXT"
# Speaks TEXT in the voice of a short reference recording (10 to 20 s of
# plain speech). The reference must be the caller's own voice or one they
# have permission to use. Chatterbox (Resemble AI, MIT; licence read at
# source 2026-12-15). Any 8 GB NVIDIA GPU.
set -euo pipefail
REF=${1:?reference audio}; OUT=${2:?out.wav}; TEXT=${3:?text}
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/voice "$(dirname "$OUT")" && cd ~/voice
command -v ffmpeg >/dev/null || { sudo apt-get update -qq && sudo apt-get install -y -qq ffmpeg; }
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d venv ] || uv venv --python 3.11 venv
# chatterbox-tts pins its own torch; it gets a venv to itself
# its watermarking package needs pkg_resources, which newer setuptools dropped;
# without it the model fails at load with "NoneType is not callable"
uv pip install --python venv/bin/python -q chatterbox-tts "setuptools<81"
ffmpeg -v error -y -i "$REF" -ac 1 -ar 24000 ref.wav
REF_WAV=$PWD/ref.wav OUT=$OUT TEXT=$TEXT venv/bin/python - <<'PY'
import os, torchaudio as ta
from chatterbox.tts import ChatterboxTTS
m = ChatterboxTTS.from_pretrained(device="cuda")
wav = m.generate(os.environ["TEXT"], audio_prompt_path=os.environ["REF_WAV"])
ta.save(os.environ["OUT"], wav, m.sr)
PY
echo "voice $(ffprobe -v error -show_entries format=duration -of csv=p=0 "$OUT") s"
