# Bashy tray example

`bashy-tray` is an optional desktop helper built from its own Go module. It is
not imported by or linked into the core `bashy` binary. The tray uses
`fyne.io/systray`; every Admin, Apps, or custom window is a separate
`bashy-tray window URL TITLE` process using `webview_go` and the platform's
embedded engine. Clicking an already open item focuses that window. No action
opens a system browser.

The menu shows a status line and colored icon: green when outpost is running
and paired, amber when running without a current pairing, red when off. Every
ten seconds the tray dials the outpost admin port (running/off) and, while
outpost runs, reads `outpost status --json` at most once a minute (pairing).
Admin uses `http://127.0.0.1:17777`, or the host:port in `OUTPOST_ADMIN_ADDR`,
and is disabled when outpost is off. Apps opens `http://127.0.0.1:22749/`, the
apps console that outpost's `apps` service unit runs; while it does not answer
the item reads "Apps (service not running)" and is disabled. “Today · this computer”, the first
item, opens the Today page of the same console and follows the same rule.
An extra “Today” link to a hosted root appears as “Today · cloud”.
A link to the built-in Today URL is shown only once. Quit
closes the tray and its windows only.

The tray never controls a process: it never starts, stops, enables or restarts
outpost, nor any of its service units (including the apps console).
Outpost's lifecycle belongs to its supervisor (and the admin UI); a second
controller in the user session fights the supervisor.

**Browser hubs: on/off** is the one switch, and it keeps that rule. Outpost's
`browser-hub` service (58082) reaches every browser and profile whose bashy
live extension is 0.15.0 or newer; `browser-hub-edge` (58084) stays for an
older extension in Edge (an older extension uses its browser's own port,
58081 + its first letter - 'b'; Brave 58081). The services
stay running; the item flips every running hub's *logical* gate together
(`GET`/`POST http://127.0.0.1:58082/gate`, authorised by the token in
`$BASHY_HOME/browser/hub-control.token`). Off, the hub refuses the bashy live
extension, agents and copy sheets; on, everything works again. It is the same
gate as `bashy browser hub pause|resume|status`, so an agent that needs the
browser can turn it back on itself. The item reads "(not running)" when no hub
answers and is disabled. One browser only: `bashy browser --browser edge hub
pause|resume`. `BASHY_BROWSER_HUB_PORT` / `BASHY_BROWSER_EDGE_HUB_PORT` pick
other ports.

Place an optional `tray.yaml` in your bashy config directory
(`$XDG_CONFIG_HOME/bashy` when set, otherwise `~/.config/bashy`):

```yaml
items:
  - label: Local dashboard
    url: http://127.0.0.1:9000/
```

Each item opens in an embedded webview. URLs must be absolute HTTP or HTTPS
without credentials. The tray reads this file at startup; restart it after
editing. Keep `bashy` and `outpost` on `PATH`.

## Build and run

All builds use Go with cgo enabled. Build from `examples/tray`:

- **macOS:** Install Xcode Command Line Tools, then run
  `CGO_ENABLED=1 go build -o bashy-tray .` and `./bashy-tray` in a logged-in
  desktop session. WKWebView ships with macOS.
- **Windows:** Install Go and a C/C++ toolchain suitable for cgo, such as
  MSYS2 MinGW-w64. In PowerShell run `$env:CGO_ENABLED='1'; go build -ldflags
  '-H=windowsgui' -o bashy-tray.exe .; .\bashy-tray.exe`. Install Microsoft
  WebView2 Evergreen Runtime if absent. The GUI build and its child processes
  do not open console windows.
- **Linux:** Install Go, a C/C++ compiler, `pkg-config`, GTK 3 development
  headers, WebKitGTK **4.1** development/runtime packages, and a desktop tray
  host. On Debian or Ubuntu the packages include `libgtk-3-dev` and
  `libwebkit2gtk-4.1-dev`. On stock GNOME, enable the AppIndicator and
  KStatusNotifierItem extension. Run `CGO_ENABLED=1 go build -o bashy-tray .`
  and `./bashy-tray` inside the graphical session.

The Linux build uses a local copy of `webview_go` because the upstream Go
binding pins WebKitGTK 4.0 in its cgo flags. The copy changes that flag to 4.1
and returns `nil` when native window construction fails, allowing a clear
runtime error. Source licenses are retained under `third_party/webview_go`.

The Windows build uses a local copy of `fyne.io/systray` v1.12.2 (Apache-2.0,
license retained under `third_party/systray`). Its one change: the tray menu
opens with `TPM_NOANIMATION` and posts `WM_NULL` after `TrackPopupMenu`. On a
Windows 11 test host the menu fade-in left the items unpainted until the
pointer moved over them.
A missing Linux tray host or WebKitGTK package, or a missing Windows WebView2
runtime, is an error; there is no browser fallback.

## Verification

`bashy-tray install` / `uninstall` add or remove login autostart (see the kb runbook page on the tray).

Run `go test ./...` and `go build .` in this directory. On each desktop, run
and capture screenshots showing the three icon states, Admin and Apps windows,
a `tray.yaml` item, and the tray after login. Check that Quit leaves outpost
and its services running. The CLI can test a single window with
`bashy-tray window http://127.0.0.1:22749/ Apps`.
