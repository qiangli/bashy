# examples/gpu-box — a rented GPU for one job

Open-source video, voice and music models need an NVIDIA card with 24 GB or
more. A laptop does not have one. `gpu-box.bsh` rents one machine by the
hour, runs a job on it and deletes it, so the same recipe works for anyone
with a bashy install and a GPU rental account.

Run it as `bashy examples/gpu-box/gpu-box.bsh VERB`. It is not registered by
`bashy-defaults` yet.

| verb | does |
|---|---|
| `doctor [--json]` | the `brev` tool is registered and signed in; machines still running |
| `up NAME --max-hours N [--min-vram 24] [--types A,B]` | starts the cheapest type that fits; `--max-hours` is required |
| `run NAME JOB [ARG...]` | copies `jobs/JOB.sh` (or a script path) and starts it detached |
| `wait NAME JOB [--timeout S]` | waits for the job; exit 0 done, 1 failed, 3 still running |
| `put NAME LOCAL REMOTE`, `fetch NAME REMOTE LOCAL` | copy one file; `~/` is the machine's home |
| `down NAME` | deletes the machine and checks it is gone |
| `status [--json]` | machines started here, age and limit; exit 3 when one is overdue |

## One-time setup

The rental tool is the Brev command line (MIT, <https://github.com/brevdev/brev-cli>,
licence read 2026-12-15). It is used as a registered bashy tool and is not
bundled. Register the pinned release:

```bash
bashy commands add brev \
  --set download.url='https://github.com/brevdev/brev-cli/releases/download/v{version}/brev-cli_{version}_{goos}_{goarch}.tar.gz' \
  --set download.version=0.6.337 --set download.member=brev \
  --set download.sha256.darwin/arm64=04e29d46ba784b42d49a1e6e18ad56d2f1d160a0ba77cff0e58ee2e2ca9464ec \
  --set download.sha256.darwin/amd64=888fd2511c74a31a87939c05585dd955b120d2ab9ad936a796980e18eb7e401d \
  --set download.sha256.linux/amd64=99bf8383618903ab411a91605a43b2e2f5a333781860bd6743ba44bfc4920d4f \
  --set download.sha256.linux/arm64=dd0e5b009dfae81c31c1ea01971c115ffe3adbd183785854fb24510d7f9103e2 \
  --set effects.0=read --set effects.1=net --set effects.2=spend
bashy brev login        # the person: password and authenticator code
```

Sign-in is the only step that needs the person. An agent can start it with
`bashy brev login --skip-browser --email ADDRESS` and open the printed link
in the person's browser; the link expires in a few minutes.

## A video with sound, from a still and an instruction

```bash
G=examples/gpu-box/gpu-box.bsh
bashy $G up box --max-hours 2 --min-vram 80        # mova-talk needs 48 GB; 24 is enough for wan-chain
bashy $G put box still.png '~/still.png'
bashy $G run box mova-talk '~/still.png' 352 640 \
  'A woman in a teal top talks to the camera in a quiet room. She says, in English, "It is just like cookies and cream."'
bashy $G wait box mova-talk        # repeat while it exits 3
bashy $G fetch box '~/mova/talk.mp4' talk.mp4
bashy $G down box
```

## Jobs

Each job is one script that installs what it needs, runs, and prints its
result. All of them ran on rented machines on 2026-12-15 and 16; the
numbers are from those runs.

| job | model, licence (read at source 2026-12-15) | needs | measured |
|---|---|---|---|
| `wan-chain [STILL]` | Wan 2.2 TI2V-5B, code and weights Apache-2.0, source commit `1ea34ff4` | 24 GB GPU, 60 GB disk | three chained 5 s clips, 800×1088, about 19 min each at 50 steps on a 48 GB card |
| `mova-talk IMAGE W H PROMPT` | MOVA-360p (OpenMOSS), code and weights Apache-2.0, source commit `b8cf0252` | 48 GB GPU, 67 GB host memory, 80 GB disk | one 8 s clip, 352×640 with sound, in 27 min (1630 s) on an 80 GB card |
| `swap-background VIDEO PROMPT...` | cut-out BiRefNet (MIT), backgrounds FLUX.2 klein-4B (Apache-2.0) | 16 GB GPU | an 8 s clip onto two new backgrounds in 259 s on a fresh machine, installs and downloads included |
| `music-bed SECONDS PROMPT [LYRICS]` | ACE-Step 1.5, MIT, commit `ca1e85fe` (the `song-acestep` recipe) | 12 GB GPU | a 40 s song with sung lyrics in under a minute; a 24 s take with the same lyrics came out instrumental |
| `still-on-background OUTDIR IMAGE BG...` | BiRefNet (MIT) | 8 GB GPU | four phone photos onto two backgrounds in about a minute |
| `edit-still OUTDIR IMAGE INSTRUCTION...` | FLUX.2 klein-4B (Apache-2.0) | 16 GB GPU | four edits in about two minutes, a few seconds each after the download |
| `clone-voice REFERENCE OUT TEXT` | Chatterbox (MIT) | 8 GB GPU | a 6 s line from a 13 s voice sample in about two minutes on a fresh machine |
| `wan-talk IMAGE AUDIO OUT PROMPT [STEPS]` | Wan 2.2 S2V-14B, code and weights Apache-2.0, source commit `1ea34ff4` | 80 GB GPU, 60 GB disk | about 20 s a step; 6 s of speech at 30 steps in about 21 min, 10 s of song in 24 min (448×832) |

### wan-chain: what the run showed

Each clip starts from the last frame of the one before, which is how a scene
runs longer than one clip.

- The joins are continuous: SSIM of a clip's last frame against the next
  clip's first frame was 0.975 and 0.977.
- Drift adds up: over three clips brightness fell about 6 % and edge detail
  about 7 %. Start again from a fresh still every few clips.
- The last frame limits the next prompt. A prompt that asks for a pose the
  frame does not lead to is not followed.
- A still with burned-in text gives garbled text. Use a clean frame.
- The clip takes the still's aspect ratio; the size setting is an area.
- The picture is silent. Sound comes from `music-bed` or `mova-talk`.

### mova-talk: what the run showed

- The quoted line is spoken, with laughter the prompt asked for. A
  transcript of the result read "It is just like cookies and cream. I have
  to try it." where the prompt said "You have to try it": check the words.
- The voice is the model's own. It does not take a voice sample.
- The picture is 360p and softer than Wan's. When the head turned, the
  model invented a headband: a small first-frame crop of a face drifts.

### swap-background: what the run showed

Changing what is behind a person does not need the clip generated again:
4 minutes against 27, and the sound track is untouched.

- The cut-out held on hair, hands and a held object across 193 frames.
- Thin things can go missing: hoop earrings disappeared in some frames.
- The person keeps the light of the original room, so against a bright
  beach she reads as pasted in. A background close to the original light
  looks better.
- The background is a still with a slow push-in, not moving video.

### A subject that speaks in a chosen voice and sings

The order that worked for a 27 s video from four phone photos of a dog:

1. `still-on-background`: cut the subject out and stand it on the new
   background.
2. `edit-still`: a cut-out subject floats. Add what it sits or stands on by
   instruction ("add a bamboo armchair under the dog ... keep the dog, its
   pose and the background exactly the same"). The subject was kept.
3. `clone-voice` for the spoken line, from a short sample of the person's
   own voice (`bashy record audio` gives one); `music-bed` with lyrics for
   the song. The song is sung by the model's voice, not the cloned one.
   Ask for 40 s or more: a 24 s take never left its intro and had no voice,
   and in the 40 s take the singing started at about 9 s and most of the
   first line was lost. Listen to the track, or have it transcribed, before
   building on it; the job only reports that the lyrics were sent.
4. `wan-talk` once per clip: the picture follows the audio, for an animal
   as well as a person. Fix the still first: a change to the still means
   generating the clip again.
5. Assemble on the local machine with ffmpeg: clips, stills with a slow
   zoom, speech then song.

Run one job at a time when they install system packages: two first runs
started together fail on the package manager's lock.

### Traps the jobs already handle

- The PyTorch wheel must match the machine's driver (CUDA 12.8 on the
  rented machines); the newest wheel fails at start.
- Wan's pinned requirements miss `einops`, and its model code calls an
  optional attention library directly; the job routes it to Wan's own
  PyTorch fallback in the local copy.
- MOVA's dependency list resolves to a 2021 `transformers` without a floor,
  and imports `bitsandbytes` at start.
- `diffusers` 0.43 needs `transformers` 5; a `<5` cap makes the install
  unsatisfiable. With an image sequence, ffmpeg's `-shortest` dropped the
  last quarter of the frames.
- Chatterbox's watermark package needs `pkg_resources`; without an older
  `setuptools` the model fails at load with "NoneType is not callable".
- Phone photos carry their rotation in EXIF; the cut-out applies it.
- A rented machine's root disk can be 100 GB with a large second disk; the
  78 GB of MOVA weights go to the larger one.
- The machine's user and home differ by provider. gpu-box asks the machine.
- A wait that tests a process name matches its own shell. gpu-box tests a
  file the job writes when it ends.

## Not done here

- No fixture tests yet (a fake `brev` on PATH per verb).
- Two jobs are committed in a form that has not run. `wan-chain` is a
  rewrite of the script that ran (one entry point, a still as argument, a
  fixed contact sheet and seam check); `mova-talk` folds in steps that were
  done by hand (the large-disk download, two package fixes). Run each once
  on a rented machine before relying on it.
- `swap-background`'s last fix (no `-shortest`) was applied by hand to the
  finished frames; the job was not re-run with it.
- There is no assembly job. The finished videos were joined by hand with
  ffmpeg: scale and crop each clip to one size and rate, a slow zoom on
  stills (`zoompan`), speech then song on one audio track, a fade at the end.
- Not exercised in `gpu-box.bsh`: the overdue exit of `status`, `run
  --force`, and clean-up after a start that fails at the provider.
- Everything ran at the slowest settings (40 or 50 steps). Faster settings
  are unmeasured. Motion and lip sync were judged from still frames and
  transcripts, not by watching.
- A machine can stay in `DEPLOYING` for half an hour or fail to provision
  (three of eight starts on 2026-12-16). A failed machine stays listed:
  `bashy brev delete NAME`, then `up` under another name with other types.
  `up` reports that and names the fix, but a deploying machine cannot be
  deleted until the provider lets go: check `doctor` again later.
- The jobs are plain shell for the rented machine's stock shell, which has
  no bashy. Turning them into registered providers is Sprint 900 story
  s900-3; this example is story s900-4.
- Models with a non-permissive licence were left out: LTX-2 (community
  licence with a revenue limit), MMAudio (weights CC-BY-NC),
  HunyuanVideo-Foley (Tencent community licence).
