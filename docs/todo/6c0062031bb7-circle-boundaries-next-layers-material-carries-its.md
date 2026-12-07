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

Bashy pins yoke at `01e868e1ff48` in `go.mod`. Paths in this section
are relative to the repository named alongside them. The inspection ends
at the local client boundary for hosted calls.

### Send paths

| Surface | Source and dispatch |
| --- | --- |
| `chat send` | Bashy `internal/agentos/cobra_schema.go` selects yoke `pkg/weave/contact_chat_cmd.go:NewOutpostChatCmd`. Contact recipients go to `pkg/meet/contact_chat.go:SendContactChat` and `chatMembership.recordChat`. Other recipients use the local board or cross-host routes through `pkg/bus/send.go:Send`, `pkg/bus/remote.go:sendRemote`, and the owner-room branch `pkg/meet/outpost_chat.go:SendOutpostChat`. |
| Room post | Yoke `pkg/meet/api.go:Post` and `PostAs` are the local room API. `pkg/meet/room_relay.go:PostRoomRelay` and `postRoomRelay` serve room-wide relays. Shared routing uses the room's persisted state and roster. |
| Gateway chat and room tools | Bashy `internal/agentos/mcp_gateway_chat.go:registerGatewayChatTools` forwards `chat_send` through `mcpExecVerb` with a verified assistant seat. `internal/agentos/mcp_gateway_room.go:registerGatewayRoomTools` forwards `room_post` to yoke `pkg/meet/gateway_room.go:GatewayRoom` and `shape_handoff` to `GatewayShape`. Bashy `internal/agentos/mcp_room_card.go:registerRoomCard` and `roomCardBackend.call` also expose `room_post_as_person` as an app-only client action. |

### Proposed audience and guard

Use a single audience value with a zero value of owner-only, a list of
canonical circle or group references, or a public flag. Circle and group
references carry the authority that issued them and their kind so that
equal display names cannot match across owners or namespaces. The source
owner comes from authenticated provenance. Missing source scope defaults
to owner-only, never to public.

```go
func GuardSend(destination Audience, refs []MaterialRef, reads SessionReadRecord) SendDecision
```

`SendDecision` has allow, block and hold outcomes. A reference binds a
stable attachment, link or quote identifier to its source audience. The
destination is resolved by the send path, and the read record binds the
sender and the audiences actually read. The proposal adds no guard code.
