#!/usr/bin/env bash
# gpu-box job: wan-chain [STILL]
# Three 5 s clips from one still; each clip starts from the last frame of the
# one before. Wan 2.2 TI2V-5B (code and weights Apache-2.0, read at source
# 2026-12-15), one NVIDIA GPU with 24 GB or more. Proven 2026-12-15 on a
# 48 GB card: about 19 min per clip at 50 steps.
# Output in ~/chain/out: clip1-3.mp4, chain.mp4, contact.png and, on stdout,
# the seam SSIM and the brightness, saturation and edge numbers per frame.
# Settings: CHAIN_SIZE (an area), CHAIN_FRAMES, CHAIN_SEED, CHAIN_TORCH_INDEX,
# CHAIN_PROMPT1..3.
set -euo pipefail
ROOT=${CHAIN_ROOT:-$HOME/chain}
WAN_COMMIT=1ea34ff48f87168174e12956e200b1d908b1c5ff
SIZE=${CHAIN_SIZE:-1280*704}           # an area; the clip takes the still's aspect ratio
FRAMES=${CHAIN_FRAMES:-121}          # 121 frames at 24 fps = 5 s
SEED=${CHAIN_SEED:-7}
STILL=${1:-}
PROMPTS=(
  "${CHAIN_PROMPT1:-The white cat on the surfboard turns its head slowly toward the camera, gentle waves, steady camera, natural light.}"
  "${CHAIN_PROMPT2:-The cat lowers its body and the surfboard glides forward on a small wave, water spray, steady camera, same light.}"
  "${CHAIN_PROMPT3:-The cat sits up again as the wave settles, the camera slowly pushes in on its face, same light.}"
)
mkdir -p "$ROOT/out"; cd "$ROOT"

setup() {
  nvidia-smi --query-gpu=name,memory.total --format=csv,noheader
  command -v ffmpeg >/dev/null || { sudo apt-get update -qq && sudo apt-get install -y -qq ffmpeg; }
  command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
  export PATH="$HOME/.local/bin:$PATH"
  [ -d Wan2.2 ] || git clone -q https://github.com/Wan-Video/Wan2.2.git
  git -C Wan2.2 checkout -q "$WAN_COMMIT"
  # flash_attn is optional and slow to build; route the model's direct call to
  # Wan's own PyTorch attention fallback (local copy only, upstream untouched).
  sed -i 's/^from .attention import flash_attention$/from .attention import attention as flash_attention/' Wan2.2/wan/modules/model.py
  [ -d venv ] || uv venv --python 3.11 venv
  # TI2V only: skip flash_attn (Wan falls back to PyTorch attention) and the
  # speech/animate extras.
  grep -v -iE '^(flash_attn|#)' Wan2.2/requirements.txt > req.txt
  # the wheel must match the host driver CUDA level (CHAIN_TORCH_INDEX), not the newest
  uv pip install --python venv/bin/python -q --reinstall-package torch --reinstall-package torchvision --reinstall-package torchaudio torch torchvision torchaudio --index-url "${CHAIN_TORCH_INDEX:-https://download.pytorch.org/whl/cu128}"
  uv pip install --python venv/bin/python -q -r req.txt "huggingface_hub[cli]" decord librosa peft einops
  [ -f Wan2.2-TI2V-5B/Wan2.2_VAE.pth ] || venv/bin/huggingface-cli download Wan-AI/Wan2.2-TI2V-5B --local-dir Wan2.2-TI2V-5B >/dev/null
  if [ -n "$STILL" ]; then cp "$STILL" out/still.jpg; else cp -n Wan2.2/examples/i2v_input.JPG out/still.jpg; fi
  venv/bin/python -c 'import torch;print("TORCH",torch.__version__,torch.cuda.get_device_name(0))'
  echo SETUP_OK
}

last_frame() { # clip.mp4 frame.png : the exact final decoded frame
  local n; n=$(ffprobe -v error -count_frames -select_streams v:0 -show_entries stream=nb_read_frames -of csv=p=0 "$1")
  ffmpeg -v error -y -i "$1" -vf "select=eq(n\,$((n-1)))" -vframes 1 "$2"
}

render() {
  local img=out/still.jpg i
  for i in 1 2 3; do
    if [ ! -s "out/clip$i.mp4" ]; then
      local t0=$SECONDS
      ( cd Wan2.2 && ../venv/bin/python generate.py --task ti2v-5B --size "$SIZE" --frame_num "$FRAMES" \
          --ckpt_dir ../Wan2.2-TI2V-5B --offload_model True --convert_model_dtype --t5_cpu \
          --base_seed "$SEED" --image "../$img" --prompt "${PROMPTS[$((i-1))]}" \
          --save_file "../out/clip$i.mp4" ) > "out/clip$i.log" 2>&1 || { echo "CLIP $i FAILED:"; tail -5 "out/clip$i.log"; exit 1; }
      echo "CLIP $i seconds=$((SECONDS-t0)) from=$img sha256=$(sha256sum "out/clip$i.mp4" | cut -c1-16)"
    fi
    last_frame "out/clip$i.mp4" "out/last$i.png"
    img="out/last$i.png"
  done
  echo RENDER_OK
}

stat1() { # image -> "YAVG SATAVG sharpness": brightness, saturation, edge energy
  local y s e
  read -r y s < <(ffmpeg -v error -i "$1" -vf signalstats,metadata=print:file=- -f null - | awk -F= '/YAVG/{y=$2}/SATAVG/{s=$2}END{print y, s}')
  e=$(ffmpeg -v error -i "$1" -vf "edgedetect=mode=colormix:high=0,format=gray,signalstats,metadata=print:file=-" -f null - | awk -F= '/YAVG/{print $2}')
  echo "$y $s $e"
}

report() {
  local i
  for i in 1 2 3; do echo "file 'clip$i.mp4'"; done > out/list.txt
  ffmpeg -v error -y -f concat -safe 0 -i out/list.txt -c copy out/chain.mp4
  ffmpeg -v error -y -i out/clip1.mp4 -vf "select=eq(n\,0)" -vframes 1 out/first1.png
  ffmpeg -v error -y -i out/clip2.mp4 -vf "select=eq(n\,0)" -vframes 1 out/first2.png
  ffmpeg -v error -y -i out/clip3.mp4 -vf "select=eq(n\,0)" -vframes 1 out/first3.png
  # contact sheet: start and end of each clip, left to right in time
  ffmpeg -v error -y -i out/still.jpg -i out/first1.png -i out/last1.png -i out/first2.png -i out/last2.png -i out/first3.png -i out/last3.png \
    -filter_complex "[0]scale=-2:480[a];[1]scale=-2:480[b];[2]scale=-2:480[c];[3]scale=-2:480[d];[4]scale=-2:480[e];[5]scale=-2:480[f];[6]scale=-2:480[g];[a][b][c][d][e][f][g]hstack=inputs=7" \
    out/contact.png
  echo "frame brightness saturation edges"
  for f in still.jpg first1.png last1.png first2.png last2.png first3.png last3.png; do echo "$f $(stat1 "out/$f")"; done
  # seam check: clip N+1's first frame against clip N's last frame (SSIM, 1 = identical)
  for i in 1 2; do
    printf 'seam %s->%s ssim ' "$i" "$((i+1))"
    ffmpeg -v info -i "out/last$i.png" -i "out/first$((i+1)).png" -lavfi "[1][0]scale2ref[b][a];[a][b]ssim" -f null - 2>&1 | grep -o 'All:[0-9.]*'
  done
  ffprobe -v error -show_entries format=duration -of csv=p=0 out/chain.mp4
  echo REPORT_OK
}

setup
render
report
