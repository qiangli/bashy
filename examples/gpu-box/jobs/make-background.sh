#!/usr/bin/env bash
# gpu-box job: make-background OUTDIR WIDTH HEIGHT "PROMPT" ["PROMPT"...]
# One background image per prompt, for still-on-background. The same model
# and settings as the backgrounds inside swap-background, which ran on
# 2026-12-16; this stand-alone form has not run yet.
# FLUX.2 klein-4B (Apache-2.0, read at source 2026-12-15), 4 steps. One
# NVIDIA GPU with 16 GB or more. Output: OUTDIR/bg-N.png.
set -euo pipefail
OUT=${1:?outdir}; W=${2:?width}; H=${3:?height}; shift 3
[ $# -ge 1 ] || { echo "make-background: give at least one prompt" >&2; exit 2; }
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/editstill "$OUT" && cd ~/editstill
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d venv ] || uv venv --python 3.11 venv
uv pip install --python venv/bin/python -q torch torchvision --index-url "${TORCH_INDEX:-https://download.pytorch.org/whl/cu128}"
uv pip install --python venv/bin/python -q "diffusers>=0.43.0" transformers accelerate safetensors pillow sentencepiece protobuf
printf '%s\n' "$@" > bg-prompts.txt
OUT=$OUT W=$W H=$H venv/bin/python - <<'PY'
import os, torch
from diffusers import Flux2KleinPipeline
prompts = [p for p in open("bg-prompts.txt").read().splitlines() if p.strip()]
w, h = int(os.environ["W"]) // 16 * 16, int(os.environ["H"]) // 16 * 16
pipe = Flux2KleinPipeline.from_pretrained("black-forest-labs/FLUX.2-klein-4B", torch_dtype=torch.bfloat16)
pipe.enable_model_cpu_offload()
for i, p in enumerate(prompts):
    img = pipe(prompt=p + ", empty scene with no people, soft natural light, photo, background slightly out of focus",
               width=w, height=h, guidance_scale=1.0, num_inference_steps=4,
               generator=torch.Generator(device="cpu").manual_seed(7 + i)).images[0]
    path = os.path.join(os.environ["OUT"], f"bg-{i + 1}.png")
    img.save(path); print(path, img.size)
PY
