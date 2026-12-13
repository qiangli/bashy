# Find a starting point

Search this collection before evaluating another tool. From the Bashy checkout,
run these commands with Python 3. Searching reads only [catalog.yaml](catalog.yaml).
You can also open it directly and search for a name or task.

```sh
cd examples
python3 find.py
python3 find.py uptime kuma
python3 find.py monitor website changes
python3 find.py inventory
python3 find.py --json speech recognition
python3 find.py --all
```

With no query you get a short list of picks. Search includes every indexed
example. Each result gives the local instructions and the scope of verification.

## Where to start

| Need | First choice | What you get |
| --- | --- | --- |
| Check whether a site is up | [Uptime Kuma](dag/uptime-kuma/dag.md) | A local dashboard with automatic SQLite setup |
| Find out what changed on a page | [changedetection.io](dag/changedetection.io/dag.md) | A local watch list with checks initially paused |
| Visualize numbers | [Chart](desk/chart/README.md) | Local SVG charts from data, with sample input |
| Edit text or review reports | [Notepad](desk/notepad/README.md) or [Viewer](desk/viewer/README.md) | Edit Markdown in Notepad or share a read-only report in Viewer |
| Extract tables from documents | [Docling](dag/docling/dag.md) | A document CLI to build an extraction workflow around |
| Transcribe recordings | [WhisperX](dag/whisperx/dag.md) | A speech CLI that needs model weights for transcription |
| Extract web data | [Scrapling](dag/scrapling/dag.md) | A scraping CLI for pages you can access |

## Try a pinned starter

Run the command printed by the search from this directory. For example, with
Bashy, Node.js, npm and Git supporting `clone --revision` installed, use a
**new** directory outside the checkout.

```sh
sh dag/starter.sh uptime-kuma "$HOME/uptime-kuma-demo"
cd "$HOME/uptime-kuma-demo" && bashy dag run
```

This downloads the pinned source, copies the DAG and runs the upstream build
and start commands. Read the linked DAG before executing third-party code.
For Uptime Kuma the username is `admin`. The generated password stays in
`data/bashy-demo/admin-password` in the new checkout.

## How to read a result

A pick has a specific use case and a recorded local check. Dashboard means a
web page opened. A frontend preview may lack a backend. CLI help verifies
startup only. Go tests cover the example package. A build, import or file
inventory makes no promise about a live service. See guide means no check is
recorded here. The [starter checks](https://github.com/dhnt/bashy/blob/1277d2545/docs/sprint-860-master-execution-plan.md)
apply to the linked revisions. License labels cover upstream source only.

When adding an example, keep one record per line in the JSON-compatible YAML
array. Give it a name, category, relative entry file, practical description
and search aliases. Include a starter slug only when the pinned checkout
helper supports it. Record the narrowest check performed. Run
`python3 -B test_catalog.py` after edits.
