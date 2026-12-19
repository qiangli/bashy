# Shipping the Meet web room

Yoke owns both the sources in `pkg/meet/web` and the tracked release bundle in
`pkg/meet/artifact`. A regular Bashy binary embeds the tracked bundle. The
`meetspa` test tag selects a freshly generated `web/dist`.

## Rebuild without a package manager

From the Bashy module, select the candidate's Bashy executable to use its
managed Go and Node tools. Warm the cache once on the build platform, then
run the freshness gate offline.

```sh
export BASHY_BIN="$(command -v bashy)"
scripts/build-meet-spa.sh preload
BASHY_OFFLINE=1 scripts/build-meet-spa.sh check
```

When the Yoke sibling is absent, these two modes use the Yoke module pinned
by go.mod. The module checkout and the Go module and tool caches must also
be available in the sealed environment. Online builds perform the same
preload automatically. Use `MEET_SPA_CACHE` to select a dedicated source
directory. The default is `meet-spa` under the Bashy artifacts directory.

`tools/meetspa` reads the exact package and peer graph in pnpm-lock.yaml.
Preload stores compressed package contents by SHA-512, including platform
packages required by the bundler. Build checks each digest again, expands
a private dependency tree and runs the locked TypeScript compiler and Vite
directly through Node. Neither phase runs package installation scripts.
Platform packages can contain binaries, so this is offline provisioning,
not a source bootstrap of the compiler or Node.

The check compares the entire fresh output byte for byte with the tracked
bundle and fails on any difference. After intentional changes, use
`scripts/build-meet-spa.sh required` with the writable Yoke sibling, review
the diff in `pkg/meet/artifact`, and deliver the updated Yoke pin.
