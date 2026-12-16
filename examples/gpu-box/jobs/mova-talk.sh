#!/usr/bin/env bash
# gpu-box job: mova-talk IMAGE WIDTH HEIGHT "PROMPT"
# One clip with voice, lip sync and scene sound generated together with the
# picture, from a first-frame image and a prompt that quotes the spoken line.
# MOVA-360p (OpenMOSS, code and weights Apache-2.0, read at source 2026-12-15).
# Needs about 48 GB of GPU memory with --offload cpu, 67 GB of host memory and
# 80 GB of disk for the weights. Proven 2026-12-15 at commit b8cf0252: one 8 s
# clip in 27 min on an 80 GB card. Output: ~/mova/talk.mp4.
set -euo pipefail
IMG=${1:?image}; W=${2:?width}; H=${3:?height}; PROMPT=${4:?prompt}
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/mova && cd ~/mova
# The weights are 78 GB: use the largest writable disk, not a small root disk.
BIG=$HOME/mova
for d in /ephemeral /mnt /data; do
  [ -d "$d" ] && [ "$(df -Pk "$d" | awk 'NR==2{print $4}')" -gt "$(df -Pk "$HOME" | awk 'NR==2{print $4}')" ] && { sudo mkdir -p "$d/mova" && sudo chown "$USER" "$d/mova" && BIG=$d/mova; break; }
done
nvidia-smi --query-gpu=name,memory.total,driver_version --format=csv,noheader
command -v ffmpeg >/dev/null || { sudo apt-get update -qq && sudo apt-get install -y -qq ffmpeg; }
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d MOVA ] || git clone -q https://github.com/OpenMOSS/MOVA.git
[ -z "${MOVA_COMMIT:-}" ] || git -C MOVA checkout -q "$MOVA_COMMIT"
echo "MOVA commit $(git -C MOVA rev-parse HEAD)"
[ -d venv ] || uv venv --python 3.13 venv
# The wheel must match the host driver's CUDA level. Without the transformers
# floor the resolver picks a 2021 release that cannot build; bitsandbytes is
# imported at start although only training uses it.
uv pip install --python venv/bin/python -q torch torchvision torchaudio --index-url "${TORCH_INDEX:-https://download.pytorch.org/whl/cu128}"
( cd MOVA && uv pip install --python ../venv/bin/python -q -e . "transformers>=4.50,<5" "tokenizers>=0.20" bitsandbytes "huggingface_hub[cli]" )
[ -f "$BIG/MOVA-360p/.complete" ] || { HF_HOME=$BIG/hf venv/bin/hf download OpenMOSS-Team/MOVA-360p --local-dir "$BIG/MOVA-360p" >/dev/null && touch "$BIG/MOVA-360p/.complete"; }
t0=$SECONDS
( cd MOVA && ../venv/bin/torchrun --nproc_per_node=1 scripts/inference_single.py --ckpt_path "$BIG/MOVA-360p/" --cp_size 1 \
    --height "$H" --width "$W" --prompt "$PROMPT" --ref_path "$IMG" --output_path "$HOME/mova/talk.mp4" --seed "${MOVA_SEED:-42}" --offload cpu ) > talk.log 2>&1 \
  || { echo "render failed:"; grep -vE '^\s*$' talk.log | grep -m1 -B2 -A6 -E 'Error|Traceback' ; exit 1; }
echo "render seconds=$((SECONDS-t0)) $(ffprobe -v error -show_entries stream=codec_type,width,height,duration -of csv=p=0 ~/mova/talk.mp4 | tr '\n' ' ')"
