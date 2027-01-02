# Example licence records

What was read for the examples and default commands that bashy sets up and that use
somebody else's program, code or service. One line for each name is in
`internal/agentos/adapterembed/examples-scope.txt`; the test in
`tools/licensegate` fails when a new name has none.

Read 2026-12-29 at dhnt/examples 5ce3188 and, for the natural voice of
media, 5a521a4; `selling-guide` read 2026-12-30 at 4cce9c7.
Read again by 2027-06-29, or when an example changes what it uses.

## Names in the examples index

| Name | Uses | Licence, read at the source 2026-12-29 |
|---|---|---|
| `clips` | the person's own `ffmpeg` and `agg` from PATH, by command line; nothing is downloaded | see ffmpeg and agg below |
| `transcribe-ffmpeg` | an ffmpeg the person names by its path, by command line; nothing is downloaded | see ffmpeg below |
| `transcribe-local`, `transcribe-whisper` | a whisper.cpp program the person names by its path and checksum | MIT, https://raw.githubusercontent.com/ggml-org/whisper.cpp/master/LICENSE |
| `transcribe-model-setup` | downloads a Whisper model when the person asks for it by name; pinned, with checksum | MIT for code and weights, https://raw.githubusercontent.com/openai/whisper/main/README.md; converted files MIT, https://huggingface.co/ggerganov/whisper.cpp |
| `transcribe-webm-opus` | Pion Opus v0.1.0 | MIT, text in examples/transcribe/webm-opus/licenses |
| `matrix-chat` | tuwunel, from the fork qiangli/tuwunel | Apache-2.0, https://raw.githubusercontent.com/matrix-construct/tuwunel/main/LICENSE |
| `klatch` | the person's own Klatch server, a fork of Databag | Apache-2.0, https://raw.githubusercontent.com/balzack/databag/main/LICENSE |
| `notes` | Memos, from the fork qiangli/memos-shape at d0c6e2a7 | MIT, LICENSE at that commit |
| `table` | Grist Core at a3c557ac | Apache-2.0, LICENSE.txt at that commit |
| `whiteboard` | Excalidraw, from the fork qiangli/excalidraw-shape at 1304220c | MIT, LICENSE at that commit |
| `selling-guide` | first-party code. Its post step runs our `posting` example: a Go program with golang.org/x/text v0.38.0 that writes a sheet on this computer; the person posts it. It contacts no posting site and signs in nowhere. A Nextdoor sheet can carry the ready link of Nextdoor's Share Plugin; Facebook is only named by the address of its page | x/text BSD-3-Clause, https://raw.githubusercontent.com/golang/text/v0.38.0/LICENSE; Share Plugin: "an open offering and you are free to integrate it without Nextdoor approval", https://developer.nextdoor.com/reference/sharing-availability, provided "as is", https://developer.nextdoor.com/reference/share-plugin; no Nextdoor logo is used. The person's own account and its terms apply when they post. All read 2026-12-30 |
| `posting` | first-party code: the same program as in the `selling-guide` row. It writes a sheet on this computer and opens the site's page in the person's browser beside it; the person copies and posts. It reads no posting site, fills in nothing and signs in nowhere. Contra, Fiverr, Upwork, LinkedIn and DEV are only named by the addresses of their pages | as in the `selling-guide` row, read 2026-12-30; the person's own account and its terms apply when they post |
| `site` | Hugo, Sveltia CMS, Puck, GrapesJS, open-lovable | Apache-2.0, MIT, MIT, BSD-3-Clause, MIT; table with the pinned versions in examples/site/README.md |

## Default commands

| Name | Uses | Licence or terms, read at the source 2026-12-29 |
|---|---|---|
| `film`, `record`, `animate-prerendered`, `media` | the person's own `ffmpeg` and `agg`, by command line | see ffmpeg and agg below |
| `cast` | go-pty, creack/pty, u-root, golang.org/x; it writes the open file format of asciinema and never calls that program (GPL version 3, https://raw.githubusercontent.com/asciinema/asciinema/main/LICENSE) | MIT, MIT, BSD-3-Clause, BSD-3-Clause; LICENSE in each repository |
| `translate-ollama` | the person's own Ollama and model, called on this computer; nothing is downloaded. Named model: Qwen3-8B | Ollama MIT, https://raw.githubusercontent.com/ollama/ollama/main/LICENSE; Qwen3-8B Apache-2.0, https://huggingface.co/Qwen/Qwen3-8B |
| `tray` | systray and webview_go (copies in bundled/tray/third_party with their licence texts), godbus/dbus, yaml.v3, golang.org/x | Apache-2.0, MIT, BSD-2-Clause, MIT and Apache-2.0, BSD-3-Clause |
| `source-ls`, `apps`, `toolbox` | Go modules: cobra, pflag, yaml.v3, flock, go-toml, MCP go-sdk, jsonschema-go, segmentio/asm and encoding, uritemplate, golang.org/x. `apps` and `toolbox` also read public GitHub pages when asked to search | Apache-2.0, BSD-3-Clause, MIT and Apache-2.0, BSD-3-Clause, MIT, Apache-2.0 and MIT, MIT, MIT-0 and MIT, BSD-3-Clause, BSD-3-Clause |
| `triage`, `shape-feed`, `share-docs`, `research` | GitHub, only when the person names a repository or a topic, through the person's own `gh` sign-in. `share-docs` reaches Google only through the separate command `google` | the person's own GitHub account and its terms; no key or account of ours |
| `research` | the arXiv API; one request at a time with a pause between them, as its terms ask | metadata CC0 1.0; terms at https://info.arxiv.org/help/api/tou.html |

## ffmpeg and agg: scripts that call the person's own programs
| Example | Lines that call it | How it gets there |
|---|---|---|
| film (film/film.bsh) | 114, 711, 847, 861, 864, 870, 874, 896, 909, 917 | `ffmpeg`/`ffprobe` on PATH; missing: line 300 prints the install line. No download |
| record (record/record.bsh) | 285, 288 | only if on PATH; without it the take stays as recorded (293). No download |
| animate-prerendered (oss-rods/animate-prerendered.bsh) | 51-54, 132 | registered command or PATH; missing: install line. No download |
| media (media/media.bsh) | 256-257 (one entrance), 351, 403, 408, 557, 611, 617, 749, 828, 835, 1004, 1051, 1113-1129 | the person's own install, said in line 20; install line for brew or apt in 382-384. ffmpeg itself is never downloaded |

`grep` for avcodec, moviepy, pyav, ffmpeg-static and imageio-ffmpeg finds nothing in these four; no binary of ffmpeg is in the examples repository. film and media also call `agg`.

**agg** (terminal pictures): GPL version 3, https://raw.githubusercontent.com/asciinema/agg/main/LICENSE, last commit of the file 2025-09-25, read 2026-12-29. The same pattern as ffmpeg: the person's own install (media.bsh 20; install line 382-384), called by command line (media.bsh 258, 792-794, 1038-1041; film.bsh 840-841), never downloaded by a script, nothing copied or bundled.

| Check | Result | Source | Document date | Read |
|---|---|---|---|---|
| Licence | LGPL 2.1 or later; GPL 2 or later when built with the optional GPL parts ("If those parts get used the GPL applies to all of FFmpeg") | https://ffmpeg.org/legal.html | none printed; server says 2026-11-03 | 2026-12-29 |
| Same, in the source | "None of these parts are used by default, you have to explicitly pass --enable-gpl" | https://raw.githubusercontent.com/FFmpeg/FFmpeg/master/LICENSE.md | last commit 2026-09-23 | 2026-12-29 |
| Copied, linked, bundled | nothing: a separate program the person installed, started by command line. The page's list of duties is for "linking against the FFmpeg libraries"; we do not link or distribute | same page | same | same |
| Name and marks | "FFmpeg is a trademark of Fabrice Bellard". Used only to say which program is needed; no logo | same page | same | same |
| Credentials, card data | none | the scripts | | |
| Test data | clips made by ffmpeg itself or synthetic (film/testdata/fixture-rod.bsh) | the repository | | |
| Patents | the page gives no answer for H.264 and names licence fees for commercial use; that concerns the person's use of their own ffmpeg. Not judged here | same page | same | same |

media also downloads two things, both pinned with checksums:
- pdfcraft-cli (lines 122, 166-170, 206): MIT or Apache-2.0; LICENSE-MIT and LICENSE-APACHE both exist at https://raw.githubusercontent.com/storytold/pdfcraft/main/, read 2026-12-29.
- the font Noto Sans SC (lines 844, 862): SIL OFL 1.1, text in media/fonts/NotoSansSC-OFL.txt. IBM Plex Mono lies in media/fonts, also SIL OFL 1.1 (OFL.txt).

espeak-ng (GPL 3) on Linux: only named in the install line (384); the person's own install.

The natural voice of media installs nothing: the person sets up a Python environment, and the message names the packages, among them phonemizer-fork (GPL version 3 or later), with the exact lines (examples 5a521a4).

The line numbers are those of 5ce3188. A second reader checked film, record and animate-prerendered at the sources.
