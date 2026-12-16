#!/usr/bin/env bash
# gpu-box job: still-on-background OUTDIR IMAGE BACKGROUND [IMAGE BACKGROUND]...
# Cuts the subject out of each photo and stands it on a background image, so
# a clip generated from the result is lit and moves as one picture. Use it
# before generating; swap-background is for a clip that already exists.
# Cut-out: BiRefNet (MIT, read at source 2026-12-15). Any 8 GB NVIDIA GPU.
# Output: OUTDIR/still-N.png at the background's size.
# Settings: STILL_FILL (share of the frame the subject may take, default 0.72).
set -euo pipefail
OUT=${1:?outdir}; shift
[ $# -ge 2 ] && [ $(($# % 2)) -eq 0 ] || { echo "still-on-background: give IMAGE BACKGROUND pairs" >&2; exit 2; }
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/stillbg "$OUT" && cd ~/stillbg
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d venv ] || uv venv --python 3.11 venv
uv pip install --python venv/bin/python -q torch torchvision --index-url "${TORCH_INDEX:-https://download.pytorch.org/whl/cu128}"
uv pip install --python venv/bin/python -q transformers pillow numpy timm kornia einops
printf '%s\n' "$@" > pairs.txt
OUT=$OUT venv/bin/python - <<'PY'
import os
import numpy as np, torch
from PIL import Image, ImageFilter, ImageOps
from torchvision import transforms
from transformers import AutoModelForImageSegmentation

args = open("pairs.txt").read().splitlines()
fill = float(os.environ.get("STILL_FILL", "0.72"))
net = AutoModelForImageSegmentation.from_pretrained("ZhengPeng7/BiRefNet", trust_remote_code=True).to("cuda").eval().half()
prep = transforms.Compose([transforms.Resize((1024, 1024)), transforms.ToTensor(),
                           transforms.Normalize([0.485, 0.456, 0.406], [0.229, 0.224, 0.225])])
for i in range(0, len(args), 2):
    fg = ImageOps.exif_transpose(Image.open(args[i])).convert("RGB")   # phone photos carry their rotation in EXIF
    bg = Image.open(args[i + 1]).convert("RGB")
    with torch.no_grad():
        m = net(prep(fg).unsqueeze(0).to("cuda").half())[-1].sigmoid()[0, 0].float().cpu().numpy()
    alpha = Image.fromarray((m * 255).astype(np.uint8)).resize(fg.size, Image.BILINEAR)
    box = alpha.point(lambda v: 255 if v > 128 else 0).getbbox()
    if box is None:
        raise SystemExit(f"no subject found in {args[i]}")
    fg, alpha = fg.crop(box), alpha.crop(box)
    # as large as fits in the allowed share of the frame, standing on the lower edge
    s = min(bg.width * 0.92 / fg.width, bg.height * fill / fg.height)
    size = (max(1, int(fg.width * s)), max(1, int(fg.height * s)))
    fg, alpha = fg.resize(size, Image.LANCZOS), alpha.resize(size, Image.LANCZOS).filter(ImageFilter.GaussianBlur(1.2))
    pos = ((bg.width - size[0]) // 2, int(bg.height * 0.95) - size[1])
    bg.paste(fg, pos, alpha)
    out = os.path.join(os.environ["OUT"], f"still-{i // 2 + 1}.png")
    bg.save(out); print(out, bg.size, "subject", size)
PY
