# Contact card sandbox gate

From the Bashy checkout in the umbrella, run this on the Linux Podman gate
host with Python 3.10 or newer and the candidate's Go toolchain and module
cache already installed. Put the pinned toolchain's bin directory on PATH.

```sh
export CONTACT_CARD_IMAGE='preloaded-test-image'
export CONTACT_CARD_EVIDENCE="$PWD/contact-card-evidence.json"
bashy dag --file tests/contact-card-e2e/dag.md
```

Use a fresh evidence path for each run. The DAG builds the candidate Bashy,
its pinned sibling Outpost, the CLI adapters and the Go fixture with module
downloads disabled.
The image must be available locally, glibc-based (the product build links
dynamically), and have /bin/sh, curl, env and sleep; for example ubuntu:24.04
with curl added.
The scenario runs for up to 270 seconds after build by default and polls
each readiness or delivery condition for up to 100 seconds.
`CONTACT_CARD_SECONDS` and `CONTACT_CARD_WAIT` override those limits.

Both owners use ordinary CLI commands and their own Outpost and state.
Each owner container connects to one internal network. The control fixture and
circuit relay share the only container attached to both networks. The fake
control plane reuses cloudboxfake for profiles and membership and serves the
peer and grant contracts from that same fixture state. Chat tickets point at
the circuit relay. Owner A's steward uses a local ACP fixture and loopback
model. The scope check sends a real Herald request to a synthetic A2A peer.

The evidence records elapsed time and named step results. A failed step leaves
dependent steps blocked and exits nonzero. Fixture and daemon diagnostics
appear in the runner output on failure. The runner removes its own containers,
networks and isolated state on exit.
