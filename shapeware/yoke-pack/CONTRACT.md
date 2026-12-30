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
9. Taken — Reservation is asked when a pack is installed, not at a start, in status or at undo. A name that somebody else holds takes only itself from the pack. A command the person registered (`bashy commands add`), before or after the install, wins for that name at the front door and in the shell, and lists show the name once. A name bashy reserves later stays with bashy. The other names keep running.

## Fixed for ever — manifest, hashes and launch

The first floor is v0.1.0. Under the bashy home, put files in
`yoke/incoming/VERSION/`. A UTF-8 manifest.json for an empty pack is

    {"version":"v0.1.0","interface":1,"commands":[]}

All three fields are required. Reject missing, null or wrongly typed values.

- `version` must be canonical Go semver, at least the shipped floor and exactly
  the version requested by `bashy yoke update VERSION`.
- `interface` is the lowest bashy interface the pack needs. It must be an
  integer from 1 through the host's interface. Reject zero, negative values
  and higher requirements before switching.
- `commands` is an array of objects such as `{"name":"mb"}`. Only an empty
  array means no commands. Each name must be unique, match
  `^[a-z][a-z0-9-]*$` and pass the foundation and reserved-name checks when the pack is installed.
  Ignore unknown fields in both the manifest and each command object.

A nonempty pack includes one executable named `yoke` (`yoke.exe` on Windows).
The host starts it with the command as its first argument followed by the
original arguments, inheriting streams and returning the child's status.
Use `BASHY_EXE` for shell requests. Native programs are trusted code.

### Hashes and start checks (TestYokePackStart)

The single constant `PackHashes` names the checked module
`github.com/dhnt/yoke-hashes`. At the exact requested version it supplies
`GOOS-GOARCH/manifest.json.sha256` and, for a nonempty pack,
`GOOS-GOARCH/yoke.sha256` (on Windows, `GOOS-GOARCH/yoke.exe.sha256`).
Each contains the file's SHA-256 as 64 lowercase hex digits. Surrounding
whitespace is ignored. This local implementation requires the module in the
Go cache. Hash files beside the incoming files have no authority.

Installation hashes the manifest itself and any required program while
staging them. Both must match the module before the switch or first execution.
After installation the reference is the local receipt in `yoke/active.json`.
`bashy yoke status` checks both digests for active and previous packs.
`bashy yoke update --undo` checks both for the pack it would restore before
switching. Empty packs have only the manifest to check.

At command launch bashy verifies the full manifest digest and command list.
It does **not** hash the program on each start, to avoid reading up to 128 MB
each time. It checks for a regular file of the recorded size and modification
time, with owner execute permission except on Windows. A same-size change
with the old time restored escapes this check until the next status or undo
that checks that version. Someone who can already write to the user's own
folder can replace both files and the receipt. These checks cannot protect
against that person.

### New names (TestYokePackShell and TestYokePackMCP)

A new name works as `bashy NAME`, bare in `bashy -c`, scripts and interactive
sessions, and with `command NAME`. Existing shims keep their order. Normal
alias expansion, functions, builtins, registered commands and programs on
the current PATH take precedence over a new bare name. `command` skips
functions and ordinary alias expansion for its operand. Use `bashy NAME`
to select the pack explicitly. Shell lookup consults the local record on
demand and reenters the guarded bashy front door with literal arguments.

MCP `list_tools` discovers new names and `run_tool` uses that same front door.
Effects are unknown regardless of manifest claims. Local MCP requires all
privileged permissions. The gateway defaults to the never group for unknown
effects. Caps and the other guards still apply.

A failed active implementation may fall back to the previous one. Undo or
an active pack omitting a pack-only name withdraws it from discovery. A call
to a withdrawn name fails with `bashy yoke update VERSION` using the highest
retained version known to provide it. A never-installed name has no receipt.

### Empty release (TestYokeRelease)

Sign the source commit and all five platform digests together. Each manifest
is at most 1024 bytes. Check the signature against a separately supplied key
and the payloads against the exact checksum module before pinning the common
digest in bashy. On a fresh paired install, including offline, check the
embedded empty manifest against that pin. Preserve existing choices and undo.
An unpinned build silently keeps the built-ins. With a pin, a missing or
refused pack leaves them available with one warning naming the cause and update command
(TestSelfInstallFirstPackWarning).

### Messages (TestMessagePack)

For each caller compare stdout, stderr, exit status and persisted message records
against the pre-move executable, allowing only generated identifiers and times.

1. A person can send with mb and inspect the inbox.
2. A dispatched agent retains its identity and claim checks for both commands.
3. A script sees the same results and failures through the shell.
4. Updating the pack changes mb behavior while the installed bashy digest stays fixed.

Run TestMessagePack in a disposable test home with MESSAGE_BASE pointing to
the pre-move installation and MESSAGE_BUILD to the candidate. Each directory
contains bashy and its prebuilt cache/yoke/{mb,inbox}. Use the shipped wrappers
alone in BASHY_ADAPTERS_ROOT so source discovery cannot rebuild the baseline.
The candidate also contains yoke from cmd/yoke-pack and changed, a test build
that prints changed-mb on stderr for mb. Omit MESSAGE_BUILD only for recording
the baseline. The fixture uses a live dispatcher record for the agent.

### Release compatibility (TestPackRelease)

1. The first pack host running the candidate and the last released host using
   its built-ins write concurrently on one home. Each reads both messages.
   Undo restores the empty pack and both messages remain readable.
2. The released outpost launches the first host through its public shell.
   The pack queries the hosted profile over HTTP and honors an account seat
   without writing misdirected mail to the local board.
3. The release check must fail for a missing write or an incompatible profile
   response. Require all three fixture executables when checking a release.

### Local packs (TestShapeSourceMessagePack)

Approved local message shapes use a revision-specific version. Stage the
approved artifact under the ordinary catalog lock and record its digest.
Both yoke update --undo and undo of the matching source proposal return to
the previous pack. Source undo leaves a later selection alone. Downloaded
packs still require the checked checksum module.

Direct invocation of the pack must also refuse a detached assistant before
reading messages (TestStandaloneInboxDetached). Help remains available.
