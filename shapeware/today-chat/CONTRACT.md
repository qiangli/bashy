---
name: today-chat
description: The person's chat with their assistant on Today, and the frame that keeps the shaped feed away from it.
status: draft
---

# today-chat: contract

Today shows two things side by side: the person's chat with their assistant,
which is core console code, and the feed, which is a page the person's agents
may shape. The feed is agent-written, so it is treated as hostile to the chat.

## Rules

The feed runs in a frame with an opaque origin: sandboxed, scripts allowed,
same origin never allowed, no top navigation, no popups except a link the
person clicks. It cannot read the chat, the session cookie, storage or the
parent page, and it cannot call a console endpoint with the person's session.

The frame has no network at all. Its content policy allows nothing by default,
its own inline scripts and styles, and images only as data. So the feed cannot
send out what it shows. A link opens only when the person clicks it.

A page shaped before this contract may fetch `./data.json`, `./view.json` and
`../api/apps`. The frame answers those reads through the bridge, so the page
works unchanged. When `apps/today/defaults-from` is set, the core page answers
that one `../<defaults>/view.json` read through `view.read` with only the
configured group name, never a name the feed chooses. Any other fetch fails; if
the page then shows nothing, the core page shows the shipped feed in its place,
says that the shaped page needs an update and names the command that does it.
The feed is never blank.

The feed talks to its parent through one message bridge with a fixed list:
`today.read` (the `dhnt.today/v1` record), `view.read` (the page's own view
settings), `apps.read` (names of the pages now served), `clipboard.copy`
(only in answer to a click) and `size` (the height it wants). The parent
checks that a message comes from the feed's window. Anything else is refused
and counted, never forwarded. The list grows only by a change to this contract.

The bridge is read-only: it answers no question, marks nothing as seen and
sends no message. Reserved decisions stay buttons drawn by the core page.

Every chat endpoint, WebSocket upgrades included, requires the local owner's
session and the exact origin the console is served from: scheme, host and port.
Another loopback port is another origin. A missing Origin on an upgrade is
refused unless the caller is the command line on its own authenticated path.
The Host must be one the console serves; a rebinding name is refused. These
checks come before any chat text is read or a session is started.

No address, token or target comes from the page's query string or fragment. The
page connects only to its own origin.

Writing needs its own scope. A paired phone has neither chat reading nor chat
writing by default; the person grants each by name. Reading never implies
writing. A request that arrived through the hosted relay is refused.

A chat message is mail from the person to the selected seat. It is never
typed as a command, never raises the assistant's authority, and never answers
an approval. The chat is absent from `dhnt.today/v1` and from any hosted copy.

Every action has a command with --json: send, read and follow, start and stop.
What the assistant writes is untrusted too. The core page draws it as text or
as safe markdown: no HTML, no remote image or other load, and a link opens only
on a click and shows its address.

The history belongs to the seat, so it survives a change of tool or model.
Reply uses the update ID as the destination, just like `bashy meet dm assistant steer UPDATE_ID --json -- MESSAGE`. Deliver once to its verified seat as ordinary
owner mail and show the recipient. A phone still needs a live seat. For an
unaddressed message tell the assistant which updates remain open and how
to forward the words to one member. Never broadcast.

Publish a complete final answer as soon as the tool signals it. Keep it
through timeout, let background work continue and show when a later turn
started waiting. Extract the answer before any output reduction.

While the chat is open, a question that newly starts waiting on the person
shows as one line above the chat input, drawn by the same Needs you part
with the same answer buttons and the same answering rules; without that
part it is one button that opens the question. It shows once per question
and leaves when the question is answered. A short sound made in the page
and, where the browser has it, a vibration mark its arrival, only after
the person has touched the page once, with an on/off choice that is
remembered. Questions already waiting when the page loads and questions
still waiting at an agent make no sound. Nothing here answers or widens who
may answer.

An agent that waits or is quiet follows the single boss rule (sprint -> its
manager or assigned boss; no sprint -> the running starter, else the running
steward also for a session the owner opened, else the running personal
assistant, else the owner). While an agent's boss is an agent — including a
sprint member even when nobody above runs — its quiet and ordinary waiting are
not in the person's Needs you, not counted there and give no desktop notice.
The Team page still shows it. When nobody above runs, the person gets ONE
aggregate entry in total, never one per agent. A permission or a sign-in only
the person can give always reaches the person. The log of an agent without a
terminal is never read as a question.

While no chat is in front here or on a paired phone, this computer shows one desktop notice for a
question an agent's terminal asks. It comes about ten seconds after the
question, so not when a chat in front has shown it or the person has answered
it, and it waits while somebody types in that terminal. It names the agent
only, never the question or a command, and nothing is answered from it. Each
question is announced once, also when it is handed over as its own request. A
terminal that is only quiet gets no notice. The person turns it off and on
with `bashy notify waiting off` and `on`; their quiet hours apply. Only the
console on its usual address sends it.

Only people who may type in an agent's terminal see its waits in chat
and Needs you. After a few seconds at a still prompt, both views show
the question as plain text and offer only Open terminal. Sign-in and
secret prompts show a sign-in notice without the prompt text. A long
quiet without a recognised prompt shows the elapsed minutes. Answer
at the terminal. The entry disappears when the prompt leaves the screen.
The question is read from the screen as the person sees it, also while a
countdown beside it runs: such a request is blocked by itself soon.
If the same question returns after a screen change, it alerts again.

## The agent's terminal

The signed-in owner and an authorized LAN phone may open Terminal beside a running
agent and switch between Chat and Terminal in the same pane. The divider and
the controls that hide or restore a pane still work. Opening, switching,
reloading, resizing the page and closing never start, stop, restart or
resize the agent. Use its columns and rows, adjusting the display by font
size or scrolling. Leave the last screen visible when the session ends
and say it ended. A missing capture disables Terminal with a reason. With
a capture but no keyboard support, including Windows, allow watching and
explain why the keyboard is unavailable.

Use one xterm.js component shared with the standalone Terminal page, the
binary wire format of webterm, and the capture reader and keyboard operations
shared with `chat attach --control` in `AttachControlTo`. One follow loop
serves both clients. The standalone Terminal keeps its own shell and resize
behavior. Today only attaches to an existing session.

1. **Desktop gate.** Give Today its own terminal WebSocket route and upgrade
   check, separate from `/term/ws`. Before upgrading or opening any capture,
   require a loopback peer, the console's exact served Host and port, the
   signed-in owner's valid browser session, and a present Origin equal to
   the console's scheme, host and port. Ignore forwarded headers when
   deciding origin and peer. A forged Host matching the Origin still fails.
2. **Paired phone gate.** Only the managed LAN listener can admit a
   paired browser. Require its exact served address and port, one matching
   Origin, no forwarding or hosted hop, an active remembered network and
   the live device's own valid browser session. Require both `today` and
   `today:terminal` on the pass. New browser codes that include Today
   include this permission and explain watch and keyboard control before
   scanning. Old passes keep their original rights until the owner selects Allow Terminal for that paired Today browser in Phone access. A standalone terminal grant
   never substitutes for this permission. The Today permission cannot
   open a shell or widen other grants.
   The signed-in owner at this computer can switch phone Terminal off
   in Phone access. This preference defaults on and survives restarts.
   When off, deny upgrades, hide the button and close live phone viewers,
   releasing keyboards. Leave desktop terminals and other phone actions
   alone. Off closes the viewers before it saves. When it cannot save, it
   stays off, says so and says how to fix it; on is only on once saved.
   Turning it back on never takes a keyboard. Removing a device,
   signing out, expiry, access shutdown or network suspension also end
   access. Recheck the live grant before opening a capture, taking the
   keyboard or writing. Never accept a hosted or relayed terminal.
   Match both permissions exactly and independently. Neither implies the
   other or any standalone shell permission. Only the local owner creates
   these codes or changes policy. Renewal, sign-in and Team changes never
   widen a pass. Missing policy means on. Unreadable or invalid policy
   means off with a repair message. Identify the LAN connection by its
   accepting listener, never a header. Register before the final check and
   synchronize upgrade and keyboard acquisition with policy changes.
   Revalidate the live store at least every 100 ms, including removals by
   another process. Close a sleeping or unreachable viewer and release its
   keyboard within 15 seconds without a heartbeat response. The desktop
   identifies the holding phone by name and can take the keyboard back.
   Never resize the agent from the phone.

   At pairing and before individual consent, explain that whoever holds
   the phone can type anything the agent accepts, including answers to
   permission questions. On HTTP explain that the network must be trusted.
   This exception concerns keystrokes only. Today approval buttons remain
   unavailable. Show the device name and last use at individual consent.
   Require the owner's signed-in loopback session, exact Host and Origin.
   Under the pairing store lock update only a live Today browser, preserving
   expiry and all other rights. Removal wins. The same row can withdraw
   Terminal immediately. An old phone says “Allow Terminal for this phone
   in Phone access on your computer.”
3. **Watching and typing.** Every connection starts watching. The server
   drops input until that connection holds the keyboard. Only a person's
   keystrokes or paste may become input. Allow only keyboard, composition, paste, click and wheel events while
   controlling. On a touch screen, taking the keyboard opens an ordinary
   typing line inside the tap itself, so the phone shows its keyboard, with
   buttons for the keys a phone lacks: Esc, Tab, arrows, delete, Ctrl+C and
   Enter. The line and buttons follow the same rules and leave with the
   keyboard. Discard all xterm.js responses to output during replay and
   follow, including unknown queries and focus changes. The existing PTY handles its own terminal replies
   and may send its usual raw-mode redraw on acquisition.
4. **Wire and paste.** Use binary frames for the screen and keys. Reserve
   JSON text frames for explicit control messages including take and give
   back. Unknown or malformed controls and resize requests fail without
   typing or resizing. Limit each frame and each reassembled message to
   64 KiB. Reject a paste over 64 KiB of encoded input in full with a
   readable explanation. Ask once before a multiline paste unless the
   program uses bracketed paste.
5. **One launch.** The browser selects the current agent's opaque session
   key, bound to its start time. Resolve it on the server against live local
   cards. Check the same OS user, process and recorded start on opening and
   on taking control. Only the card supplies the capture and control socket.
   Never accept a PID, path or socket from the browser. Keep the keyboard
   connection bound to this launch. On exit or replacement close both
   connections and never follow a reused name, PID, path or socket into
   another launch.
6. **One holder.** “Take the keyboard” acquires the existing exclusive
   `agentpty.DialKeyboard` lease. Show who holds it in plain terms, such as
   “the owner on the Today page”, without a login or machine name. A second
   viewer may watch but cannot steal control. “Give it back” returns to
   watching. Close the viewer and drop its lease on tab loss, sign-out,
   revoked access or 30 seconds without a pong. Give back the keyboard after
   five hidden minutes without a key. A lost client uses `Close` immediately,
   without waiting for the release acknowledgement. Returning or reconnecting
   always starts in watch mode after control is lost.
7. **Local priority.** A key in the session's own window immediately takes
   back the keyboard. The page reports loss and stays watching until another
   explicit take. Hold chat mail while a line is unfinished under the
   existing agentpty rule. Explain the wait and deliver once without
   interleaving.
8. **Untrusted screen.** Use an explicit link handler. Show the destination
   of an OSC 8 link and open only HTTP or HTTPS on a deliberate click with
   noopener. Disable OSC 52, title changes, permission requests from bells
   and all automatic navigation. Render names, holder labels and errors as
   text. Do not interpret output as HTML, persist it in browser storage,
   cache it or send the screen to another address.
9. **Bounded replay and follow.** The CLI keeps its original 256 KiB replay. Today opens at most the final 1600 KiB of the
   capture, beginning at a safe character and escape boundary or obtaining
   a safe redraw. Watching sends no redraw key. For a partial
   picture say “Showing recent output. Parts of the picture may be missing.” until a full
   redraw. Follow changes to the physical terminal's geometry. Avoid
   replaying old output at the new width. Compare text and cursor with
   full xterm.js replay on isolated Claude, Codex, Antigravity and ZCode
   recordings. The three non-ZCode recordings matched from 256 KiB. On
   ZCode every clipped tail through 1536 KiB differed. The 1600 KiB replay
   included the entire 1,600,473-byte recording. Longer sessions can have
   an incomplete picture. Keep captures outside the source tree. Follow new bytes once and in order. Rotation or truncation
   starts a fresh tail of that launch. Allow at most eight viewers per
   session. Each has one reader that stops with its socket. Bound queued
   bytes per viewer. A slow or hidden viewer falls back to a fresh tail
   without blocking the agent or another viewer.
10. **Audit.** Record keyboard take, refusal, loss and return with the actor,
    session identifier and time. Keep typed bytes, paste and screen contents
    out of audit events, server logs and error messages.

## Keep working

The Steward window, Meet rooms and direct messages, the standalone Today page
and its shape, approve and undo, the assistant card, and `bashy today --json`.

## How assertions are judged

As in `shapeware/chain-of-command`: `session gotest PKG NAME` needs an exact
passing test in the pinned module and fails on a missing or skipped one. Tests
marked browser run a headless browser against a sandbox console with a hostile
feed page. Stand-ins only: no live seat, no real account.

## Managing team members from a paired phone

This replaces the read-only Team rule in 1f99e10081de for newly issued
browser codes. Today selects Team by default. Settings leaves it unticked.
Before scanning, show “This phone can read, write to, add, start and stop
your agents.” Show the same line for explicit Team access on the command
line. Scanning the code grants access without a second prompt.

New Team codes carry both `team` and `team:write`. Only a live browser
device with those exact grants on the managed home network can POST to
`/api/team/add`, `/api/team/stop` and `/api/team/remove`. Starting through
`POST /api/today/chat/session` also needs `today`. Require the current
network, same Origin, JSON, the owner's inventory and input checks.
Recheck the live grant immediately before each action. Refuse peer devices,
the hosted relay and forwarded requests. Keep the original permissions
when renaming or renewing a pass. Old passes can read Team and need a new
code to manage members.

Team supplies member choices via `GET /api/team`. Today and Team together
can read `GET /api/today/chat/projects` for open sprint ids, numbers and
titles. Resolve the folder from the open sprint, or the computer's own choice
when there is no sprint, on the computer. No folder
or project list travels to a phone. Refuse unattended work, phone and app
pass management, assistant assignment, approvals, shaping and standalone terminals. Team alone never grants Today Terminal.
Explain on the phone which actions stay on the computer.

Claim a request id of 1 to 128 ASCII letters, digits, dots, underscores,
colons or hyphens per device before starting. Concurrent repeats wait for
the same outcome. Bound the cache and allow retries after failure. Limit
all phones together to five successful starts in a rolling ten minutes.
Reserve capacity while starting. Failures and duplicates consume no extra
capacity. The counter resets when the page server restarts. Record action,
time, phone name and outcome without message content. Report audit failures
in the server log without private details.

## Assertions

### A-01
Browser. A hostile feed fails to read the parent page, cookies, storage and chat text, and its own requests to every console endpoint carry no session.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFrameIsolated
PASS TestTodayFrameIsolated
```
exit: 0

### A-02
Browser. The feed cannot navigate the top page, submit a form to the console or open a window without a click.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFrameNoEscape
PASS TestTodayFrameNoEscape
```
exit: 0

### A-03
Browser. Each listed call works. An unlisted call, a chat call, an approval and a message from another window are refused and reach no endpoint.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayBridgeList
PASS TestTodayBridgeList
```
exit: 0

### A-04
Browser. The clipboard is written only in answer to a click.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayBridgeCopyNeedsClick
PASS TestTodayBridgeCopyNeedsClick
```
exit: 0

### A-05
HTTP only (Today chat has no WebSocket upgrade route in this version): the console's own origin passes. A foreign origin, another loopback port and a null origin are refused before a session starts.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatRealHandlerSecurity
PASS TestTodayChatRealHandlerSecurity
```
exit: 0

### A-06
A Host the console does not serve is refused, also when Origin matches that Host.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestChatHostRebinding
PASS TestChatHostRebinding
```
exit: 0

### A-07
An address, token or agent in the query or fragment changes neither where the page connects nor whom it writes to.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestChatIgnoresQueryTarget
PASS TestChatIgnoresQueryTarget
```
exit: 0

### A-08
A default paired phone can neither read nor write the chat. A read grant does not write. A relayed request is refused with both.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestChatDeviceScope
PASS TestChatDeviceScope
```
exit: 0

### A-09
A chat message that reads like an approval leaves the pending decision open.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestChatNeverAnswersApproval
PASS TestChatNeverAnswersApproval
```
exit: 0

### A-10
`bashy today --json` and the hosted copy contain no chat text.
```console
$ session gotest ./bundled/today TestRecordCarriesNoChat
PASS TestRecordCarriesNoChat
```
exit: 0

### A-11
For the explicit command-line turn runner only, each message gets one answer from one run of the assistant. Local and hosted Brief use live delivery under A-233. The separate Meet DM endpoint has its own delivery rules. Two messages that arrive together are answered one after the other, and the second run knows the first. Follow transcript order even when the clock repeats or moves backward. Exclude later questions from each turn. The assistant exits when the turn and its background work finish.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestAssistantChatStartsAndStops
PASS TestAssistantChatStartsAndStops
```
exit: 0

### A-12
After the member's tool or model changes, the history is still there and the next message goes to the new session.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestAssistantChatSurvivesModelChange
PASS TestAssistantChatSurvivesModelChange
```
exit: 0

### A-13
Send, read, follow, start and stop work from the command line with --json, and an error names the next command.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestAssistantChatCommands
PASS TestAssistantChatCommands
```
exit: 0

### A-14
Keep working: the Steward window sends, follows and shows history as before.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestStewardWindowSignInOpensTheDoor
PASS TestStewardWindowSignInOpensTheDoor
```
Also covered by `pkg/meet` `TestRoleDMKeepsRoomAndBriefAcrossHandover` (history and brief across handover) and `TestStewardControlOwnerStatusStartStop` (send, status, start, stop).
exit: 0

### A-15
Browser. A feed that loads an image, script, style, font or frame from outside, fetches, opens a socket or sends a beacon with data in the address reaches nothing. A link opens only on a click.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFrameNoNetwork
PASS TestTodayFrameNoNetwork
```
exit: 0

### A-16
Browser. A message with a script tag, an event attribute, an image address or a script link runs nothing and loads nothing; the person sees it as text.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestChatTextIsInert
PASS TestChatTextIsInert
```
exit: 0

### A-17
Browser. A shaped page that fetches the two data files and the page list works unchanged. One that needs another fetch gives the shipped feed and a message with the command that updates it, never a blank frame.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayOldShapedPage
PASS TestTodayOldShapedPage
```
exit: 0

### A-18
Browser. When `apps/today/defaults-from` names a group, `view.read` and that group's `../<group>/view.json` return the group's settings overlaid by personal `view.json`. A request for any other group name is refused.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayDefaultsGroupView
PASS TestTodayDefaultsGroupView
```
exit: 0

### A-19
Browser. The core page draws Needs you items outside the frame using the existing needs part with real buttons. Clicking a button answers the item once over the existing owner-checked endpoint. The feed cannot trigger it.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayNeedsButtonsCore
PASS TestTodayNeedsButtonsCore
```
exit: 0

### A-20
Browser. `today.read` leaves out what the core page draws (`needs_you` section and item command answers) and clears `caught_up` when an open need exists, so Needs you and "You are caught up" never contradict each other.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFeedDedupsNeedsAndCommands
PASS TestTodayFeedDedupsNeedsAndCommands
```
exit: 0

### A-21
Only the owner's own sign-in chooses the assistant, from the members of the team. A paired device is refused, also one that may write in the chat.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatRealHandlerSecurity
PASS TestTodayChatRealHandlerSecurity
```
exit: 0

### A-22
In the explicit command-line turn runner, a message sent while the assistant still answers the one before it waits for its turn, and is then asked with that answer in view.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestAssistantChatWaitingMessageSeesTheAnswerBefore
PASS TestAssistantChatWaitingMessageSeesTheAnswerBefore
```
exit: 0

### A-23
The sign-in link of the chat brings the person back to Today, signed in. Sign-in returns to no address outside its fixed list.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatLoginReturnsToToday
PASS TestTodayChatLoginReturnsToToday
```
exit: 0

### A-24
A Today that is an app in the registry, as on every real computer, gets the same page as the built-in one: the chat, and the feed in its frame.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayRegisteredGetsFrameAndChat
PASS TestTodayRegisteredGetsFrameAndChat
```
exit: 0

### A-25
The chat works for every owner name: `PC\name` as Windows gives it, names with spaces and letters of any language. The PC's name in front makes no second chat.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestAssistantChatOwnerNames
PASS TestAssistantChatOwnerNames
```
exit: 0

### A-26
The server lists the assistant and open sprint seats. The person chooses an agent and only one listed seat receives the message.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodaySeats
PASS TestTodaySeats
```
exit: 0

### A-27
An owner's exact words reach a live manager or manually opened supervisor once. The same chat shows the named reply and delivery state. Busy sessions wait.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodaySteering
PASS TestTodaySteering
```
exit: 0

### A-28
When a session is stopped, limited or missing, the next holder can read pending mail. The chat names the reason and next step.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayInbox
PASS TestTodayInbox
```
exit: 0

### A-29
An explicit request to tell a manager forwards the instruction verbatim. A sprint status question uses the board.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayAssistant
PASS TestTodayAssistant
```
exit: 0

### A-30
Only the owner can send. An agent can answer its own mail. Neither operation answers an approval.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayProof
PASS TestTodayProof
```
exit: 0

### A-31
The core chat accepts only server-listed seats behind the existing owner and phone gates. The shaped feed has no steering operation.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodaySeatGate
PASS TestTodaySeatGate
```
exit: 0

### A-32
The page sends exact text to two terminal sessions and displays both replies without reload.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalRoundTrip
PASS TestTodayTerminalRoundTrip
```
exit: 0

### A-33
Only a signed-in owner starts a member with a purpose. Unattended work requires a separate explicit choice. The first message goes to the new session once. Closing the page leaves the agent running.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStartSession
PASS TestTodayStartSession
```
exit: 0

### A-34
The current supervisor offers all open sprints in one brief. Only the new session can confirm receipt. Managers continue running and report to the successor.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTodayTransfer
PASS TestTodayTransfer
```
exit: 0

### A-35
A missing or late confirmation leaves the former supervisor in place and Today shows why.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTodayTransferTimeout
PASS TestTodayTransferTimeout
```
exit: 0

### A-36
A request in chat reaches the new supervisor. The list reflects newly opened sprints and their managers.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayNewSprint
PASS TestTodayNewSprint
```
exit: 0

### A-37
Only a proven person posts as owner. Record an agent under its own session.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodaySender
PASS TestTodaySender
```
exit: 0

### A-38
A chat needs no sprint. With no sprint and no folder the computer uses its first offered checkout, or a private folder of bashy's own when it has none, never the home folder. A folder that is named must be a checkout offered by this computer.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStartSession && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStartWithoutSprint
PASS TestTodayStartSession
PASS TestTodayStartWithoutSprint
```
exit: 0

### A-39
Start the successor from Today. Transfer active and backlog supervision, confirm and create another sprint from chat. Route new submissions to the successor.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodaySuccession
PASS TestTodaySuccession
```
exit: 0

### A-40
Advertise retained mail when a holder takes the seat and deliver it on resume.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayInboxResume
PASS TestTodayInboxResume
```
exit: 0

### A-41
Answer progress from story counts and the latest note. A stand-in can read the board.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayBoardReader
PASS TestTodayBoardReader
```
exit: 0

### A-42
Show a safe cause and next step for a failed assistant turn.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFailure
PASS TestTodayFailure
```
exit: 0

### A-43
A paired owner can use the transient Today wire through a satellite.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHostedTodayAttachment
PASS TestHostedTodayAttachment
```
exit: 0

### A-44
A paired outpost can deliver the same request directly.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHostedTodayDrain
PASS TestHostedTodayDrain
```
exit: 0

### A-45
Both views read the same local transcript.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestHostedHistory
PASS TestHostedHistory
```
exit: 0

### A-46
Offline drafts retry once on the same computer when it returns.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayOffline
PASS TestHostedTodayOffline
```
exit: 0

### A-47
Show pairing when there is no computer.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayOffline
PASS TestHostedTodayOffline
```
exit: 0

### A-48
With no assistant, offer the agent list locally and a short next step on the selected computer when hosted.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayOffline
PASS TestHostedTodayOffline
```
exit: 0

### A-49
Only the signed-in owner from the same origin may request chat. Reject untrusted directives.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHostedTodayReject
PASS TestHostedTodayReject
```
exit: 0

### A-50
Only list, send and read are available on the computer. Text cannot supply arguments.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHostedTodayReject
PASS TestHostedTodayReject
```
exit: 0

### A-51
No chat bodies in hosted storage or audit, including late answers. Use the transient reply path.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHostedTodayOwner
PASS TestHostedTodayOwner
```
exit: 0

### A-52
Bound messages and send rate. Repeated IDs cause one run.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestHostedTodayRetry
PASS TestHostedTodayRetry
```
exit: 0

### A-53
Display untrusted replies as text.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayOffline
PASS TestHostedTodayOffline
```
exit: 0

### A-54
Message text cannot grant approval.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestHostedTodayRetry
PASS TestHostedTodayRetry
```
exit: 0

### A-55
Use the owner's seats and show update guidance for an older computer.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayOffline
PASS TestHostedTodayOffline
```
exit: 0

### A-56
Preserve the local console boundary and paired grants.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatRealHandlerSecurity
PASS TestTodayChatRealHandlerSecurity
```
exit: 0

### A-57
Hosted Today names the selected computer beside the agent and remembers the owner's choice in this browser. An offline choice stays selected and other owners' computers are absent.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayComputer
PASS TestHostedTodayComputer
```
exit: 0

### A-58
While waiting for a hosted answer, a tab reads every four seconds. Reads use a separate allowance from sends.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayPolling
PASS TestHostedTodayPolling
```
exit: 0

### A-59
The selected computer's current access rule for the owner's assistant must admit hosted chat.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestHostedTodayAttachment
PASS TestHostedTodayAttachment
```
exit: 0

### A-60
A session started from Today inherits the checkout and cache and can run the transfer command in the selected project.
```console
$ session gotest ./tests/todayfront TestTodaySessionAdapters
PASS TestTodaySessionAdapters
```
exit: 0

### A-61
Browser. A first visit shows the agent line, its conversation and one multiline box with Send. Shift+Enter inserts a line and Enter asks the assistant once.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAskAssistant
PASS TestTodayAskAssistant
```
exit: 0

### A-62
Browser. The agent list shows the assistant first, working agents with their sprint titles next and other members last. A person with multiple seats appears once. Switching keeps separate drafts and conversations.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWriteManager
PASS TestTodayWriteManager
```
exit: 0

### A-63
Browser. Choosing a stopped agent offers the remembered sprint, unattended work off and one Start and send button. Enter does the same. Deliver the retained message once. Keep the draft and link to Team on failure.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStartAgent
PASS TestTodayStartAgent
```
exit: 0

### A-64
Browser. The divider follows pointer drags across the feed, respects both minimum widths, works by keyboard, remembers the choice and resets on double click.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayDivider
PASS TestTodayDivider
```
exit: 0

### A-65
Browser. Close either side, bring it back at its old width and reload. Keyboard focus stays visible. The draft, running reply, unread mark and live feed survive. Narrow screens stack with the same buttons and no divider.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayClosePanels
PASS TestTodayClosePanels
```
exit: 0

### A-66
Browser. Local Today links reach available pages on this computer and omit unavailable destinations. Hosted links stay on the selected hosted site.
The desktop launcher opens Today at its console page. Its explicit Shape link still opens the editor. The header on Today, Sprint and Team offers those three destinations in order, marks the current page and omits unauthorized destinations; starred apps come before them (A-176). The existing All apps icon is the only launcher link in the header. On Today the phone and All apps icons share a center line.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayLocalLinks
PASS TestTodayLocalLinks
```
exit: 0

### A-67
The agent label in Team, Today conversations and sprint work uses the catalog name, tool, model and level. Unknown fields are omitted.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAgentLabel
PASS TestTodayAgentLabel
```
exit: 0

### A-68
Browser. A sprint title does not imply activity. An ended session shows not running and explains that Send waits for the next session. A live seat takes priority when one agent has several seats.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodaySeatAvailability
PASS TestTodaySeatAvailability
```
exit: 0

### A-69
Browser. A team member leased elsewhere with no chat seat is busy. Show the work and offer neither send nor start.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayBusyMember
PASS TestTodayBusyMember
```
exit: 0

### A-70
Browser. In a long list the assistant is identified, the selection is marked and a letter or the arrow keys move keyboard focus. Chat refreshes leave open rows, focus and scroll position intact. Closing the list applies pending updates.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayLargeList
PASS TestTodayLargeList
```
exit: 0

### A-71
An owner message to a manager pinned by instance reaches the live terminal even when the instance and control socket are on separate cards.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayPinnedManager
PASS TestTodayPinnedManager
```
exit: 0

### A-72
Browser. No assistant is required. Choose a stopped agent and send the first message with one start, one delivery and no assignment.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayNoAssistantStart
PASS TestTodayNoAssistantStart
```
exit: 0

### A-73
Browser. With no assistant the list opens with no assistant row and offers no way to appoint one in the chat. The Team page does that (chain-of-command A-161). The appointed member's row then comes first.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAssistantMenu
PASS TestTodayAssistantMenu
```
exit: 0

### A-74
Browser. The chat never changes the assistant: choosing another member only opens that member's chat. On this computer a link under the assistant's row leads to the Team page, where the change is made. A phone gets no such link. After a change there, the new assistant's row comes first.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAssistantChange
PASS TestTodayAssistantChange
```
exit: 0

### A-75
For a live answer with an interrupt control, ask the owner to stop the answer first. When the window only has an inbox, allow reassignment and mark pending questions stopped.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayAssistantFinishesFirst && session gotest github.com/qiangli/yoke/pkg/meet TestAssistantInboxChange
PASS TestTodayAssistantFinishesFirst
PASS TestAssistantInboxChange
```
exit: 0

### A-76
The signed-in owner sees open sprints in doing, review, backlog order, newest first. Return the number, title and optional goal. Exclude closed cards, absolute paths and temporary copies from the folder list.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodaySprintChoices
PASS TestTodaySprintChoices
```
exit: 0

### A-77
Resolve the selected card again before launch. Reject unknown or closed sprints and missing folders. Start in the first available recorded checkout without changing the sprint, its manager or supervisor. Include the number, title and how to read the card in the first message.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodaySprintLaunch
PASS TestTodaySprintLaunch
```
exit: 0

### A-78
Browser. Filter the shared chooser by number or words, show a one-line goal with an ellipsis and accessible full text, omit absent goals, and show the chosen sprint in the conversation. Remember the selection per agent.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodaySprintPicker
PASS TestTodaySprintPicker
```
exit: 0

### A-79
Browser. No sprint is the default for every agent, so a first message starts a session with no choice made, also when the computer has no sprint and no folder, or the board cannot be read. No sprint is first in the list, and after the matches while filtering. Only that option shows Folder, and only when there is more than one. Offer only full checkouts outside temporary and internal storage. Prefer the last eligible folder, then the server checkout, then the one used by the most open sprints. Distinguish identical names by parent. Start in that folder and send without adding a sprint.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayNewWork && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatWithoutSprint
PASS TestTodayNewWork
PASS TestTodayChatWithoutSprint
```
exit: 0

## Which Today is open

The page serving Today determines its mark. The computer keeps the house
even through the owner's cloud address. The hosted account page uses the
cloud. Both use the same Today drawing, with different badge shapes that
remain distinct at 16 pixels on light and dark backgrounds.

### A-80
The shared Today mark has a house and a cloud variant. Only the badge changes shape. Both have a legible 16 pixel tab icon and an opaque 180 pixel Home Screen icon.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayMarks
PASS TestTodayMarks
```
exit: 0

### A-81
The computer page names the house icons in the document head and displays the same mark beside its title.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayComputerMark
PASS TestTodayComputerMark
```
exit: 0

### A-82
The tabs read “Today · this computer” and “Today · cloud”. Use the same names when both are in the tray. The desktop module checks the menu with TestTodayMenuItem and TestTodayTrayLabels. The hosted page checks both layouts with TestTodayCloudMark.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTabName
PASS TestTodayTabName
```
exit: 0

### A-83
A computer page opened through the cloud relay still shows the house, keeps its feed and gains no chat access.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayRelayedMark
PASS TestTodayRelayedMark
```
exit: 0

## Phone access

### A-84
The local Today header opens the same Phone access component as Settings. It selects Today. Settings keeps the original default apps. Opening the panel while off creates no code. On a managed network, opening it while enabled shows the current code or the connected phone. Files and terminal remain opt-in.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayPhonePanel
PASS TestTodayPhonePanel
```
exit: 0

### A-85
An explicit Today grant lands at the clean Today address after one redemption. It admits feed and chat. Neither a default nor a read-only grant gains writes. With Today alone a phone cannot assign, launch, opt into unattended work, mint, shape, approve or manage the console.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayPhonePass
PASS TestTodayPhonePass
```
exit: 0

### A-86
A paired phone with chat write permission may send direct mail to the running Assistant. Refuse read-only devices and absent, stopped or one-shot targets. Phone chat cannot launch, assign or stop the Assistant. Never reinterpret text as a command selecting a different seat.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayPhoneDelivery && session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneLiveAssistant
PASS TestTodayPhoneDelivery
PASS TestPhoneLiveAssistant
```
exit: 0

### A-87
Revocation ends an open Today stream even while another device stays paired. Check before every event and while idle, including expiry and unreadable state.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayPhoneStream
PASS TestTodayPhoneStream
```
exit: 0

### A-88
Allow only on the confirmed private subnet with the same gateway hardware address. A changed or unknown network closes the port, including after restart. Remember the allowed network through sleep, loss of connectivity, restart and temporary failures. Reopen on return. A different network needs fresh consent and replaces the old one. Never bind a wildcard or public address.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneHomeNetwork
PASS TestPhoneHomeNetwork
```
exit: 0

### A-89
The extra listener accepts its current address and local name at the exact port. Refuse forged hosts, forwarded requests, OS login, owner cookies, missing or mismatched write origins, peer identities and unpaired clients.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneHost
PASS TestPhoneHost
```
exit: 0

### A-90
Before enabling, show every live browser device, what it can open and when it expires. Remove one phone or all without affecting other kinds of pairing. Keep terminal and files explicit.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneDevices
PASS TestPhoneDevices
```
exit: 0

### A-91
Normal local access stays unchanged. A loopback owner signs in and returns to the panel. Only that owner with the correct Host and Origin may change settings, revoke a phone or create a code. Reject malformed input, other users, paired devices, cloud and anonymous callers.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneOwner
PASS TestPhoneOwner
```
exit: 0

### A-92
Use one short-lived single-use ticket. On the new listener clear the code from browser history before redemption. No secret in logs, Referer, redirects or caches. Finish at the clean landing page.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneCode
PASS TestPhoneCode
```
exit: 0

### A-93
Preserve explicitly bound pairing, command-line codes and the existing sign-in requirement off loopback.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneLegacy
PASS TestPhoneLegacy
```
exit: 0

### A-94
Default off. Store the decision privately and atomically per port. Open only for an eligible browser or ticket. Closing, expiry and final revocation stop existing connections while loopback keeps serving. Turn off retires unscanned codes. Re-enable only after a deliberate choice.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneLifecycle
PASS TestPhoneLifecycle
```
exit: 0

### A-95
Fail closed on unavailable authentication, absent private address, occupied port, unreadable grants and corrupt preferences. Give a plain reason. No shell instructions or firewall, service or router change.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneFailure
PASS TestPhoneFailure
```
exit: 0

### A-96
In a browser, sign in from Today, return directly to the panel and allow access. Redeem a Today code on the second listener. Check the clean landing, absence of phone management, and all browser history entries.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneBrowser
PASS TestPhoneBrowser
```
exit: 0

### A-97
Keep the open phone conversation and last answer when the agent stops. Hide the box and mark the session ended. Switch only on explicit choice. The separate today.chat.read and today.chat.write scopes have no messenger or script consumers in the repositories. They still gate chat reads and writes separately and do not authorize starting the assistant.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayPhoneEnded
PASS TestTodayPhoneEnded
```
exit: 0

### A-98
Close upgraded phone sockets on removal and disable, including when another phone keeps the listener running.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneUpgrades
PASS TestPhoneUpgrades
```
exit: 0

### A-99
Unauthenticated requests must never trigger network probes. Check for address changes and revocations every two seconds. When the address stays the same, check the subnet and gateway every thirty seconds.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneProbeRate
PASS TestPhoneProbeRate
```
exit: 0

### A-100
On Today and in Settings, one click allows phones and shows one large code in view at desktop and phone widths. A double click leaves access on. Fold More choices. Switching between name and address reuses the code. Keep Turn off last and ignore it for one second after a transition.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneOneClick
PASS TestPhoneOneClick
```
exit: 0

### A-101
Count down to expiry and offer New code. Changing apps or duration replaces the open code. Show the connected phone after a scan, then wait for Add another phone. Keep existing phones visible and removable.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneCodeChanges
PASS TestPhoneCodeChanges
```
exit: 0

### A-102
Only the owner's managed mint can replace a code. Retire exactly the specified open browser ticket atomically with issuing its replacement. Unknown, used and messenger IDs do not disturb other codes. A concurrent scan either succeeds before replacement or is refused. Only owner status identifies the ticket redeemed by a phone.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneReplacement
PASS TestPhoneReplacement
```
exit: 0

### A-103
One built-in Team tile with a label, icon and tip appears in the app list. Offer Team in both phone panels. Select it for new Today codes only. Settings and command-line defaults remain unchanged.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPhoneChoices
PASS TestTeamPhoneChoices
```
exit: 0

### A-104
A phone with the original read-only Team pass reads members, tool, work state and limits. Deny add, stop, remove and shaping. Show the read-only notice and no management buttons. Preserve the owner's controls.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPhoneRead
PASS TestTeamPhoneRead
```
exit: 0

### A-105
Only link to granted apps from Today, Team and the launcher. Existing phones gain no permissions. An old Today phone following a Team bookmark gets plain instructions and a link back to Today.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamPhoneLinks
PASS TestTeamPhoneLinks
```
exit: 0

### A-106
List each of eight local sessions with steerable terminals once, including three of one tool and those already running a sprint. Join instance and terminal only by process and birth time. Exclude shells, foreign processes and expired claims. Show known labels, sprint or folder and start time. Distinguish two plan limits and a stopped terminal from the five running sessions.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayWindowSeats
PASS TestTodayWindowSeats
```
exit: 0

### A-107
Route owner mail and replies through the selected session, including phone sends. Keep conversations separate across same-tool siblings and replacement processes. Refuse mail to a stopped window. Reply and update instructions use bashy by default. A trial can name its matching executable with BASHY_TODAY_REPLY_CLI.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayWindowMail
PASS TestTodayWindowMail
```
exit: 0

### A-108
In a browser, distinguish same-tool windows by context, show running windows before stopped ones and explain why the feed can count more. Selecting a stopped session shows its history and reason with no composer.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWindowChooser
PASS TestTodayWindowChooser
```
exit: 0

### A-109
On a paired phone show a running terminal with no board role. Hide it once stopped.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWindowPhone
PASS TestTodayWindowPhone
```
exit: 0

### A-110
Use the most recent session-stamped sprint contribution as context, ignoring unverified author names and comments that predate this launch.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTodayWindowAttribution
PASS TestTodayWindowAttribution
```
exit: 0

### A-111
When two sprint roles use one reviewer name, merge them only if the terminal is the same. Preserve each conversation after reordering the board or losing one terminal. Keep queued role mail on its original seat.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayWindowRoleKeys
PASS TestTodayWindowRoleKeys
```
exit: 0

### A-112
When a sprint comment is stamped with a live shell card, attribute it to the nearest local parent terminal. Ignore stale claims, unrelated shells and writes from before this launch. A shell never becomes a chat recipient.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayWindowShellContext
PASS TestTodayWindowShellContext
```
exit: 0

### A-113
Every role on one terminal shows the same set of open sprints, newest activity first. A sprint appears once even when a session holds two roles. A single sprint keeps its title.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayWindowSprintContext
PASS TestTodayWindowSprintContext
```
exit: 0

### A-114
Show the local start time for sessions that began today. Add “yesterday” for the previous calendar day, or the date for earlier starts.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayWindowStartDate
PASS TestTodayWindowStartDate
```
exit: 0

### A-115
With only the Today panel enabled, the owner can still select a team member and chat. The Team page and management actions remain optional.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatEndToEnd
PASS TestTodayChatEndToEnd
```
exit: 0

### A-116
Once a plan limit no longer blocks, allow another message. Confirm the session receives owner mail and starts a turn, or report that delivery could not be confirmed.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayLimitRetry
PASS TestTodayLimitRetry
```
exit: 0

### A-117
The agent list and selected conversation explain an earlier plan limit. The owner can type again and read a failed delivery receipt.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayLimitRetryBrowser
PASS TestTodayLimitRetryBrowser
```
exit: 0

### A-118
After an estimated plan window expires, owner mail wakes the supervisor's real terminal stand-in. It receives the line, starts a sprint and verifies the submission.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayRetrySuccession
PASS TestTodayRetrySuccession
```
exit: 0

### A-119
Prove a session by its launch card in either card order. Keep the same process's instance claim among its names. Never combine stale or ambiguous records.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestProveCallerLaunch
PASS TestProveCallerLaunch
```
exit: 0

### A-120
A Today pool session with a separate mail claim confirms the supervision brief through the command, steers its manager, sends an update before owner mail, replies twice through the command and offers supervision onward.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTwoCardSuccession
PASS TestTodayTwoCardSuccession
```
exit: 0

### A-121
A dispatch harness and its own instance claim prove the runner's launch in either order. The two processes have different starts.
```console
$ session gotest github.com/qiangli/yoke/pkg/bus TestProveCallerDispatch
PASS TestProveCallerDispatch
```
exit: 0

### A-122
A headless weave worker that claims its mail still proves the live weave launch and runner start.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestWeaveDispatchProof
PASS TestWeaveDispatchProof
```
exit: 0

### A-123
A proven seat can say something before the owner writes and reply to an owner message twice. Keep the original answered and the ordered follow-ups as agent speech in the same conversation.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayFollowUp
PASS TestTodayFollowUp
```
exit: 0

### A-124
Refuse strangers, shells, replaced sessions and windows with no owner message. Permit the contacted window only for that exact launch. Reject empty or oversized text.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodaySayGuard
PASS TestTodaySayGuard
```
exit: 0

### A-125
The eleventh unprompted message from one session in ten minutes gives the next allowed time. The limit survives reads and separates sessions.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodaySayLimit
PASS TestTodaySayLimit
```
exit: 0

### A-126
Show a live update in the selected conversation, mark another agent unread, clear on opening and retain the messages once in order on reload.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayLiveFollowUp
PASS TestTodayLiveFollowUp
```
exit: 0

### A-127
Fresh Team codes include both grants, with a clear consent line. Settings and CLI keep existing defaults.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteNewCodeCarriesBoth
PASS TestPhoneTeamWriteNewCodeCarriesBoth
```
exit: 0

### A-128
Reject a write grant without Team. Preserve the exact grants of a renamed or renewed device.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteScopeWithoutTeamInvalid
PASS TestPhoneTeamWriteScopeWithoutTeamInvalid
```
exit: 0

### A-129
An old Team pass reads the roster and cannot add, start, stop or remove.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteGrantOldPassDenied
PASS TestPhoneTeamWriteGrantOldPassDenied
```
exit: 0

### A-130
Refuse managed writes through a cloud relay even with a live write grant. Reject other listeners and forwarded requests.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteRequiresManagedListenerAndRefusesCloudRelay
PASS TestPhoneTeamWriteRequiresManagedListenerAndRefusesCloudRelay
```
exit: 0

### A-131
Only the four exact POST routes admit these privileges. Refuse the excluded owner actions, including a terminal upgrade.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteExcludedActionsRefused
PASS TestPhoneTeamWriteExcludedActionsRefused
```
exit: 0

### A-132
A phone uses the same JSON, Origin, inventory and body checks as the computer.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteNoOrigin
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteBodyAndOriginChecks
PASS TestPhoneTeamWriteBodyAndOriginChecks
```
exit: 0

### A-133
Require both Today and writable Team. A sprint is optional: without one the computer picks the folder and does not name it. Reject a folder, unattended mode, missing or invalid request id and closed sprint.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneStartRestrictions
PASS TestPhoneStartRestrictions
```
exit: 0

### A-134
Only sprint number, title and id reach the phone. Withhold paths, private tasks and project choices.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneStartChoicesStrippedOfFolders
PASS TestPhoneStartChoicesStrippedOfFolders
```
exit: 0

### A-135
Removal after admission blocks the action. Audit with phone name and no message content. Report an unavailable audit log.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamAuditEarlyRefusals
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneAuditDiskFailure
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamWriteAuditAndRevokedBetweenGateAndAction
PASS TestPhoneTeamWriteAuditAndRevokedBetweenGateAndAction
```
exit: 0

### A-136

After authorization, a phone start survives disconnection with its own deadline. Recheck the grant on readiness and release just that lease on revocation or when the owner turns off phone access. Temporary network loss preserves the grant. A phone startup failure gives plain guidance for the computer.
Concurrent duplicate starts share one result. Concurrent different starts across devices respect the global limit. Failed attempts can retry.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneStartConnection
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneStartConcurrentCapacity
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneStartBoundedFlights
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneStartTrackerConcurrentAndGlobalLimit
PASS TestPhoneStartTrackerConcurrentAndGlobalLimit
```
exit: 0

### A-137
Use a new pass to add, start on an open sprint, stop and remove. Each action fails without Team and after revocation.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamLifecycle
PASS TestPhoneTeamLifecycle
```
exit: 0

### A-138
New codes show the permission line above the code in both panels. CLI Team selection carries the same notice.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamConsent
PASS TestPhoneTeamConsent
```
exit: 0

### A-139
At 390 by 844 add a member, choose an agent and sprint, start, confirm stop by member and sprint when present, and remove. Show local-only controls as a notice and tell old phones how to get access.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTeamBrowser
PASS TestPhoneTeamBrowser
```
exit: 0

### A-140
The signed-in loopback owner with the exact served Host and Origin can upgrade. Missing, null, malformed or different Origin, another scheme or port, a rebinding Host, forged forwarded headers, a non-loopback peer and missing or expired sign-in each fail before upgrade with zero capture opens or keyboard calls. Signing out in one of two tabs closes both sockets.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalGate
PASS TestTodayTerminalGate
```
exit: 0

### A-141
Browser and server. Legacy passes without `today:terminal`, including Today, terminal and combined grants including Team, a remote computer and a hosted relay have no button. Direct terminal requests through those paths cannot read or control even with a loopback relay hop. Exercise the phone route filter and the endpoint separately.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalLocalOnly
PASS TestTodayTerminalLocalOnly
```
exit: 0

### A-142
Browser. Replay and follow split primary and secondary device queries, cursor reports, keyboard flags and palette and foreground or background colour queries while holding the keyboard. The browser contributes zero key bytes even on repeated replay. Immediately afterward, browser key events for a printable x and an accented é each arrive once, even when input events accompany the key. A raw socket sending keys while watching reaches no writer. Also check XTVERSION, DECRQM, DECRQSS, XTGETTCAP, focus reports and a composed input arriving exactly once.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalQueries
PASS TestTodayTerminalQueries
```
exit: 0

### A-143
Strictly separate binary and JSON frames. Unknown, malformed, plain text and size frames type nothing and never resize. Check the 64 KiB boundary, oversized and fragmented messages, all-or-nothing pastes and a single confirmation for multiple lines outside bracketed paste.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalPaste
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalFrames
PASS TestTodayTerminalFrames
```
exit: 0

### A-144
Resolve only the selected live session key and verify owner and start again on take. Reject stale and foreign cards and browser-supplied paths, sockets and PIDs. Replace the card before take and again while controlling. The old connections close and the replacement receives no keys and exposes no screen.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalLaunch
PASS TestTodayTerminalLaunch
```
exit: 0

### A-145
Browser. Two tabs watch one process. Only the first explicit take succeeds. The second sees the holder, cannot type and can acquire after give back. An existing command-line controller also keeps its lease. Verify the displayed state and that a reload returns to watch. Identify a CLI holder as “a terminal on this computer” and never reveal an account or machine name.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalExclusive
PASS TestTodayTerminalExclusive
```
exit: 0

### A-146
Browser. Kill the controlling browser without a close handshake. A second client can promptly acquire without waiting for a release acknowledgement. Exercise the 30-second unanswered ping and five-minute hidden idle boundaries with a test clock. Sign-out and revoked access close viewers, stop output and free control, even with a quiet screen.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalDisconnect
PASS TestTodayTerminalDisconnect
```
exit: 0

### A-147
Browser and PTY. A local key immediately reclaims control. The browser shows loss and later keys do nothing until another explicit take. Queue chat mail mid-line and observe the waiting explanation, the intact line and exactly one delivery after the line finishes.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalLocalReclaim
PASS TestTodayTerminalLocalReclaim
```
exit: 0

### A-148
Browser. Hostile names, holder, errors and screen text inject no markup. OSC 52, title changes, bells and links have no automatic side effects. OSC 8 reveals the real address. Only a click on HTTP or HTTPS opens a window with no opener. Screen markers reach no browser storage, cache or other network destination.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalUntrustedOutput
PASS TestTodayTerminalUntrustedOutput
```
exit: 0

### A-149
Exercise the shared capture reader with a file over 100 MiB. Measure bytes read on initial replay. Read at most 1600 KiB, recover at split UTF-8 and control boundaries, compare ordinary replay and live bytes with the capture, then rotate and truncate without hanging or replaying old data.
```console
$ session gotest github.com/qiangli/yoke/pkg/chat TestAttachControlOldQuestionIsNotTyped
$ session gotest github.com/qiangli/yoke/pkg/chat TestAttachCaptureTail
PASS TestAttachCaptureTail
```
exit: 0

### A-150
Eight viewers of one session work, a ninth fails, another session remains available. Stall one reader and exceed the bounded queue. The producer and fast viewer keep up, the slow viewer recovers with a fresh tail, and closing releases the reader and viewer slot.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalBackpressure
PASS TestTodayTerminalBackpressure
```
exit: 0

### A-151
Take, refuse, lose and return produce events identifying the actor, session, action and time. Unique markers in keys, paste and screen bytes are absent from the audit trail, logs, failure text and socket close reasons.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalAudit
PASS TestTodayTerminalAudit
```
exit: 0

### A-152
Browser and PTY. Watch the selected agent's existing capture, compare live binary bytes and use a full-screen program. Escape, arrows, interrupt and paste reach the same process after take. Chat and Terminal, dragging the divider, hiding and restoring either pane, reload and close leave the process and its dimensions unchanged. Exit ends the stream with a visible final screen. Resize the underlying window while watching and check geometry. Also rerun TestE2ETerminalRunsAShell and TestE2ETerminalRefusesCrossOrigin on the standalone shell.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestStandaloneTerminalBrowser
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalEndToEnd
PASS TestTodayTerminalEndToEnd
```
exit: 0

### A-153
Browser. A missing capture gives a disabled button with a reason. A watchable session without keyboard control, including the Windows capability case, shows output and explains why the keyboard cannot be taken. No fallback shell starts. After a minute without a reply to direct mail, show a notice, unless the agent still works (A-230). Offer View terminal only when the local owner can already watch that session. Opening it never takes the keyboard.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalAvailability
PASS TestTodayTerminalAvailability
```
exit: 0

### A-154
Browser. The console shows the readings once, as a strip of tiles above both panes. They stay visible when either pane closes, including at phone width. The feed and its fallback omit the duplicate. Fresh readings update the panel in place.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStatsPanel
PASS TestTodayStatsPanel
```
exit: 0

### A-155
A newly paired Today phone on the active LAN may watch. Missing, stale, expired, wrong or revoked grants, peers, owner cookies on the LAN, non-managed listeners, forged Host, missing or multiple Origin, forwarded and hosted connections fail before capture. Check the route and handler independently, including both directions of exact permission matching, renewal and forged listener headers. No standalone shell access.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTerminalGate
PASS TestPhoneTerminalGate
```
exit: 0

### A-156
Only the signed-in local owner can change the default-on Phone access switch. Persist both settings. An old Today pass stays blocked until the signed-in local owner selects Allow Terminal for that phone. Grant only today:terminal to that browser without a new scan. A pass without Today stays ineligible. Other devices and the standalone shell stay unchanged. Switching off, removal and sign-out close live sockets and release the holder without another input. Recheck expiry and network loss. Also test damaged storage, races with upgrade and take, external removal within 100 ms polling, no heartbeat for 15 seconds, named desktop takeover, per-device withdrawal, concurrent removal and rejected owner actions from a phone or relay. Desktop and unrelated phone access remain intact. A fresh connection always starts watching.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTerminalPolicy
PASS TestPhoneTerminalPolicy
```
exit: 0

### A-157
At phone width the pairing notice explains Terminal. Watch a live session, discard input while watching, explicitly take the keyboard, type exactly once, give it back and switch to chat. A competing desktop holder stays protected. Verify the old-phone guidance, the warning about permission questions, the named per-device action and unchanged PTY dimensions. With the switch off the button is absent and a direct connection fails.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTerminalBrowser
PASS TestPhoneTerminalBrowser
```
exit: 0

### A-158
Switching Terminal off holds when the setting cannot be saved: the live viewer closes, its keyboard is released, a new one is refused, and the answer and every later status say that the setting could not be saved. Switching on in that state fails and leaves it off. Once it can be saved, the warning goes away.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTerminalOffUnsaved
PASS TestPhoneTerminalOffUnsaved
```
exit: 0

### A-159
The machine-readable pairing data carries the same warnings a person sees on the command line for Terminal and Team, and none for a narrower pass.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPairJSONNotice
PASS TestPairJSONNotice
```
exit: 0

### A-160
Switching Terminal off for one phone holds when the pairing list cannot be saved: that phone's viewer closes, its keyboard is released, it cannot reconnect, and the answer says the change could not be saved. Another phone keeps its viewer. The phone returns only after an "on" that was saved.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTerminalOffUnsavedForOnePhone
PASS TestPhoneTerminalOffUnsavedForOnePhone
```
exit: 0

### A-161
Browser. Today is the person's dashboard. The strip draws every entry of the record's status text: a count, a share, a percentage with a meter, or plain words, so a new entry needs no change here. A percentage of 90 or more says "high". Text that arrives from another computer is never drawn as markup and never makes a link; agents, sprints and todos link to the Sprint page only when this console serves it. A usual reading that is not known yet keeps its place as a dash, so the panes below never move when readings arrive. An update keeps the keyboard focus. An empty text shows no strip.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayDashboardStrip && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStripHoldsItsPlace
PASS TestTodayDashboardStrip
PASS TestTodayStripHoldsItsPlace
```
exit: 0

### A-162
Browser. The Today and Chat panes are one pair of cards. Their tops, bars and bottoms line up, on a laptop and on a large screen, under a strip of the same width. Both bars hold only a title on the left and actions on the right, in one font and size. The choice of agent is in the chat's content, not in its bar, and there is no "more" menu. At phone width nothing overflows.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayPanesAligned && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStackHoldsItsPlace
PASS TestTodayPanesAligned
PASS TestTodayStackHoldsItsPlace
```
exit: 0

### A-163
Browser. A feed page with no font of its own gets the font and size of the chat beside it. A font the page sets still wins.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFeedFont
PASS TestTodayFeedFont
```
exit: 0

### A-164
Browser. An agent started from Today keeps its Terminal when it is made the assistant. The Terminal opens the screen of the session it already had.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAssistantKeepsTerminal
PASS TestTodayAssistantKeepsTerminal
```
exit: 0

### A-165
Browser. In a short window the whole agent list opens in sight, not only its first row.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAgentListOpensInSight
PASS TestTodayAgentListOpensInSight
```
exit: 0

### A-166
When the assistant's tool is signed out, the chat says so and offers Sign in. It opens the tool's own sign-in in the browser on this computer. Only the owner at this computer may ask for it: not a paired phone, not another site.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAssistantSignIn
PASS TestTodayAssistantSignIn
```
exit: 0

### A-167
On a Mac whose outpost is a boot service, the page runs in the person's desktop session, so an agent it starts can use its saved sign-in. Before login the page runs all the same and moves there after login.
```console
$ session gotest ./internal/agentos TestDesktopSessionUnitIsWrappedOnlyOutsideTheDesktop && session gotest ./internal/agentos TestDesktopSessionMovesWhenThePersonLogsIn
PASS TestDesktopSessionUnitIsWrappedOnlyOutsideTheDesktop
PASS TestDesktopSessionMovesWhenThePersonLogsIn
```
exit: 0

### A-168
Browser. Words typed but not sent survive leaving the page and coming back. Each agent keeps its own text, the agent being written to opens again, and text that was sent or cleared stays gone. Words typed before any agent is shown go to the agent that opens.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayKeepsUnsentText && session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedTodayEarlyWords
PASS TestTodayKeepsUnsentText
PASS TestHostedTodayEarlyWords
```
exit: 0

### A-169
On a phone, one tap on Take the keyboard opens a visible typing line that already has the focus. A typed line and its Enter reach the program once, Esc, arrows and Enter work as buttons without closing the phone's keyboard, and the line goes away when the keyboard is given back.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneTerminalBrowser
PASS TestPhoneTerminalBrowser
```
exit: 0

### A-170
Browser. Plan with me on the owner's paired phone lists the requests and answers them there, with no sign-in. A phone paired for someone else reads them and is told to answer on the computer. The computer keeps its own sign-in link.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhonePlanWithMe
PASS TestPhonePlanWithMe
```
exit: 0

### A-171
A page refused on the phone listener says what to do: a connected phone goes back, any other learns how to connect. The answer stays 403, names neither the owner nor the computer, and a script still gets the short text. A phone stays signed in as long as its pairing lasts, no longer; the owner's own sign-in is unchanged.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneRefusalSaysWhatToDo && session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneSignInLastsAsLongAsThePairing
PASS TestPhoneRefusalSaysWhatToDo
PASS TestPhoneSignInLastsAsLongAsThePairing
```
exit: 0

### A-172
Browser. The chat's top bar holds one switch, Chat and Terminal, that keeps its place and marks the open view. An agent without a running session says so under Terminal, and the owner can start one there, the assistant included; its terminal then opens. Watching never takes the keyboard. Changing the agent goes back to Chat. Where Terminal is not allowed (a phone without the right, dhnt.io) only the title Chat is left.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatTerminalTabs && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalAvailability
PASS TestTodayChatTerminalTabs
PASS TestTodayTerminalAvailability
```
exit: 0

### A-173
A session that a restart of the computer ended is no address and blocks nothing: its member is offered a new start, and the start replaces the ended session. A session that still runs refuses a second one.
```console
$ session gotest github.com/qiangli/yoke/pkg/agentpool TestTodayLeaseReplacesEndedSession && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayEndedMemberCanStart
PASS TestTodayLeaseReplacesEndedSession
PASS TestTodayEndedMemberCanStart
```
exit: 0

### A-174
Browser. The chat link beside a sprint's manager opens Today's chat with whoever holds that seat now, never a new conversation under a recorded name. The link names the sprint's seat only; any other address in it is ignored. A sprint without a manager to chat with says so. Without Today, or behind the relay, the link opens Meet as before.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayOpensManagerSeat && session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMSprintManagerChatOpensTodaySeat && session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMSprintLinksToItsMeetRoomAndManagerChat
PASS TestTodayOpensManagerSeat
PASS TestDOMSprintManagerChatOpensTodaySeat
PASS TestDOMSprintLinksToItsMeetRoomAndManagerChat
```
exit: 0

### A-175
Browser. On Today, a click on Sprint or Team in the header opens that page beside the chat, without its own header and footer, and the conversation goes on: unsent words stay. Either side can be closed so that the other is full. The choice survives a reload, and Today brings the feed back. Opening an app does not scroll the page around it, so in a low window Show chat stays in sight. A link to a chat inside the app opens in the chat. Its sign-in link opens the sign-in page itself, never in the frame, and Today then has the app beside the chat again. A narrow screen does the same, one part above the other, and moves to the part that was just opened. The Today page may hold only this console's own pages that report this view (A-181) in a frame, and none behind a relay; a feed that loads one of them does so without the person's session, and still cannot send itself anywhere else.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayAppBesideChat && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFrameHTTP && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayFeedGainsNothingFromFrames && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodaySignInFromPageBesideChat
PASS TestTodayAppBesideChat
PASS TestTodayFrameHTTP
PASS TestTodayFeedGainsNothingFromFrames
PASS TestTodaySignInFromPageBesideChat
```
exit: 0

### A-176
Browser. The header on Today, Sprint and Team shows the starred apps, then Today, Sprint and Team: as many as fit in one row, at least one, also at phone width. When there are other apps, "..." after them lists every app this visitor may open, the recent ones first, each with a star. A page opened to the public lists none. The stars and the recent apps are the ones the Apps page keeps, also when it is open in another tab. The list does not change under the pointer. Escape closes it. Sprint and Team open beside the chat from there too; another app opens as its own page.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPageLinksStarredAndAll && session gotest github.com/qiangli/yoke/pkg/webconsole TestPageLinksVisitors && session gotest github.com/qiangli/yoke/pkg/webconsole TestAppsPageKeepsStarFromAnotherTab
PASS TestPageLinksStarredAndAll
PASS TestPageLinksVisitors
PASS TestAppsPageKeepsStarFromAnotherTab
```
exit: 0

### A-177
Browser. An agent's answer in the chat shows its lists (also nested and numbered), bold words, headings, tables and code as such. HTML in an answer is shown as text and never runs, no picture is loaded, and only http and https links work. The person's own words stay as typed.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatAnswerShapes
PASS TestTodayChatAnswerShapes
```
exit: 0

### A-178
Browser. Today, Sprint and Team show the background chosen on the Apps page, "none" included, with their text on a card. A page held beside the chat paints none of its own. The footer stays at the bottom.
Apps has the same header without the app links, because the list of all apps is its content. The three pages always have the way back to Apps, where Settings and Sign out are, also when apps open in new tabs. Every other page opened from Apps in the same tab carries the same top-right way back to Apps from one shared console part (A-283).
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestContentPagesUseAppsBackground
PASS TestContentPagesUseAppsBackground
```
exit: 0

### A-179
Browser. Every page has the same top bar: the header, Needs you and the stats. The bar and the content have the same place and width on every page. Needs you turned on shows on every page, also when nothing waits; on Today the list of requests takes its place while one does, and its heading says urgent as the box does. Two settings on the Apps page show or hide Needs you and the stats. Each tab keeps its own choice, from page to page and after a reload, so pages open side by side do not change each other; a new tab starts with the last choice made anywhere. The same holds for which side of the chat is closed. The settings icon in the header of the other pages has the same two and leads to all settings. A chat icon stands in the header while the chat is closed or on another page; it brings the chat back, with Sprint or Team beside it when asked from there. A phone does the same, with the chat below that page and in view; closing the chat leaves the page. On Apps the chat opens below the grid and scrolls into view on desktop and phone. The landing page and search stay in place. Closing and reopening chat keeps the draft. On Today it brings back the view from before the chat was closed. The setting alone decides, also when only the chat is open. When Needs you is hidden and a request waits, the header shows a bell with the count, and it opens the list. When the requests cannot be read, the bell says so. With nothing waiting there is no bell. A page held beside the chat has no top bar of its own. Sprint omits the duplicate gauge rows but retains their detail panels. The general stats link quota left to Vendors and decisions to the waiting requests. They use the last fresh Sprint readings, including the quota window selected by the board. An unavailable reading stays unknown. Without a recent page snapshot the Today record stays as before. The stats remain readable on a phone and do not delay page startup. Each part is written only for a visitor who may read its record.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTopBarNeedsAndStats && session gotest github.com/qiangli/yoke/pkg/webconsole TestTopBarOnlyForReaders && session gotest github.com/qiangli/yoke/pkg/webconsole TestTabsKeepTheirOwnView && session gotest github.com/qiangli/yoke/pkg/webconsole TestSprintStatsDetails && session gotest github.com/qiangli/yoke/pkg/webconsole TestAppsChatPanel
PASS TestTopBarNeedsAndStats
PASS TestTopBarOnlyForReaders
PASS TestTabsKeepTheirOwnView
PASS TestSprintStatsDetails
PASS TestAppsChatPanel
```
exit: 0

### A-180
Browser. The minimum a person needs away from the computer: the chat, Team and Sprint. With a paired device, on a phone and on a large screen, one person adds a team member, gives it work in the chat, answers a request on Sprint, stops the work and removes the member, going from page to page by the top bar.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestMinimumPagesFromAwayEndToEnd
PASS TestMinimumPagesFromAwayEndToEnd
```
exit: 0

### A-181
Browser. A page says how it can be shown: beside the chat, or only full. Saying nothing means only full. The app links on Today and the pages Today may hold follow this one report, there is no second list. Accounts, Inbox, Messages, Sprint and Team report "beside the chat" and fit there without their own header; another app opens as a full page as before. A registered app cannot ask for the place beside the chat, and a paired device is offered only pages it was given. A reload of Inbox or Messages stays on that page.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPagesReportTheirViews && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayReportedPagesBesideChat
PASS TestPagesReportTheirViews
PASS TestTodayReportedPagesBesideChat
```
exit: 0



### A-182
On a first start, Today shows preparation on phone and computer. Building the chat helper takes none of the agent's 30 seconds to become ready. If preparation fails, Today explains what failed and how to retry.
```console
$ session gotest ./tests/todayfront TestTodayFirstChat && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatPreparation
PASS TestTodayFirstChat
PASS TestTodayChatPreparation
```
exit: 0

### A-183
Browser. At phone width with only the chat open, a question that newly starts waiting on the person appears as one line above the chat input with the Needs you answer buttons, once for that question, and leaves when it is answered there. A question that was already open when the page loads shows there the same way, without a sound, also when the Needs you list is turned off. Answering keeps the existing owner-checked endpoint and rules.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatAlertShowsAndAnswers && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatAlertOpenAtLoad
PASS TestTodayChatAlertShowsAndAnswers
PASS TestTodayChatAlertOpenAtLoad
```
exit: 0

### A-184
Browser. The arrival sound is made in the page with no outside file, plays only after the person has touched the page once and only for a newly waiting question — never for one already waiting at load or still waiting at an agent — vibrates where the browser has it, and the remembered on/off choice silences later arrivals and vibration. The first consistent board seeds a silent set of IDs for the life of the page. Each unseen waiting ID alerts once even when others close. Retry a board missing the newest ID on the next poll. Stop polling on either read returning 401 or 403.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatAlertSound
PASS TestTodayChatAlertSound
```
exit: 0

## Install as an app

The computer's own place (house) is installable straight from the browser:
a web app manifest, its own window, and a plain page when the computer
cannot be reached. The cloud place's own manifest is the hosted service's
to serve and is specified, not built, here (see yoke's HOSTED.md).

### A-185
A `today.webmanifest`, linked from both the direct page and the relayed
one, names Today, opens in its own window (`display: standalone`), carries
192 and 512 pixel icons plus a maskable 512 variant, and names `start_url`
and `scope` as Today's own directory — resolved against wherever this
place actually answers from, loopback or behind a tunnel prefix alike —
never the console origin that also hosts Sprint, Team and the launcher. It
names no account, token, ticket, session or other secret. Both links carry
`crossorigin="use-credentials"`: a signed-in-only place like this one must
send its cookie on the manifest fetch itself, which browsers omit by
default even same-origin — without it the browser gets the sign-in page
back instead of JSON, and nothing installs. Icons and the offline worker
need no equivalent attribute: both are ordinary same-origin image and
classic-worker-script fetches, credentialed by default.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayManifestServed && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayManifestScopedBehindPrefix && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayDirectManifestLinkAndServiceWorkerRegistered
PASS TestTodayManifestServed
PASS TestTodayManifestScopedBehindPrefix
PASS TestTodayDirectManifestLinkAndServiceWorkerRegistered
```
exit: 0

### A-186
Every icon the manifest lists is served at the exact size it claims.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayManifestIconsServed
PASS TestTodayManifestIconsServed
```
exit: 0

### A-187
The page relayed through the cloud links the same manifest (with the same
`crossorigin="use-credentials"`, A-185) and theme colour as the page opened
directly, keeping the house identity of A-83, and that manifest names the
relay's own forwarded place as its scope — never a bare origin root shared
with whatever else answers there.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayRelayedManifestLink && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayRelayedManifestScoped
PASS TestTodayRelayedManifestLink
PASS TestTodayRelayedManifestScoped
```
exit: 0

### A-188
Browser, phone width. Phone access shows exactly one of: the Install button,
when the browser has itself offered to install (Android/Chromium's
`beforeinstallprompt`), or the existing manual Add to Home Screen steps,
when it has not (iPhone). The button triggers the browser's own prompt and
the panel falls back to the manual steps once that one-shot offer is used
or the browser revokes it; it never shows both at once.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestPhoneInstallAffordance
PASS TestPhoneInstallAffordance
```
exit: 0

### A-189
A plain, static "can't be reached" page with a Try again control exists for
the installed window to fall back to, and the worker that serves it offline
caches nothing but itself, that page and the one icon it uses: no Today
page, no API answer and no signed-in state is ever kept on the phone. Both
the page opened directly and the one relayed through the cloud register
that worker, each scoped to its own true path, never wider.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayOfflinePageServed && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayRelayedServiceWorkerRegistered
PASS TestTodayOfflinePageServed
PASS TestTodayRelayedServiceWorkerRegistered
```
exit: 0

### A-190
Browser. A still choice prompt appears once in Needs you and above the chat input at phone and desktop widths. Show the question and only Open terminal. Sound again when the same question returns after a screen change.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitChoiceRepeats
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitDesktopWidth
PASS TestTodayWaitDesktopWidth
```
exit: 0

### A-191
Browser. Show still yes/no and free-text questions as plain text with only Open terminal. Never render markup, answer buttons or an input field.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitYesNoAndFree
PASS TestTodayWaitYesNoAndFree
```
exit: 0

### A-192
Refuse every terminal wait answer with HTTP 403 and type nothing, including for stale IDs. Clear the entry when the prompt leaves.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitAnswersForbidden
PASS TestTodayWaitAnswersForbidden
```
exit: 0

### A-193
Browser. A running agent whose screen stays unchanged for a long while with no recognised prompt and no finished turn shows no guessed question: the chat says the agent has been quiet for that many minutes and offers one button that opens its terminal. The button only opens the terminal and types nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitQuietOpensTerminal
PASS TestTodayWaitQuietOpensTerminal
```
exit: 0

### A-194
Only callers who may type in that terminal see a wait in either Needs read, including the count. Show permission questions as text. Hide sign-in and secret prompt text. Offer only Open terminal.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitSafetyNoSecretsNoPermissionButtons
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitVisibilityAndRepeat
PASS TestTodayWaitVisibilityAndRepeat
```
exit: 0

### A-195
Browser. A still Claude Code Bash permission prompt in the 2.1.112 layout
(“Do you want to proceed?” followed by numbered choices) appears once
in Needs you and in chat, including silently at page load. Only a viewer
who may type in that terminal sees this question. Open terminal selects
that session at phone and desktop widths. No answer is sent from chat.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitClaudePermission
PASS TestTodayWaitClaudePermission
```
exit: 0

### A-196
Reply names the update and reaches only its sender. Reject unknown updates.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayUpdateReply
PASS TestTodayUpdateReply
```
exit: 0

### A-197
Unaddressed turns list open member updates and the forwarding command.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodayOpenUpdates
PASS TestTodayOpenUpdates
```
exit: 0

### A-198
A final answer survives timeout while the agent continues in the background. A turn that ends in a failure is shown as failed, never as the answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestDMFailedFinalIsNotAnswer
$ session gotest github.com/qiangli/yoke/pkg/meet TestDMFinalBeforeExit
PASS TestDMFinalBeforeExit
```
exit: 0

### A-199
A queued message reports the previous turn and the time waiting began.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestDMWaitingSince
PASS TestDMWaitingSince
```
exit: 0

### A-200
A large structured turn preserves the complete answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestDMCompleteAnswer
PASS TestDMCompleteAnswer
```
exit: 0

### A-201
On desktop and paired phone, Reply sends the chosen update ID even if the same agent holds another seat. Display the recipient.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayReplyAction
PASS TestTodayReplyAction
```
exit: 0

## Sprint and Team on the hosted Today page

### A-202
The only new computer reads are `sprint` and `team`. They carry no other fields. The hub, satellite and computer reject unknown operations and extra fields; the browser supplies no path, URL or filter.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadClosedOperations
PASS TestHostedReadClosedOperations
```
exit: 0

### A-203
These reads call record functions directly, never console HTTP routes, start no process and change no state.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadHasNoSideEffects
PASS TestHostedReadHasNoSideEffects
```
exit: 0

### A-204
The reads expose only the paired-phone projection: Team omits task, stop_reason and addable; Sprint contains the brief board's doing and backlog columns. Paths, tokens, addresses and OS logins never appear. An answer over the connection limit produces a named error, never truncated data.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadPhoneProjection
PASS TestHostedReadPhoneProjection
```
exit: 0

### A-205
The outer page fetches records and sends them into a sandboxed frame without allow-same-origin. The frame's CSP forbids connections; it accepts messages only from its parent. The outer page accepts only ready, height, and ask-in-chat with a member and sprint id present in the record. It never sends a chat message itself.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadFrameIsolation
PASS TestHostedReadFrameIsolation
```
exit: 0

### A-206
The frame uses the computer's own Team and board part files vendored at a pinned commit, checked byte for byte. Data selects read-only mode, in which no action buttons exist.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadSharedParts
PASS TestHostedReadSharedParts
```
exit: 0

### A-207
Reads occur only while the page is visible, at most once per 15 seconds, with a budget independent of chat. Audit records name the operation and use the chat-read sampling policy.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadVisibilityAndBudget
PASS TestHostedReadVisibilityAndBudget
```
exit: 0

### A-208
Both read routes and the frame refuse strangers, members, bearer tokens, other Origins, other owners' computers and expired sessions. Refusals reveal no computer or member name.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadRefusals
PASS TestHostedReadRefusals
```
exit: 0

### A-209
An old computer or satellite yields a clear sentence naming what needs updating; chat continues to work.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadOldParts
PASS TestHostedReadOldParts
```
exit: 0

### A-210
Assignment remains a message sent by the owner in chat. The page may prepare text but cannot send it; after the owner sends it, the page reads again.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadAssignmentDraft
PASS TestHostedReadAssignmentDraft
```
exit: 0

### A-211
The Today menu orders Sprint, Team, Rooms. Rooms may remain a pushed copy and shows its age. A stand-in computer exercises both pages at desktop and phone widths; the contract judge runs before security review.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestHostedReadMenuEndToEnd
PASS TestHostedReadMenuEndToEnd
```
exit: 0

### A-212
Chat, pool and instructed work carry assignment facts from launch. Team reports live members including one-shot runs, their starter, sprint, task, start and latest output. A confirmed owner wait precedes ten minutes of silence. Working, peer waits, stopped and free remain distinct. Unknown facts stay unknown.
```console
$ session gotest github.com/qiangli/yoke/pkg/team TestTeamVisible
PASS TestTeamVisible
```
exit: 0

### A-213
Team switches between Organization, Assignments and Members. Team opens on Assignments if any member is working, waiting for the owner or another member, or quiet too long. Otherwise it opens on Members. Each state symbol and label stays on one line in the Assignments table. The Assignments view groups live windows by member and puts owner waits and quiet jobs first. Organization places workers under their sprint manager or starter. Both reuse the Sprint chat link, opening the newest live window with the others selectable. Only an owner may explicitly start an idle member. The agents command and Team share the assignment facts including todo and contact. Owner waits and prolonged silence surface in Needs you. Open the member chat for recent lines and the existing reply path. A one-shot run identifies its starter and refuses direct answers.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamVisible
PASS TestTeamVisible
```
exit: 0

### A-214
The read-only phone and dhnt.io record includes live bench status, sprint and start time. It excludes raw prompts, captures, session identifiers and unfiltered task text.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTeamVisible
PASS TestTeamVisible
```
exit: 0

### A-215
`bashy today --json` never emits a `caught_up` line beside open `needs_you` questions or when reads are `limited` (refused or failed) or still updating.
```console
$ session gotest ./bundled/today TestTodayCaughtUpOmitsOpenQuestions
PASS TestTodayCaughtUpOmitsOpenQuestions
```
exit: 0

### A-216
Under a gateway cap, both `brief` and `today` accept only the reading forms of the first page (none, `--json`, `--html`, `--group`, `--topic`, `--host`, `refresh`) and refuse `answer`, `install`, `push`, `seen`, and any unknown word or flag with a sentence naming the right way — keeping a risky pending request unanswered even with a detached parent and wide cap. It selects built-in adapters for its reads regardless of caller settings. It runs only from the program's own embedded `bundled/today` tree staged into a new private per-call folder (including background `today refresh` so late reads arrive in the cache), ignoring the caller's path content and passing only a short environment keep-list (`HOME`, `USERPROFILE`, `BASHY_HOME`, `XDG_*`, `TMPDIR`, `LANG`, `LC_*`, `TZ`, `USER`, Windows runtime variables; proxy and certificate variables only on the gateway's own service path) while dropping everything else (including `GOCACHE`, Go/C toolchain overrides, and any unknown caller variable); fake files, symlinks, caller-controlled copies, swapped files, tampered siblings (`recover.bsh`, `cmd/server/main.go`, `site.json`), and caller-planted environment variables never run or take effect.
```console
$ session gotest ./internal/agentos TestGatewayTodayAllowedUnderCap
PASS TestGatewayTodayAllowedUnderCap
```
exit: 0

### A-217
The closed `today_answer` channel inspects and confirms a needs request only from a verified transient owner directive with matching canonical digest and expiry, keeping agents unable to answer needs requests themselves.
```console
$ session gotest github.com/qiangli/yoke/pkg/weave TestTodayAnswerClosedChannel
PASS TestTodayAnswerClosedChannel
```
exit: 0

## Command line

- Bare `bashy` at a terminal prints a short summary of the last saved personal feed.
- Empty standard input at EOF without a terminal prints the same brief.
- The today JSON retains its previous data strings byte for byte.
- The first page counter recognizes brief, today and Today.
- The reopen button says Show brief.
- The owner’s local agent reads the saved personal look.
- A caller without the full personal view sees a line directing it to bashy brief and the two help lines.
- Only a full personal view can replace the saved look.
- A shared cache file or directory produces a repair hint instead of the saved look.
- The saved look gives its local save time and the command for a fresh look.
- The output fits within ten lines.
- POSIX startup settings keep the shell even at EOF.
- The brief suggests `bashy -i` for terminal windows.
- One line tells agents where to learn more.
- The brief exits with status 0.
- Reading the brief makes no network requests.
- Without a saved look the brief still responds within about a second.
- Invoking as `bash` keeps its shell behavior.
- Invoking as `sh` keeps its shell behavior.
- A leading dash in the invocation name preserves login behavior.
- `-l` preserves login behavior.
- `-c` still executes its command.
- `-i` starts the interactive shell.
- A script filename, including brief or Today, still runs the script.
- A registered command named brief takes precedence over the page alias; today still opens the page.
- Redirected commands still execute.
- Piped commands still execute, including a delayed first write.

### A-218
A detached capped caller cannot answer a request through either page name.
```console
$ session gotest ./internal/agentos TestGatewayTodayAnswerRefusedDetachedParent
PASS TestGatewayTodayAnswerRefusedDetachedParent
```
exit: 0

### A-219
A capped caller can read `brief --json`. Bare Bashy prints the brief guidance and exits without showing personal data.
```console
$ session gotest ./internal/agentos TestGatewayBriefReads
PASS TestGatewayBriefReads
```
exit: 0

### A-220
Bare Bashy reads the saved brief and preserves shell inputs.
```console
$ session gotest ./cmd/bashy TestBareBrief
PASS TestBareBrief
```
exit: 0

### A-221
Bashy's first page is Brief. The commands bashy brief and bashy today reach the same page with the same options and output format.
```console
$ session gotest ./cmd/bashy TestBriefCommands
PASS TestBriefCommands
```
exit: 0

### A-222
The saved look follows personal view access and cache permissions.
```console
$ session gotest ./cmd/bashy TestBriefScope
PASS TestBriefScope
```
exit: 0

### A-223
POSIX startup requests still reach the shell.
```console
$ session gotest ./cmd/bashy TestBriefPOSIX
PASS TestBriefPOSIX
```
exit: 0

### A-224
A script or registered command named brief keeps precedence over the page alias.
```console
$ session gotest ./cmd/bashy TestBriefNamePrecedence
PASS TestBriefNamePrecedence
```
exit: 0

### A-225
A permission question whose terminal counts down beside it is one urgent entry within seconds, stays that one entry while the countdown runs, and leaves when it is answered.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitCountdownIsOneUrgentEntry && session gotest github.com/qiangli/yoke/pkg/agentpty TestWaitFoundWhileACountdownRuns && session gotest github.com/qiangli/yoke/pkg/agentpty TestWaitScreenDrawsWhatIsSeen
PASS TestTodayWaitCountdownIsOneUrgentEntry
PASS TestWaitFoundWhileACountdownRuns
PASS TestWaitScreenDrawsWhatIsSeen
```
exit: 0

### A-226
A permission question of an open Claude Code session also reaches its owner away from the terminal: one request in Needs you with everything that will happen, Yes for this one time, and No. The page types nothing in the terminal (A-191, A-192 and A-194 stand); the CLI itself receives the answer. Hidden characters are spelled out and keys are masked. Yes is offered only when the request shows all of it: the whole command, the whole change to a file, every input of any other tool. Longer than the limit, partly masked, or replacing content that is not shown: only No, and the answer is given in the terminal.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookAnswers
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookShowsWhatItAsks
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookOffersYesOnlyForAllOfIt
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookMaskedOffersNoYes
$ session gotest github.com/qiangli/yoke/pkg/agentlaunch TestQuestionHookArgs
PASS TestQuestionHookArgs
```
exit: 0

### A-227
Only the person answers that request, yes or no, never an agent, not even the seated assistant on instruction: at the computer, or signed in as the owner through dhnt.io. A member, a wrong signature and an unsigned request decide nothing. No answer in time and an answer given first in the terminal are not a yes, and leave nothing in Needs you. One answer counts once: a second one, one for a finished question and one after the end are refused.
```console
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookRefusesAnAgent
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookRefusesTheSeatedAssistant
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTerminalQuestionAnsweredThroughTheRelay
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookAnswerCountsOnce
$ session gotest github.com/qiangli/yoke/pkg/ask TestPermissionHookSilenceIsNoAnswer
PASS TestPermissionHookSilenceIsNoAnswer
```
exit: 0

### A-228
A question handed over this way is listed once, not again from the screen. Another open request of the same session hides no question.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitHandedOverQuestionShowsOnce
PASS TestTodayWaitHandedOverQuestionShowsOnce
```
exit: 0

### A-229
A question in an agent's terminal that no chat in front has shown is announced once on the desktop, with the agent's name only: not when it was answered in time, not while somebody types there, not for a quiet terminal, and not twice when it was handed over as its own request. The person's off switch and quiet hours are respected.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestWaitNoticeOncePerQuestion && session gotest github.com/qiangli/yoke/pkg/webconsole TestWaitNoticeNotWhenAnswered && session gotest github.com/qiangli/yoke/pkg/webconsole TestWaitNoticeNotWhenTheChatShowedIt && session gotest github.com/qiangli/yoke/pkg/webconsole TestWaitNoticeSharedAndMissedReads && session gotest github.com/qiangli/yoke/pkg/webconsole TestWaitNoticeHandedOverQuestionOnce && session gotest github.com/qiangli/yoke/pkg/webconsole TestWaitNoticeWaitsWhileThePersonTypes && session gotest ./internal/membernotify TestWaitingNoticeSetting
PASS TestWaitNoticeOncePerQuestion
PASS TestWaitNoticeNotWhenAnswered
PASS TestWaitNoticeNotWhenTheChatShowedIt
PASS TestWaitNoticeSharedAndMissedReads
PASS TestWaitNoticeHandedOverQuestionOnce
PASS TestWaitNoticeWaitsWhileThePersonTypes
PASS TestWaitingNoticeSetting
```
exit: 0

### A-230
Browser. A minute after a message without a reply, the chat tells what the agent does. While its terminal is still being written to, it says that the agent is still working and for how long, without a button to the terminal. Once the terminal is still, it says that there is no reply yet and offers the terminal. For a session that has ended neither line appears: the chat says that it ended.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestTodaySeatActive && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalAvailability
PASS TestTodaySeatActive
PASS TestTodayTerminalAvailability
```
exit: 0

### A-231
An agent's quiet and ordinary waiting follow the one boss rule: any agent whose boss is an agent (sprint members even with nobody running above, and unsprinted sessions including those opened by the owner while a starter, running steward or running personal assistant runs) stays out of Needs you, its count and desktop notices. A permission and a sign-in always reach the person, also from a terminal the page cannot control. Help text in the log of an agent without a terminal is no question.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestGitaQuietWithoutLiveManager && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitHeldByRunningStarter && session gotest github.com/qiangli/yoke/pkg/webconsole TestWaitGoesUpToTheAssistant && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitPermissionStaysWithPersonEvenWhenHeld && session gotest github.com/qiangli/yoke/pkg/webconsole TestTeamVisible
PASS TestGitaQuietWithoutLiveManager
PASS TestTodayWaitHeldByRunningStarter
PASS TestWaitGoesUpToTheAssistant
PASS TestTodayWaitPermissionStaysWithPersonEvenWhenHeld
PASS TestTeamVisible
```
exit: 0

### A-232
When nobody runs above waiting or quiet agents, Needs you shows ONE aggregate entry in total rather than one per agent, and sprint members never appear as individual ordinary waits or desktop notices. Individual wait lines and desktop notices name the member (never only `"claude"`), and for a session the owner opened without a member name, its session name (such as `claude-fe3dfc72`).
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitBossRuleAndAggregate && session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayWaitNamesMemberOrSession
PASS TestTodayWaitBossRuleAndAggregate
PASS TestTodayWaitNamesMemberOrSession
```
exit: 0

### A-233
The Brief’s Assistant entry sends both successive messages to the current holder’s live conversation, including a holder identified by instance ID. Replies belong to the same Assistant chat. An absent named holder gets one steerable launch. A failed launch or a missing instance never starts a one-shot or sends to a different session. Stop interrupts only the current answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestLiveAssistantChat && session gotest github.com/qiangli/yoke/pkg/webconsole TestLiveAssistantPoolLaunch && session gotest github.com/qiangli/yoke/pkg/webconsole TestLiveAssistantStop
PASS TestLiveAssistantChat
PASS TestLiveAssistantPoolLaunch
PASS TestLiveAssistantStop
```
exit: 0

### A-234
When the local owner writes to a stopped Assistant with one saved session, use the same restoration as team start NAME. Never start a new pool conversation after a failed or ambiguous restoration.
```console
$ session gotest github.com/qiangli/yoke/pkg/teamctl TestBriefSavedSession && session gotest github.com/qiangli/yoke/pkg/webconsole TestBriefRestoredAssistant
PASS TestBriefSavedSession
PASS TestBriefRestoredAssistant
```
exit: 0

### A-235
One To name with no Cc keeps the existing direct conversation and shows its last 24 hours. Earlier messages opens a read-only view in the same chat using only history the person can already read. A line 25 hours old is hidden until the person opens this link, and hidden again on return. In a group the link appears only when that conversation has earlier lines and shows only those lines. Nothing is copied to the public board or deleted. Existing direct chat commands and seats keep working.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayChatSingleToReusesDirectChat
PASS TestTodayChatSingleToReusesDirectChat
```
exit: 0

### A-236
Browser. Adding a second agent opens one fresh local room whose roster is exactly the selected team members plus the sender, nobody else. The line above a message in a room names its addressees. New rooms have no Cc. A room stored with Cc keeps its To and Cc labels; its Cc agents are not asked, their answers are not taken, and the chip says “(no answer)” with the title “Reads this conversation without being asked to answer”.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestRoomForAdditionalReaderHasExactRoster
PASS TestRoomForAdditionalReaderHasExactRoster
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestRoomCcNeverAnswers
PASS TestRoomCcNeverAnswers
```
exit: 0

### A-237
In a room, only the distinct names in the To line answer a person's message, each at most once, and only a person's message may start an agent turn: an agent's reply never addresses or wakes another agent, so no cascade runs. A To line that repeats a name answers once, not once per copy.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestRoomDistinctToAnswerOncePerHumanMessage
PASS TestRoomDistinctToAnswerOncePerHumanMessage
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestRoomAgentReplyStartsNoOtherAgent
PASS TestRoomAgentReplyStartsNoOtherAgent
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMRoomPostAddressesTo
PASS TestDOMRoomPostAddressesTo
```
exit: 0

### A-238
A new room starts with an empty transcript: no line of any 1:1 chat or of any other room is copied into it, a member who is not a party to a 1:1 never reads it through the room, and the room routes keep hiding and 404-ing direct chats. Chat text stays out of `bashy today --json` and the hosted copy as before (A-10).
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestRoomCreatedWithEmptyTranscript
PASS TestRoomCreatedWithEmptyTranscript
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestRoomRoutesHideDirectChats
PASS TestRoomRoutesHideDirectChats
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestRoomNeverShowsDirectChatLines
PASS TestRoomNeverShowsDirectChatLines
```
exit: 0

### A-239
A started copy in a group is one separate local turn built only from that room's transcript, never carrying the private 1:1 chat's memory; for the owner of this computer, an addressed agent with a running session that can take messages receives the group message there (A-275) and answers with what it already knows, while private 1:1 chats are not copied in. Before the first send the room page shows a plain visible notice stating that a running agent answers with what it already knows, an offline one starts fresh, and private 1:1 chats are not copied in.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestRoomTurnBuiltFromRoomTranscriptOnly
PASS TestRoomTurnBuiltFromRoomTranscriptOnly
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMRoomFreshAgentsNotice
PASS TestDOMRoomFreshAgentsNotice
```
exit: 0

### A-240
Browser. A room survives reload: the same room is open with its own roster and transcript, the writing draft keeps the rules of A-168, and reload never starts a new room or an agent turn.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMRoomPersistsAfterReload
PASS TestDOMRoomPersistsAfterReload
```
exit: 0

### A-241
With rooms added, everything the chat already does keeps its assertion and its test: the Team and Sprint chat links (A-74, A-174), the paired-phone scopes (A-08), the terminal rules and status lines (A-190 through A-195, A-230), the stopped agent (A-63, A-234), unsent words (A-168) and privacy across surfaces (A-10, A-238).
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMSprintManagerChatOpensTodaySeat
PASS TestDOMSprintManagerChatOpensTodaySeat
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestChatDeviceScope
PASS TestChatDeviceScope
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayTerminalAvailability
PASS TestTodayTerminalAvailability
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayStartAgent
PASS TestTodayStartAgent
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestTodayKeepsUnsentText
PASS TestTodayKeepsUnsentText
```
exit: 0

```console
$ session gotest ./bundled/today TestRecordCarriesNoChat
PASS TestRecordCarriesNoChat
```
exit: 0


### A-242
The local page and commands use one team list. The person adds one or more agents; the page offers no Cc. Creating a group, sending to it and reading it work with JSON from the command line. Only selected team members and the sender belong. An agent stored in Cc is not asked and its answers are not taken. One agent keeps direct chat.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestLocalChatCommandsJSON
PASS TestLocalChatCommandsJSON
```
exit: 0

### A-243
If one agent in To stops during its turn, the others still answer and the page names the agent that did not answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMRoomStoppedToStillGetsOtherReplies
PASS TestDOMRoomStoppedToStillGetsOtherReplies
```
exit: 0

### A-244
Each turn in a group created by New message is read-only (ReadOnly=true, AllowUnsafe=false), including retries and follow-ups. No group turn is warm or steered. New groups store kind chat. A stored working directory under BASHY_HOME/meet-work also marks a group, even after an older writer drops kind and recipient fields. An unreadable record or unknown kind value gives read-only authority. No request or page control can widen it.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupTurnReadOnly
PASS TestGroupTurnReadOnly
```
exit: 0

### A-245
Reloading a group preserves its read-only turns.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupReloadReadOnly
PASS TestGroupReloadReadOnly
```
exit: 0

### A-246
Command-line posts to a group keep the same read-only authority.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupCommandReadOnly
PASS TestGroupCommandReadOnly
```
exit: 0

### A-247
A direct one-to-one chat keeps its existing authority.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDirectTurnAuthorityUnchanged
PASS TestDirectTurnAuthorityUnchanged
```
exit: 0

### A-248
Explicit meetings and sprint rooms retain their existing authority and BASHY_MEET_READONLY still applies. A readable legacy record without a kind or group marker is an older explicit room and keeps its authority. An unreadable record or unknown kind value is read-only. Test both cases.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestExplicitRoomAuthorityUnchanged
PASS TestExplicitRoomAuthorityUnchanged
```
exit: 0

### A-249
Stand-ins record actual group launch arguments and permission settings. Claude receives `--permission-mode plan` and `--disallowedTools=Bash,Edit,Write,NotebookEdit` without acceptEdits. agy receives `--settings` with permissions denying `write_file(*)` and `command(*)`. opencode receives the environment setting `OPENCODE_PERMISSION={"edit":"deny","bash":"deny"}`. Group launches request connector restrictions. The agy group deny list also includes `mcp(*)`. This checks the argument only. Claude receives --strict-mcp-config with no servers and ENABLE_CLAUDEAI_MCP_SERVERS=false. None receives an unattended flag. A tool without the required read-only protection cannot run the turn.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupVendorArguments
PASS TestGroupVendorArguments
```
exit: 0

### A-250
Before sending to a group the page says “A running agent answers with what it already knows; an offline agent starts fresh. Your private 1:1 chats are not copied in.” and shows “Agents here read and answer. To have work done, write to one agent.”
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMRoomFreshAgentsNotice
PASS TestDOMRoomFreshAgentsNotice
```
exit: 0

### A-251
A direct chat with a live terminal keeps the Chat and Terminal switch at desktop and phone widths when the person has permission.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDirectChatTerminalSwitch
PASS TestDirectChatTerminalSwitch
```
exit: 0

### A-252
In a group the person can select a participant name to open that agent’s existing direct chat with Terminal selected. If no screen is available the existing explanation appears. The same access rules apply, including phone permission and no access through a relay. Only the person types in a terminal. Group turns remain read-only.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestGroupParticipantTerminal
PASS TestGroupParticipantTerminal
```
exit: 0

### A-253
In chat a bell means sound is on and a crossed-out bell means off. The button keeps the accessible name Sound, title, pressed state, stored preference and arrival behavior. It is at least 44 by 44 pixels on a phone. Check both states at 390 and 1280 pixels.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestChatSoundBell
PASS TestChatSoundBell
```
exit: 0

### A-254
The original agent dropdown keeps its appearance and behavior, with Conversations appended. Beside it a plus button named New message, titled Write to several agents and at least 44 by 44 pixels on a phone, opens a clean draft with the current direct recipient already added. No direct history or unsent words appear in it. Cancel returns to that direct chat with its unsent words intact. Sending to just one agent still uses the direct conversation.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestNewMessageKeepsDirectDraft
PASS TestNewMessageKeepsDirectDraft
```
exit: 0

### A-255
A group turn never sets up vendor trust. Stand-ins verify that starting and finishing a group turn leaves existing trust and permission files unchanged. Absent files stay absent. Direct chats and explicit rooms retain their startup rules.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupTrustFilesUnchanged
PASS TestGroupTrustFilesUnchanged
```
exit: 0

### A-256
A group child has no terminal and reads EOF from null standard input. No trust or permission prompt is answered automatically. Ordinary prose about permission is still a valid answer. A failed empty turn shows one note and other participants can still answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupNoTerminalOrInput
PASS TestGroupNoTerminalOrInput
```
exit: 0

### A-257
Until its read-only delegation check and real turn pass, members using opencode remain available for direct chat but are absent from the group's Add list. Local group creation by command or page enforces the same limit.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestLocalChatExcludesOpencode
PASS TestLocalChatExcludesOpencode
```
exit: 0

### A-258
Every read-only group turn runs once without interaction in an empty private working directory made for that conversation under BASHY_HOME with mode 0700. It never uses the caller’s project or a warm session, steering or ACP. The prompt carries only the conversation’s own context. The same read-only launch and permission rules apply. A refused tool request does not discard an otherwise valid answer.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupOneShotPrivateDirectory
PASS TestGroupOneShotPrivateDirectory
```
exit: 0

### A-260
Each group answer has a time limit (20 minutes by default). If it runs out, the page says “NAME did not answer (took too long)”. Other answers remain visible. A timeout is distinct from an ordinary stop.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupTurnTimeoutNote
PASS TestGroupTurnTimeoutNote
```
exit: 0

### A-261
While a group reply is being prepared, the existing chat status names who is still writing. Finished and timed-out participants leave that status. A Cc reader never appears as writing.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMGroupWritingAndTimeout
PASS TestDOMGroupWritingAndTimeout
```
exit: 0

### A-262
From a group, tapping an agent's name keeps “Back to the meeting” and the meeting’s short title visible in that agent's Chat and Terminal, including when no terminal is available. One tap returns to the exact group after a reload too. The drafts stay separate. Choosing an agent manually clears the link. Check at 390 and 1280 pixels.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMBackToMeeting
PASS TestDOMBackToMeeting
```
exit: 0

### A-263
The owner can list local direct chats and group conversations together with bashy meet conversations --json. Only direct chats from this owner’s own history belong in that list. The page and command use the same record. One record per conversation in last-message order, newest first, carries a stable ID, title, recipients, last activity and closed state. Two groups with the same people keep distinct IDs. A short first question supplies the title, falling back to the names.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestConversationList
PASS TestConversationList
```
exit: 0

### A-264
Only the owner may list or rename conversations and only those already available to that owner. Agent callers get no list. Opening a conversation checks readership again. A title or a direct message never becomes a board post or context for a group. An ID alone grants nothing.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestConversationAccess
PASS TestConversationAccess
```
exit: 0

### A-265
Messages shows the same conversation records as the command. Selecting one continues that exact chat. A renamed title survives reload without changing the messages, order or ID. The owner can distinguish two groups of the same people. Existing board links, filters and read marks still work in Posts. Check phone and desktop.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMMessageConversations
PASS TestDOMMessageConversations
```
exit: 0

### A-266
Ended direct chats and closed groups stay in Messages marked Closed. Opening one shows its own history without a composer. It never starts an agent, reopens a meeting or follows a reused room number to another conversation.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMClosedConversation
PASS TestDOMClosedConversation
```
exit: 0

## One Chat and Messages page for the owner

“Local” in A-236 and A-239 describes where the room and the agent turn live. The owner can reach that same room from the computer, a paired phone or the hub. A-08 continues to reject relayed requests to the paired-device route. The hub uses its own signed-in delivery. A-252 and A-262 keep the way back even where a live terminal is unavailable. A-263 through A-266 use the same owner record everywhere.

### A-267
On the owner's directly paired phone, apply the existing chat rights to the same conversation list, history and groups. Reading requires chat read access. Creating a group, sending or renaming also requires write access. Pairing alone grants nothing. A visitor, an agent, a different person or a device without the right cannot see the owner's titles or messages or act on a conversation by ID. Terminal permission remains separate.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestConversationPhoneRights
PASS TestConversationPhoneRights
```
exit: 0

### A-268
Remove the phone while a conversation is open. End its live view at once and refuse further reads, updates, sends, renames and reconnects. An open group clears at once; a direct chat, the Messages list and a closed chat clear within 5 seconds while the page is visible, and at once when the page returns to the foreground. The owner's open computer page still works.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMConversationPhoneRemoved
PASS TestDOMConversationPhoneRemoved
```
exit: 0

### A-269
Through the hub, only the signed-in owner reaches that owner's conversations on the selected computer. Use the existing delivery and check access again on each action. Switching accounts or computers clears the old view. Keep the 32 KiB message and 64 KiB request body limits. Chat never sends file or media attachments on any device. Share only a link to web storage, a local path or a bashy:// link across computers.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestConversationHubOwner
PASS TestConversationHubOwner
```
exit: 0

### A-270
Draw and use the same Chat and Messages page on the computer, the directly paired phone and through the hub at 390 and 1280 pixels with equivalent owner rights. Compare direct chat, fresh groups, groups stored with Cc, replies, earlier messages, the list and its order, rename, closed history, participant links, named return after reload, drafts, sound and Posts. Groups read and answer only. Fail if a function is missing. The only exception is the live terminal through the hub. Its tab stays, explains where to open it and starts no stream. The directly paired phone has no such exception.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMChatMessagesParity
PASS TestDOMChatMessagesParity
```
exit: 0

## Links instead of files

Chat, groups and Messages carry no file or media on any device. A web link, a path on the computer where the conversation lives or a bashy:// reference is shared as text.

### A-271
On the computer and on the paired phone, Chat, groups and Messages draw http, https and bashy:// addresses as links with one function. A link shows its true address, opens nothing by itself, loads no preview and fetches nothing; it opens a new tab with rel noopener noreferrer. Other schemes such as javascript:, data: and file:, addresses with a user name, control or invisible characters, and a local path stay plain text. Markdown link text that differs from its address is drawn together with that address. Punctuation ending a sentence is not part of the address.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMChatLinks
PASS TestDOMChatLinks
```
exit: 0

### A-272
A file dropped or pasted into a Chat or Messages composer is refused with "Send a link or a path instead". Nothing is sent and the written text stays. Pasted text is kept.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMChatFileRefused
PASS TestDOMChatFileRefused
```
exit: 0

## Unread and @name in conversations

### A-273
A conversation with something new from another speaker since the owner last opened it is bold in Messages and in the Chat list. Opening it ends that on every device of the owner, because the mark is kept on the computer, not in the browser. For every conversation in the last list the computer gave, its mark decides, also in a view that stayed open; the browser's own count decides only for a chat outside that list. A direct chat the page shows when it loads counts as opened while the page is visible; a page in the background marks it when it is looked at. The owner's own last message is not new. The read right is enough to mark one read; a device without the right, another person, a foreign Origin and an ID that is not the owner's mark nothing. `bashy meet conversations` shows unread and `bashy meet conversations read ID` clears it.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestConversationUnread && session gotest github.com/qiangli/yoke/pkg/webconsole TestConversationUnread && session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMConversationUnread && session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMConversationUnreadTwoViews && session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMConversationUnreadShownAtLoad
PASS TestConversationUnread
PASS TestConversationUnread
PASS TestDOMConversationUnread
PASS TestDOMConversationUnreadTwoViews
PASS TestDOMConversationUnreadShownAtLoad
```
exit: 0

### A-274
In a group, @name in a person's message calls exactly the named To members for this one message, by agent id or by the name people see, ignoring case. The others read and stay silent, and the next message without @name goes to the whole To line again. An unknown or ambiguous @name, a Cc name and an e-mail address are plain text, and the To line answers. Before sending, the page says so in one quiet line with who gets the message, for example "No one here is called @Xyz. It goes to Sasha and Gita."; it never blocks sending, and an e-mail address gives no such line. The page says nobody was called only when the message reached no one. An agent's own text with @name starts nobody. Groups still only read and answer, and who may read does not change.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestRoomMentionCallsOne && session gotest github.com/qiangli/yoke/pkg/meet TestRoomAgentReplyStartsNoOtherAgent && session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMRoomMentionNote
PASS TestRoomMentionCallsOne
PASS TestRoomAgentReplyStartsNoOtherAgent
PASS TestDOMRoomMentionNote
```
exit: 0

## Group delivery to running sessions

### A-275
When the computer owner sends a message in a group and an addressed To agent has a running session that can take messages, the group message is delivered once to that running session through the same delivery as one-to-one mail, naming the group and the one reply command tied to that message (`--reply-to`), instructing it not to put anything from private chats into the group and not to agree to work without a record. No second copy is started. While waiting, the group shows the waiting state, and when the session answers into that group its reply appears under its name.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupRunningSessionGetsMessageOnce
PASS TestGroupRunningSessionGetsMessageOnce
```
exit: 0

### A-276
When an addressed To agent has no running session that can take messages, the started read-only copy gets only its display name, its agent id, its role and current sprint number or story id (no free-form task or sprint titles), and the line "You are a fresh session of NAME; say so if you do not know something." It may read and answer only, without 1:1 chat memory.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupFreshCopyKnowsIdentity
PASS TestGroupFreshCopyKnowsIdentity
```
exit: 0

### A-277
Text from a group is mail, never an approval and never more rights than the group gives. Only the person's own messages are delivered as the person's; an agent's text in a group never starts a copy or steers another agent's running session, who may read does not grow, and the group a session may answer in is fixed by the message it got.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupAgentTextStartsNobody
PASS TestGroupAgentTextStartsNobody
```
exit: 0

### A-278
Delivering a group message into an owner's running session is allowed only for the owner of this computer, never for another member or a visitor. Non-owners keep read-only fresh copies and never reach the running session.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupNonOwnerNeverReachesRunningSession
PASS TestGroupNonOwnerNeverReachesRunningSession
```
exit: 0

### A-279
When two agents are addressed in To, each gets the message at most once according to its own session state (running session or fresh copy with its own identity), keeps it as unread mail until it has answered, and answers under its own name.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupTwoAddressedAgents
PASS TestGroupTwoAddressedAgents
```
exit: 0

### A-280
Every addressed agent keeps a group message as unread mail until it has answered, so nothing stays only in the group. When a running session receives the message and ends before answering, no second copy is started and the message remains unread mail for that agent.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupAgentEndsBeforeAnswering
PASS TestGroupAgentEndsBeforeAnswering
```
exit: 0

### A-281
An answer in a group is tied to the room, the agent, and the exact message it answers; answering one question never clears another, including newer mail. Delivery uses the steer receipt to keep queued, handed-over unconfirmed, answered, and failed distinct. One failed agent never hides another still waiting, and a late answer still arrives.
```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupTwoQuestionsReplyTiedToMessage
PASS TestGroupTwoQuestionsReplyTiedToMessage
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/meet TestGroupDeliveryStatesAndMixedFailureLateAnswer
PASS TestGroupDeliveryStatesAndMixedFailureLateAnswer
```
exit: 0

```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMGroupMixedFailureAndDeliveryStates
PASS TestDOMGroupMixedFailureAndDeliveryStates
```
exit: 0

## A stale shared store in the Brief

### A-282
When a shared store is read from its saved copy, the Brief keeps the saved messages and its page shows one notice: the store, the time of the last successful fetch or “never synced”, and the command a person runs to try again. The inbox and chat reads report it once. It is taken only from the read's structured line; other output of the read or its helpers is not shown. The read does not become a failure.
```console
$ session gotest ./bundled/today TestBriefShowsStaleStore
PASS TestBriefShowsStaleStore
```
exit: 0

## The way back to Apps

### A-283
Browser. Every page opened from Apps in the same tab — built-in, mounted, proxied (including Outpost admin), shaped, and static site — has the same way back to Apps in the same place, top right, also on a phone (390 px) and under a route prefix, from one shared console part without breaking the page's own header, content policy or live connections. An app opened in new-tab mode (outside Brief, Sprint and Team) or alone on its own port omits that control.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestEveryTileHasWayBackToApps
PASS TestEveryTileHasWayBackToApps
```
exit: 0

## One Add button for a group

### A-284
Browser. A new group has one Add button and no To, Cc or Bcc. Its list names every eligible team member not yet added, online first, each with a dot and the word online or offline; a missing or unknown status shows as offline. An offline member can be added. Each added member shows its status and can be removed. The same page works under a route prefix and at 390 pixels.
```console
$ session gotest github.com/qiangli/yoke/pkg/webconsole TestDOMGroupAddUnifiedOnlineOfflineOrderAndSelection
PASS TestDOMGroupAddUnifiedOnlineOfflineOrderAndSelection
```
exit: 0
