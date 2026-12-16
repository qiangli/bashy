#!/usr/bin/env bash
# gpu-box job: edit-still OUTDIR IMAGE "INSTRUCTION" [IMAGE "INSTRUCTION"]...
# Changes a still by instruction before a clip is generated from it, for
# example adding something for a cut-out subject to sit on. One edit per
# image; the picture keeps its size.
# FLUX.2 klein-4B (Apache-2.0, read at source 2026-12-15), 4 steps, the same
# model as examples/oss-rods/image-klein. One NVIDIA GPU with 16 GB or more.
# Output: OUTDIR/edit-N.png.
set -euo pipefail
OUT=${1:?outdir}; shift
[ $# -ge 2 ] && [ $(($# % 2)) -eq 0 ] || { echo "edit-still: give IMAGE INSTRUCTION pairs" >&2; exit 2; }
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/editstill "$OUT" && cd ~/editstill
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d venv ] || uv venv --python 3.11 venv
uv pip install --python venv/bin/python -q torch torchvision --index-url "${TORCH_INDEX:-https://download.pytorch.org/whl/cu128}"
uv pip install --python venv/bin/python -q "diffusers>=0.43.0" transformers accelerate safetensors pillow sentencepiece protobuf
printf '%s\n' "$@" > pairs.txt
OUT=$OUT venv/bin/python - <<'PY'
import os, torch
from PIL import Image
from diffusers import Flux2KleinPipeline
args = open("pairs.txt").read().splitlines()
pipe = Flux2KleinPipeline.from_pretrained("black-forest-labs/FLUX.2-klein-4B", torch_dtype=torch.bfloat16)
pipe.enable_model_cpu_offload()
for i in range(0, len(args), 2):
    img = Image.open(args[i]).convert("RGB")
    w, h = img.width // 16 * 16, img.height // 16 * 16
    out = pipe(prompt=args[i + 1], image=img, width=w, height=h, guidance_scale=1.0, num_inference_steps=4,
               generator=torch.Generator(device="cpu").manual_seed(int(os.environ.get("EDIT_SEED", "7")))).images[0]
    path = os.path.join(os.environ["OUT"], f"edit-{i // 2 + 1}.png")
    out.save(path); print(path, out.size)
PY
