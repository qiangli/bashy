# Yoke pack interface 1

Run the judge with Go from this checkout. Each numbered assertion names its test.

1. Order — Shape wins over active, previous and built-in in that order. Status explains a version below the shipped floor.
2. Interface — Refuse a higher minimum before switching and suggest updating bashy.
3. Names — Reject foundation names. List new names and pass help to the selected command.
4. Guards — Apply the front door and delegation checks before starting a child. The child requests shell execution through BASHY_EXE pointing at its parent. Commands requiring their own engine stay built in.
5. Base — With no usable pack, guards, connection and repair commands remain available. Installing and undoing an empty pack leaves the base intact.
6. Fields — Ignore additive manifest fields and preserve unfamiliar shared record fields across writes. Incompatible changes require a new interface.
7. Trust — Require an exact version and a matching SHA-256 from the checked Go module. Reject incomplete or corrupt input without changing the selection.
8. Failure — Report fallback once on stderr. For a lost pack-only command give the exact recovery command.

## Fixed for ever — manifest, hashes and launch

The first floor is v0.1.0. Under the bashy home, put files in
`yoke/incoming/VERSION/`. A UTF-8 manifest.json for an empty pack is

    {"version":"v0.1.0","interface":1,"commands":[]}

The version is canonical Go semver. Interface is the minimum supported integer.
The commands array holds objects such as `{"name":"mb"}`. Ignore unknown fields in both the manifest and command objects. Each name is unique and matches `[a-z][a-z0-9-]*`.
A nonempty pack includes one executable named yoke (yoke.exe on Windows).
The host starts it with the command as its first argument followed by the
original arguments, inheriting streams and returning the child's status.
Use BASHY_EXE for shell requests. Native programs are trusted code. A new name has unknown effects even
when the manifest claims a read. Apply the strict unknown-command policy.
Verify both hashes before activation and on undo. At launch check the
manifest digest and the program type, size, time and execute permission.
Status rechecks both digests.

The separate checked module `github.com/dhnt/yoke-hashes@VERSION` contains
`GOOS-GOARCH/NAME.sha256` for each file, lowercase hex only. This local
implementation requires the module in the Go cache. It never consults hashes
in the incoming folder. Use `bashy yoke update VERSION`, `bashy yoke status`
and `bashy yoke update --undo`.
