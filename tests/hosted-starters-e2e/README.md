# Hosted starters across vendors

Sprint 824 S11. An owner hosts two starters (club and professional) on their
outpost. The owner's browser-based assistant reads them as data. A member's
assistant, from another vendor, uses and shapes them. Everything runs
offline in one disposable container, with fake accounts:

- a fake satellite grants an owner and two members (one in the `support`
  group, one not);
- the real `outpost` fronts the bashy console and each app's site MCP;
- a Codex stub is the member's vendor agent.

On the claimed Linux gate host, with the candidate binaries in `HSE_BIN`:

```sh
cd tests/hosted-starters-e2e
HSE_GATE=1 HSE_BIN=DIR go run ./cmd/runner -evidence /fresh/evidence.log
```

`HSE_BIN` holds Linux builds of:

- `bashy` (`./cmd/bashy`);
- `outpost`;
- `delegate` (`yoke ./delegate`);
- `scenario` and `codex` (this module's `cmd/scenario` and `cmd/codex`);
- the adapters `adapter-jq` and `adapter-sha256sum` (`optional/`) and
  `adapter-fetch` (`yoke/fetch`).

Before it runs anything, the runner checks the base image against
`tools/bashy-build/image.lock`. It then mounts the binaries, the bashy
source and the gate's Go toolchain read-only, and runs the scenario with
networking off. The evidence file records the image identity, each binary's
hash and the raw scenario log. The run passes only on the
`PASS hosted starters across vendors` line. Never run it on a dev box.

## What it checks

1. **Facets.** The owner reads `club.json` as owner (producer) and the
   member as member (consumer). A non-member and an anonymous caller are
   refused at the mount.
2. **Booking.** The member books a professional slot and keeps an open
   receipt. The booking reaches the owner's approval queue as a decision
   keyed `app:professional/...`. The owner allows it, and the booking is
   confirmed.
3. **Report.** The member's report (`site_request`) passes the club's
   visitor-questions opt-in and reaches delivery. Delivery to an admin needs
   the owner's paired hub profile and circle store, which this sandbox does
   not emulate. Delivery and filing are covered in
   `internal/agentos/mcp_site_test.go`.
4. **Shaping.** A member outside the shape scope is refused. The owner gives
   the `support` group shape scope, and the member's wish ("Rename the club
   to Riverside Runners") becomes a candidate. The owner approves it
   through the site MCP. The verifier runs the starter's `checks/go.bsh`
   under its effect cap, the candidate is activated on the line the console
   serves, and the member then reads the new name.

## Setup that stands in for an installed host

These are venue facts, not product workarounds:

- **Go toolchain.** The mounted Go toolchain is linked into bashy's managed
  cache (`BASHY_BIN_CACHE/go/1.27.4`, with the completeness marker), which
  the verifier hands to a check. The base image ships none, and the run is
  offline.
- **Adapters.** The `jq`, `fetch`, `sha256sum` and `delegate` adapters are
  placed in the adapter cache, as on a host whose agent has already used
  them.
- **Console secret.** The console's mount secret is written to
  `service_sso.apps` in the outpost config, as when the console is
  installed as the outpost service.

The Codex stub edits only `cmd/server/club.json` and the module's own tests
that pin the name. A candidate that changes `spec/` is held for the owner.
