# Room card — Sprint 795 / story 63edc3dd

This includes part 2 history routing; it is not the story's sandbox acceptance.
Production hosted access remains blocked on the credential contract below;
new hosted history routes are verified with a fake hub and injected identity.

`room_card.html` is the self-contained resource at `ui://bashy/room-card`,
served as `text/html;profile=mcp-app` on local stdio, local/outpost HTTP and
hosted HTTP servers. It uses JSON-RPC over the MCP Apps host bridge only.
No external scripts, fonts, fetch, model messages or polling timers are used.
The page waits again with the returned cursor, stops on an error, and offers
an explicit reconnect button. Transcript text is inserted as text, never HTML.

The tools are `room_card_list`, `room_card_read`, `room_card_wait`, and
`room_post_as_person`. All use the public delivery-buffer wire contract.
`room_card_list` reads local meet sessions on local/outpost servers, including
shared boards and contact/outpost chats of the requested circle. Read uses the
outpost's complete `transcript.jsonl`, preserving shared post IDs from
`origin.source = session:<id>`. The pinned yoke package exposes the store path
and record types, but its complete readers are private; its exported inbox
history API omits outbound/directed records and cannot serve this view.

With no outpost, list/read use the contract's `/rooms` and
`/rooms/{room}/history` routes. History accepts `before` and `limit` (default
50, maximum 200), returns `next`, and is presented newest last. The card can
load older pages while waiting for live posts. Wait uses its own opaque cursor;
shared post IDs deduplicate transcript/history and buffer delivery in the card.
There is no ack: reading the card must not remove posts for other readers.
Person posting resolves recipients from the current room roster on the server,
ignoring caller-supplied recipients. The card never infers seats from posts.
Posting keeps a client-generated ID for retries and uses `human@<profile-id>`.
The model's existing `chat_send`/`room_post` route is unchanged.

## Security boundary

The [2026-01-26 MCP Apps specification](https://github.com/modelcontextprotocol/ext-apps/blob/main/specification/2026-01-26/apps.mdx)
requires the **host** to omit `visibility: ["app"]` tools from the model's
listing. The MCP server's raw `tools/list` must still expose that metadata to
the host. It has no separate authenticated model-list or app-call protocol.
The spec defines no server-verifiable app-origin marker. Do not treat a
caller-supplied `app: true` argument as authentication.

The server refuses person posting on any gateway task/idempotency claim.
This conservatively includes app calls sent through today's task route: those
claims do not distinguish them from model turns. Calls without such claims
still depend on a conforming host to enforce app-only visibility; the server
cannot prove a browser gesture or absence of a model turn. Local identity uses
the paired credential's self profile. Outpost reads additionally verify the
existing gateway account identity. Hosted buffer calls refuse because the
hosted claim does not carry a profile-bound buffer credential; they never use
the server operator's account as a substitute.

## Remaining integration decisions

* A trusted app/model distinction in gateway claims and a profile-bound hosted
  buffer credential are needed for person posting through HTTP gateways.
* Existing read tools receive UI metadata. A browser link can be appended when
  their result identifies canonical `circle` and `room` IDs. Existing local
  Meet refs and peer names do not themselves identify those IDs; mapping them
  needs the room/store contract. `room_card_read` always returns the exact
  `/rooms/<circle>/<room>` link after a successful history read.
* The parallel hub page must consume/share this asset or reconcile its page
  with it. This repository does not serve the hub route. Browser sign-in,
  sandbox rendering and the hub's page/API integration were not tested here.

## Verification

Run only `go test ./internal/agentos/ -run 'RoomCard|Gateway'`, with temporary
HOME/BASHY_HOME and the existing GOMODCACHE/GOCACHE passed explicitly.

* `TestRoomCardResourceAndVisibility`: resource list/read, MIME, tool UI links,
  app-only metadata, and absence of network/model/timer APIs in the page.
* `TestRoomCardOutpostHistory`: local shared/contact/owner rooms, empty rooms,
  circle filtering, paged transcript and server-derived roster recipients.
* `TestRoomCardHostedHistoryRoutesAndRoster`: fake hub rooms/history routes,
  seat and pagination queries, chronological results and roster recipients.
* `TestRoomCardBufferAndPersonSeat`: human seat on post, wait delivery after a
  post, overlapping/repeated delivery, cursor reuse and empty timeout response.
* `TestRoomCardTranscriptWaitDedupAndPaging`: embedded JavaScript under Node
  with a minimal DOM/host stub; duplicate posts display once, roster-derived
  recipients, older pages and late delivery remain chronological.
* `TestRoomCardModelCallRefused`: task-bound person call has cause and fix.
* `TestRoomCardRefusals`: non-member refusal preserves cause/fix; malformed
  wait responses cannot cause an unbounded immediate wait loop.
* `TestRoomCardHostedIdentityFailsClosed`: hosted identity gap refuses.
* `TestRoomCardReadToolFallback`: canonical read results include browser links.
* Existing `TestGatewayAssistantChat`: assistant product seat remains intact.

No full suite, podman, sandbox e2e, browser automation or live hub test ran.
