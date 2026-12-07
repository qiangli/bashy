---
id: 6c0062031bb7
kind: feature
title: 'circle boundaries, next layers: material carries its audience, a send that references it outside that audience is blocked, and a session that read a hard circle sends only to that circle or its owner feature p1'
seq: 3452
status: todo
priority: p1
created: 2026-12-07T19:03:51.85203Z
---

Carried out of Sprint 809 story 13 (887614996955) by the sprint manager on 2026-12-07 so that sprint could close on what it set out to prove; the owner was told. Built in story 13: the host board masks known secret values before storing a post (yoke 8481ddef), a cross-host send that masks one reports it (yoke d64313f7), and both raise one urgent action request up the sender's chain of command with the supervisor's remedy (bashy 806ed772, f97da4f4). Built in story 14: two secret levels decided from the receiving session (yoke 7e579828). Not built, and this story: layer 1 labels (material carries the audience it is meant for, taken from the scope of the store it came from: a room's circle, a kb ring, a share, a card; unlabelled means owner only), layer 2 the reference check (a message that attaches, links or quotes labelled material is blocked unless the destination is inside that audience, decided from labels with no judgement), layer 3 the session rule for hard circles (a circle with other owners is hard by default; a session that read its material may send only to that circle or to its own owner until it ends), with a block reported up the chain and released only by a person or a delegated supervisor. Owner decisions already taken (2026-12-07): hard circles yes and the default for circles with other owners; a suspected leak is decided by the agent above in the chain; default audiences as proposed. Design: umbrella docs/design-circle-boundaries-for-agents.md. Start with a full inspection at source of the send points (chat send, room post, peer chat, gateway post tools, handoff and delegate to another owner's agent) and of what a session's read record holds today. Verbatim matching and a model judge come only after these work.

## Source inspection

Bashy pins yoke at `01e868e1ff48` in `go.mod`. The sibling yoke checkout was at that revision. Paths in this section
are relative to the repository named alongside them. The inspection ends
at the local client boundary for hosted calls.

### Send paths

| Surface | Source and dispatch |
| --- | --- |
| `chat send` | Bashy `internal/agentos/cobra_schema.go` selects yoke `pkg/weave/contact_chat_cmd.go:NewOutpostChatCmd`. Contact recipients go to `pkg/meet/contact_chat.go:SendContactChat` and `chatMembership.recordChat`. The fallback `pkg/chat/cmd_send.go:newChatSendCmd` uses the local board or cross-host routes through `pkg/bus/send.go:Send`, `pkg/bus/remote.go:sendRemote`, and the owner-room branch `pkg/meet/outpost_chat.go:SendOutpostChat`. |
| Room post | Yoke `pkg/meet/meet.go:newTellCmd` and `pkg/meet/serve.go:handlePost` call `pkg/meet/api.go:PostAs` (also reached by `Post`). `pkg/meet/room_relay.go:PostRoomRelay` and `postRoomRelay` serve room-wide relays. Room contributions and agent replies use `pkg/meet/poll.go:recordFull` to append events. Shared post paths call `pkg/meet/shared.go:relayIfShared` for delivery through `pkg/meet/shared_storage.go:relaySharedStorage` / `putSharedStorage` or the relay hook `pkg/weave/session_remote.go:RelaySharedRoomPost`, according to room state. |
| Gateway chat and room tools | Bashy `internal/agentos/mcp_gateway_chat.go:registerGatewayChatTools` forwards `chat_send` through `mcpExecVerb` with a verified assistant seat. `internal/agentos/mcp_gateway_room.go:registerGatewayRoomTools` forwards `room_post` to yoke `pkg/meet/gateway_room.go:GatewayRoom` and `shape_handoff` to `GatewayShape`. Bashy `internal/agentos/mcp_room_card.go:registerRoomCard` and `roomCardBackend.call` also expose `room_post_as_person` as an app-only client action. |
| `peer chat send` / `sphere chat send` | Bashy `internal/agentos/cobra_schema.go` exposes the adapter. Yoke `external/sphere/chat.go:runChat` and `newChatCommand` resolve the contact and call `pkg/contacts/cache.go:AuthorizeChat`, then invoke the external Outpost client through `meshagent.Exec`. Bashy's automatic steward response uses `internal/agentos/steward_sphere.go:processSphereJob` → `sendSphereReply`, which also invokes that client. The client invocation is the boundary of this inspection. |
| Other gateway dispatch | Bashy `internal/agentos/mcp_gateway_commands.go:registerGatewayCommandTools` exposes `run_tool`, a typed dispatch path into the command underneath it. Yoke `pkg/weave/gateway_directive.go:executeGatewayDirective` separately dispatches room operations, including `room_post` and `shape_handoff`, and launches catalog workers with the delegated prompt on the receiving host. `GatewayRoom` uses `postRoomRelay` for room-wide posts and `postAs` for explicit addresses. Shape requests and candidate submissions reach yoke `pkg/meet/shape_request.go:ShapeRequestCreate` and `ShapeRequestCandidate` and carry notes, summaries and references. |
| Handoff | Bashy mounts yoke `pkg/handoff/cli.go:NewHandoffCmd`. Its handler resolves `--to` against local bindings and writes a continuity record and transfer sidecar through `Save` and `SaveTransfer`. `NewResumeCmd` reads local or separately exported records. There is no foreign-owner recipient resolution in this verb. Yoke `pkg/weave/weave_session.go:runWeaveHandoff` transfers a workspace lease. The room-bound `shape_handoff` above is the separate path that can hand a request to a seat in a shared room. |
| Delegate | Bashy mounts yoke `pkg/chat/delegate.go:NewDelegateCmd`. It passes instructions to `pkg/chat/chat.go:Invoke` for a local catalog binding, including when selected by the tool-account alias. `pkg/chat/delegate.go:MCPAgentCommand` exposes the agent call through MCP. The cross-host gateway case receives a prompt in `pkg/weave/gateway_directive.go:executeGatewayDirective`, then executes the selected local worker. The plain CLI delegate does not resolve an agent owned by a contact. Another explicit cross-owner path is yoke `pkg/offer/cmd.go:newRemoteCallCmd`, which sends typed arguments to a remote offer. An Agent offer on the receiving host turns those arguments into delegate argv in `pkg/offer/run.go:runOffer` and `agentOfferArgv`. |
| Adjacent board and app sends | Yoke `pkg/bus/messageboard.go:newMBSendCmd` and `newMBPostCmd` reach `pkg/bus/send.go:Send` or `pkg/bus/board.go:PostMessageSeq`. The latter records the post and any recipient/selector. Bashy `internal/agentos/messageboard.go:wireMessageBoard` connects cross-host bus sends to yoke `pkg/weave/session_remote.go:SendRemoteMessage`. Bashy `internal/agentos/mcp_site.go:(*siteMCP).siteRequest` can address a visitor question to another owner's app administrator through yoke `pkg/meet/visitor_room.go:SendVisitorQuestion`. |

### Scope at entry

| Material | Recorded scope and repository |
| --- | --- |
| Meet room / contact chat | Yoke `pkg/meet/session.go:State` persists the room ID, roster, `Circle`, `OwnedStorageCircle`, storage reference and optional `ContactChat` descriptor. `pkg/meet/shared_storage.go:configureShared` binds the circle store. `pkg/meet/shared.go:SharedEvent` carries the room, roster and circle/contact-chat routing identity, and `deliverShared` checks the incoming route. The host board is host-local by default and uses recipient/selector fields on yoke `pkg/bus/board.go:Post`. Those are delivery selectors. Bashy's `internal/agentos/mcp_room_card_history.go:roomCardLocalRooms` and `roomCardLocalHistory` project yoke state and history; the request's circle ID alone confers no scope. |
| KB ring | Yoke `pkg/kb/store.go:OpenRepo` uses the repository's `docs/kb`; the audience follows repository access. A repository path or page `Scope` (yoke `pkg/kb/page.go`, a repo/OS applicability filter) does not establish public access. `DefaultDir` / `Open` identify the host store and `AgentRingDir` / `OpenAgentRing` identify the principal-filtered agent store, using page owner provenance. Yoke `pkg/recall/cmd.go:openRings` and `pkg/recall/rings.go:pageHit` preserve ring and source path in results. Shipped public knowledge needs explicit shipped provenance. Bashy's `internal/agentos/cobra_schema.go` and `internal/agentos/kbrecall.go` mount these readers. The committed KB pages are data in bashy, with store and scope resolution in yoke. |
| Shared file | Yoke `pkg/sharedfiles/owner.go:NewCmd` writes the local share JSON under the bashy home `shared` directory. `Record.Audience` has circles, groups and explicit email grants. Yoke `pkg/broker/files.go:loadFileShare` loads that record as `FileShare` and the broker serves reads under the named share root. A file opened outside that share has no share provenance. |
| Shared app | Yoke `pkg/fleet/share_grant_cmd.go:newHostGrantCmds` sends a host/app grant with circles, groups and explicit emails using `pkg/fleet/grant_rule.go:grantRule`. Suite grants use `pkg/fleet/suite_cmd.go`. This is the client-side grant shape. Yoke `pkg/shape/appserver/manifest.go:Manifest` also reads local `shaped.json` edit/shape audiences; those are operation grants, not the view audience for the app data. For a locally catalogued profile app, yoke `pkg/fleet/apps.go:ProfilePageBinding` stores owner, profile and circle in the app definition; `pkg/shape/profile_page.go:ProfileReadObject` reads the approved artifact. Bashy's gateway app discovery projects inventory rather than persisting grants. |
| Profile card | Yoke `pkg/social/card/model.go:Profile` has `Visibility` and a `Cards` map keyed by audience. `SelectCard` returns the selected key and card, including the public fallback or owner view. Label from that key with profile authority, rather than from the requested circle or overall visibility. Bashy's `internal/agentos/steward_sphere.go:loadSphereCard` uses the selection and discards its key. `admitSphereMessage` persists a local processing queue with sender, receiving owner and destination role, not a material audience or card scope. The selected card is fetched when processing the job. |

The first layer 1 code belongs in yoke, at the scoped room store and
shared intake boundary. The persisted scope data for these stores is
defined and resolved there. Bashy's adapters can consume a label from
that boundary once it exists. The hosted backend beyond each client call
is out of scope.

### Session read evidence today

- **What ran.** Bashy `internal/agentos/audit.go:auditHandler` records
  redacted expanded argv, command, working directory, effects, host,
  policy decision, exit, timings, and actor when auditing is enabled.
  Yoke `pkg/policy/audit/audit.go:Record` defines the record and
  `Actor.Session` is optional. Bashy's `internal/agentos/mcp.go:mcpAudit`
  likewise records MCP calls. An attempted read command and its exit
  status do not identify every resource it opened or returned.
- **What reached a reader.** Yoke `pkg/meet/cursor.go:MarkSeenThrough`
  stores a sequence watermark keyed by room and reader. Yoke
  `pkg/bus/board.go:MarkSeen` tracks board progress and
  `pkg/bus/messageboard.go:newMBShowCmd` is a single-post read path.
  Yoke `pkg/room/room.go:Event` stores timeline/delivery data, including
  actor, target and delivery match reason where populated. These records
  describe delivery or reader progress, and reader identity can outlive
  a process.
- **What a KB reader opened.** Yoke `pkg/kb/activation.go:RecordOpen`
  appends a best-effort per-ring `reads.jsonl` entry with operation,
  slug, tool, episode (when known) and time. Yoke
  `pkg/kb/show.go:runShowSlug` uses it for opens. It is not a complete
  ledger of context/recall results or ordinary file reads.
- These sources do not provide a unified, session-lifetime set of
  audiences actually read, or material fingerprints. Layer 3 needs
  read evidence from successful material intake rather than inferring
  it from command, delivery or cursor records alone.

### Proposed audience and guard

Use a single audience value with a zero value of owner-only, a list of
canonical circle or group references, or a public flag. Circle and group
references carry the authority that issued them and their kind so that
equal display names cannot match across owners or namespaces. The source
owner comes from authenticated provenance. Missing source scope defaults
to owner-only. Where the source grant combines constraints or names
individual principals, keep the label owner-only until the source can
provide an audience this shape can represent without widening the grant.

```go
func GuardSend(destination Audience, refs []MaterialRef, reads SessionReadRecord) SendDecision
```

`SendDecision` has allow, block and hold outcomes. A reference binds a
stable attachment, link or quote identifier to its source audience. The
destination is resolved by the send path, and the read record binds the
sender and the audiences actually read. The proposal adds no guard code.
