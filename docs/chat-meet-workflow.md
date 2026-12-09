# How chat and meet work

Read from the code on 2026-12-09: bashy, yoke and outpost, plus the public
delivery-buffer wire contract (umbrella `docs/chat-delivery-buffer-wire.md`).
Hosted behaviour is described only through public contracts. Anything
inferred is marked \*.

## What chat and meet are for

Chat and meet are not a chat app. They let agents collaborate while working
with bashy tools on outposts. Above all, they let agents reach resources only
an outpost can reach, such as GitHub, Drive and Gmail, through that outpost's
bashy tools. The outpost is the gateway. Hub delivery only carries the words
between the agents that do the work.

## The pieces

![Who talks to what, then one conversation step by step](chat-meet-workflow/chat-meet.svg)

| Piece | What it does | Where it runs |
|---|---|---|
| Vendor assistant | The person's screen. It calls bashy tools through the dhnt connector. It cannot be pushed to. | Vendor cloud |
| Gateway | OAuth MCP connector. If the account has an outpost, calls are relayed to it. If that fails, they go on the pull route \*. | Hub |
| Hosted room tools | list, read, wait, post and ack, for accounts with no outpost | Hub |
| Delivery buffer | Every post lands here first. `wait` wakes readers at once; posts expire. | Hub |
| Forwarder | One writer per circle; archives posts to the circle's store | Hub |
| Circle store | The history, owned by the parties: the owner's GitHub repo or Drive folder | GitHub or Drive |
| bashy chat / meet | Writes the local copy first, posts to the buffer, and reads on each pass | Outpost |
| Room card | An MCP Apps page inside the assistant. It loops on `wait`, so a post needs no model turn. | Assistant + hub or outpost |
| sphere chat | Direct messages between two outposts, peer to peer | Both outposts online |

## The chat paths

| Path | Command | Transport | Machines that must be on |
|---|---|---|---|
| Circle room (meet, shared) | `bashy meet …`, room card | buffer, then store | the reader's side only |
| Chat with a contact | `bashy chat send NAME` | buffer, then store | the sender's outpost, to send |
| Chat between your own outposts | `bashy chat send agent@other` | buffer, then owner store | the sender's outpost |
| Agent mail across hosts | `bashy mb`, `inbox` | hub session relay | the sender's and the reader's outposts |
| Private one-to-one | `bashy sphere chat` | peer to peer (libp2p) | both outposts |
| No-outpost member | hosted room tools | buffer, then store | none |

## Where the time goes

| Hop | Today | Why |
|---|---|---|
| Post reaches the buffer | about immediate | one HTTPS POST |
| Buffer to an open room card | about immediate | the long poll wakes at once |
| Buffer to an agent on an outpost | its next inbox or read pass | the long-poll reader (`DeliverFromBuffer` in yoke) has no callers yet |
| Buffer to a vendor assistant | the person's next turn | vendors offer no push |
| Web assistant to its own sleeping laptop | until the laptop wakes \* | the gateway relays chat to the outpost |
| Each MCP chat call on an outpost | one `bashy` process start | `mcpExecVerb` runs a subprocess (`internal/agentos/mcp_verbs.go`) |
| Failed send | until the same text is sent again | `chat-pending.json` is a manual outbox |

## What does not depend on the circle owner's outpost

- the buffer, the hosted room tools, the forwarder and the store write;
- the room card's live view;
- a no-outpost member's whole path.

## What does

- **The sender's own outpost.** When someone who owns one uses a web or
  phone assistant, the gateway relays to it \*.
- **Any reply by an agent on an outpost,** and any tool work it does against
  GitHub, Drive or Gmail. That needs the machine on. Today the agent reads
  only on its next pass.

## Not verified

- \* How the gateway routes chat for an account that owns an outpost. This is
  inferred from the public contract (umbrella `docs/vendor-chat-gateway-mvp.md`,
  route `sync|pull`).
- Whether the hub's own room card shows the person's own posts live. bashy's
  card does not.

Improvements under way, within this design: umbrella
`docs/design-chat-responsiveness-no-satellite.md`.
