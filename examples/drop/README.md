# examples/drop: LAN file transfer

Move files between two machines on the same network. One machine shares a
folder; the other uploads and downloads from a browser (a phone works) or
from its terminal. No accounts, no cloud, no app to install on the other end.

```bash
bashy dag examples/drop test       # the server's tests
bashy dag examples/drop register   # register the command `drop`
drop serve                         # share ~/Drop; prints the URL and a QR code
```

On the other machine:

```bash
drop send http://HOST:8099/t/TOKEN/ report.pdf photos.zip
drop list http://HOST:8099/t/TOKEN/
drop get  http://HOST:8099/t/TOKEN/ report.pdf -o ~/Downloads/report.pdf
```

Or open the URL in a browser: drop files on the page to send them, click
a name to download. The page refreshes the list every few seconds.

Options: `--dir DIR` (or `DROP_DIR`), `--port N` / `--addr HOST:PORT`
(default `0.0.0.0:8099`), `--max-mb N` (default 2048 per upload request),
`--json` for an agent-readable start record. `drop stop` ends a server
started in the background.

## Security

- **Trusted LAN only.** Traffic is plain HTTP. The random 48-hex token in
  the URL is the only guard, and it is new on every start. Anyone holding
  the URL can upload and download until you stop the server.
- Paths without the token get a plain 404. The page sends no referrer, and
  cross-site uploads are refused.
- Upload names are reduced to a base name (`../x` becomes `x`). An existing
  file is never overwritten: a clash is saved as `name (1).ext`. A partial
  upload never shows up in the folder, and symlinks are not served.
- Requests over `--max-mb` are refused (413) with the fix in the message.

## Why not rclone

bashy already bundles `bashy rclone serve http|webdav`, and
[release-mirror](../release-mirror) uses it for read-only serving. Its
browser view cannot upload, and WebDAV needs a client on the other end.
Drop adds the one-link upload page a phone or a guest laptop can use.
Prior art: dufs and miniserve (single-binary upload servers), LocalSend
and croc (app or CLI needed on both ends). No code is taken from them.
