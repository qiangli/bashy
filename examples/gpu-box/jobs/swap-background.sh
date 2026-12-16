#!/usr/bin/env bash
# gpu-box job: swap-background VIDEO "BACKGROUND PROMPT" ["BACKGROUND PROMPT"...]
# Replaces what is behind the person in a finished clip, without generating
# the clip again. The person is cut out of every frame and laid over a new
# background image; with several prompts the clip is split evenly between
# them. The sound track is kept as it is.
# Cut-out: BiRefNet (MIT). Backgrounds: FLUX.2 klein-4B (Apache-2.0), 4 steps.
# Licences read at source 2026-12-15. One NVIDIA GPU with 16 GB or more.
# Output: ~/swap/out.mp4, and ~/swap/bg-N.png for each background.
set -euo pipefail
VIDEO=${1:?video}; shift
[ $# -ge 1 ] || { echo "swap-background: give at least one background prompt" >&2; exit 2; }
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/swap/frames ~/swap/outframes && cd ~/swap
command -v ffmpeg >/dev/null || { sudo apt-get update -qq && sudo apt-get install -y -qq ffmpeg; }
command -v uv >/dev/null || { curl -LsSf https://astral.sh/uv/install.sh | sh; }
[ -d venv ] || uv venv --python 3.11 venv
uv pip install --python venv/bin/python -q torch torchvision --index-url "${TORCH_INDEX:-https://download.pytorch.org/whl/cu128}"
uv pip install --python venv/bin/python -q "diffusers>=0.43.0" transformers accelerate safetensors pillow numpy timm kornia einops sentencepiece protobuf
rm -f frames/*.png outframes/*.png
ffmpeg -v error -y -i "$VIDEO" frames/%05d.png
FPS=$(ffprobe -v error -select_streams v:0 -show_entries stream=r_frame_rate -of csv=p=0 "$VIDEO")
printf '%s\n' "$@" > prompts.txt
t0=$SECONDS
venv/bin/python - <<'PY'
import glob, os
import numpy as np, torch
from PIL import Image, ImageFilter
from torchvision import transforms

frames = sorted(glob.glob("frames/*.png"))
prompts = [p for p in open("prompts.txt").read().splitlines() if p.strip()]
w, h = Image.open(frames[0]).size

# 1. backgrounds, at twice the clip size so a slow zoom stays sharp
from diffusers import Flux2KleinPipeline
pipe = Flux2KleinPipeline.from_pretrained("black-forest-labs/FLUX.2-klein-4B", torch_dtype=torch.bfloat16)
pipe.enable_model_cpu_offload()
bw, bh = (w * 2) // 16 * 16, (h * 2) // 16 * 16
bgs = []
for i, p in enumerate(prompts):
    img = pipe(prompt=p + ", empty scene with no people, soft natural light, photo, background slightly out of focus",
               width=bw, height=bh, guidance_scale=1.0, num_inference_steps=4,
               generator=torch.Generator(device="cpu").manual_seed(7 + i)).images[0]
    img.save(f"bg-{i + 1}.png"); bgs.append(img)
del pipe; torch.cuda.empty_cache()

# 2. cut the person out of every frame
from transformers import AutoModelForImageSegmentation
net = AutoModelForImageSegmentation.from_pretrained("ZhengPeng7/BiRefNet", trust_remote_code=True).to("cuda").eval().half()
prep = transforms.Compose([transforms.Resize((1024, 1024)), transforms.ToTensor(),
                           transforms.Normalize([0.485, 0.456, 0.406], [0.229, 0.224, 0.225])])
n = len(frames); per = -(-n // len(bgs))
for k, f in enumerate(frames):
    fg = Image.open(f).convert("RGB")
    with torch.no_grad():
        m = net(prep(fg).unsqueeze(0).to("cuda").half())[-1].sigmoid()[0, 0].float().cpu().numpy()
    alpha = Image.fromarray((m * 255).astype(np.uint8)).resize((w, h), Image.BILINEAR).filter(ImageFilter.GaussianBlur(0.8))
    # 3. the background of this part of the clip, with a slow push-in
    b = bgs[min(k // per, len(bgs) - 1)]
    z = 1.0 + 0.06 * ((k % per) / max(per - 1, 1))
    cw, ch = int(bw / z), int(bh / z)
    box = ((bw - cw) // 2, (bh - ch) // 2, (bw - cw) // 2 + cw, (bh - ch) // 2 + ch)
    bg = b.crop(box).resize((w, h), Image.LANCZOS)
    Image.composite(fg, bg, alpha).save(f"outframes/{os.path.basename(f)}")
print(f"frames={n} backgrounds={len(bgs)}")
PY
ffmpeg -v error -y -framerate "$FPS" -i outframes/%05d.png -i "$VIDEO" -map 0:v -map 1:a? -c:v libx264 -crf 17 -pix_fmt yuv420p -c:a copy out.mp4   # no -shortest: with an image sequence it drops the last frames
echo "swap seconds=$((SECONDS-t0)) $(ffprobe -v error -show_entries stream=codec_type,width,height,duration -of csv=p=0 out.mp4 | tr '\n' ' ')"
