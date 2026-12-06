# Room card — Sprint 795 / story 63edc3dd

This is a **partial delivery**, not the story's sandbox acceptance.

`room_card.html` is the self-contained resource at `ui://bashy/room-card`,
served as `text/html;profile=mcp-app` on local stdio, local/outpost HTTP and
hosted HTTP servers. It uses JSON-RPC over the MCP Apps host bridge only.
No external scripts, fonts, fetch, model messages or polling timers are used.
The page waits again with the returned cursor, stops on an error, and offers
an explicit reconnect button. Transcript text is inserted as text, never HTML.

The tools are `room_card_list`, `room_card_read`, `room_card_wait`, and
`room_post_as_person`. All use the public delivery-buffer wire contract.
`room_card_list` derives room IDs from posts visible to the caller. Read/wait
filter the selected room after receiving the circle cursor. There is no ack:
reading the card must not prematurely remove a post for other readers of the
same seat. Posting uses a client-generated stable ID for retries and the
credential's self profile as `human@<profile-id>`. The model's existing
`chat_send`/`room_post` route is unchanged.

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

* The buffer contract has no room catalogue or roster route, nor a durable
  transcript read route. The current list/transcript covers visible buffered
  posts (up to 24 hours), omits empty rooms, and derives recipients from the
  selected transcript. A full catalogue, authoritative roster, and historical
  transcript need the hub contract; they are not invented here.
* A trusted app/model distinction in gateway claims and a profile-bound hosted
  buffer credential are needed for person posting through HTTP gateways.
* Existing read tools receive UI metadata. A browser link can be appended when
  their result identifies canonical `circle` and `room` IDs. Existing local
  Meet refs and peer names do not themselves identify those IDs; mapping them
  needs the room/store contract. `room_card_read` always returns the exact
  `/rooms/<circle>/<room>` link after a successful buffer read.
* The parallel hub page must consume/share this asset or reconcile its page
  with it. This repository does not serve the hub route. Browser sign-in,
  sandbox rendering and the hub's page/API integration were not tested here.

## Verification

Run only `go test ./internal/agentos/ -run 'RoomCard|Gateway'`, with temporary
HOME/BASHY_HOME and the existing GOMODCACHE/GOCACHE passed explicitly.

* `TestRoomCardResourceAndVisibility`: resource list/read, MIME, tool UI links,
  app-only metadata, and absence of network/model/timer APIs in the page.
* `TestRoomCardBufferAndPersonSeat`: fake buffer read, human seat on post,
  wait delivery after a post, cursor reuse and empty timeout response.
* `TestRoomCardModelCallRefused`: task-bound person call has cause and fix.
* `TestRoomCardRefusals`: non-member refusal preserves cause/fix; malformed
  wait responses cannot cause an unbounded immediate wait loop.
* `TestRoomCardHostedIdentityFailsClosed`: hosted identity gap refuses.
* `TestRoomCardReadToolFallback`: canonical read results include browser links.
* Existing `TestGatewayAssistantChat`: assistant product seat remains intact.

No full suite, podman, sandbox e2e, browser automation or live hub test ran.
