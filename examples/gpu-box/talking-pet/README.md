# examples/gpu-box/talking-pet — photos in, a talking and singing video out

`talking-pet.mp4` is the result (31 s, shrunk for the repository): a dog,
from four phone photos, sits in a bamboo forest and says one line in its
owner's cloned voice, then sings a country song on a beach. Everything was
generated with open models on one rented GPU machine on 2026-12-16.

| file | what it is |
|---|---|
| `talking-pet.mp4` | the finished video, 360 px wide |
| `recipe.yaml` | every prompt, the spoken line, the song style and lyrics, the shot list |
| `talking-pet.bsh` | `make DIR` runs the steps in order; `assemble DIR` rebuilds the video from the parts |

## Make your own

```bash
mkdir my-video && cp examples/gpu-box/talking-pet/recipe.yaml my-video/
# put photo-1.jpg ... in my-video/, then record 10 to 20 s of your own voice
bashy record audio --out my-video/voice-sample.m4a --max-seconds 20
# edit my-video/recipe.yaml: backgrounds, the line, the lyrics, one entry per photo
bashy examples/gpu-box/talking-pet/talking-pet.bsh make my-video
```

One-time setup is `gpu-box`'s (see `../README.md`): the registered `brev`
tool and a sign-in. The voice sample must be the speaker's own voice, or one
they have permission to use.

## Steps, models and what each took

| # | Step | Job | Model, licence | Measured on 2026-12-16 |
|---|---|---|---|---|
| 1 | Backgrounds from a description | `make-background` | FLUX.2 klein-4B, Apache-2.0 | seconds per image after a 9 GB download |
| 2 | Cut the subject out of each photo onto its background | `still-on-background` | BiRefNet, MIT | four photos in about a minute |
| 3 | Add what the subject sits or stands on, by instruction | `edit-still` | FLUX.2 klein-4B, Apache-2.0 | four edits in about two minutes |
| 4 | The spoken line in the speaker's voice | `clone-voice` | Chatterbox, MIT | a 6 s line from a 13 s sample, about two minutes |
| 5 | The song, sung from the lyrics | `music-bed` | ACE-Step 1.5, MIT | a 40 s song in under a minute |
| 6 | A clip that follows the audio: speaking, then singing | `wan-talk` | Wan 2.2 S2V-14B, Apache-2.0 | about 20 s a step; 6 s of speech in 21 min and 10 s of song in 24 min at 30 steps, 448×832 |
| 7 | Join clips and stills, lay speech and song under them | `talking-pet.bsh assemble`, with ffmpeg | none | seconds, on the local machine |

Licences were read on each model's source page on 2026-12-15 and 16 (Wan in
full text, the others from the page's licence tag; Chatterbox and ACE-Step
from the record in `examples/oss-rods/README.md`). Read them in full before
bundling any of this in a release.

The machine was an 80 GB NVIDIA card at about 1.70 dollars an hour: about
two and a half hours and four dollars for the first version, mostly step 6.

## What the run taught

- **Fix the still before generating.** Cut out of its sofa, the dog sat in
  the air. Step 3 added a chair and kept the dog as it was. Changing a still
  after step 6 means generating the clip again, 20 minutes each.
- **A short song has no voice.** A 24 s take with the same lyrics stayed in
  its intro. In the 40 s take the singing starts at about 9 s and most of
  the first line is lost, so `sing_from` in the recipe is set by listening.
- **Listen before building on audio.** The first version was reported as
  sung without anyone hearing it. Have the track transcribed, or play it.
- **Only the spoken line is the cloned voice.** The song is sung by the
  music model's own voice.
- **Stills are cheap.** Shots 3 and 4 are edited stills with a slow zoom
  and cost no generation time.
- **Changes after the fact are cheap too:** the cut, the zoom, the fade and
  the music need only `assemble`; a new background behind a finished clip is
  `swap-background`, four minutes.

## What is verified

- Every job in the table ran on rented machines to make this video, except
  `make-background`, whose code ran only inside `swap-background`.
- `assemble` was run on the real parts and reproduces the video (30.9 s,
  704×1280).
- `make` has not been run end to end: it is the commands that ran, in
  order, behind one verb. The first full run is expected to find something.
- Motion and lip sync were judged from still frames and a transcript.
- Nothing ran on a local machine: these models need an NVIDIA card with 24
  to 80 GB.
