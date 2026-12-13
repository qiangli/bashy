# Release module cache isolation

`Dist.Prepare` warmed the signed runner cache before creating a target module
overlay. With the default `YOKE_DIR` behavior, the fetch script staged into the
sibling checkout and used `go list -m` to find a second destination in the shared
module cache. It made that embed directory writable and installed two files,
changing the directory hash checked by `go mod verify`. The Python driver at
`1330cf6f` used the same warm-up command and target overlay sequence.

Use cache-only mode for warm-up, with the pinned checkout as the explicit source
of verification pins. Run module downloads in a preparation overlay with private
download metadata. Each target gets its own overlay and an explicit `YOKE_DIR`
pointing at its private copy of the pinned module. Require that copy and its embed
directory before starting the fetch script.

Exercise both runner stages using the real fetch script and local assets. Use a
Go-populated fixture cache, compare its files and modes before and after, and run
`go mod verify` against the shared cache in both states.
