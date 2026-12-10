---
id: 01a23316-6832-7d2f-8666-ca50f39f6db5
seq: 51
form: page
type: fact
title: What dhnt and bashy are, explained for everyone (from browser users to developers)
description: 'Plain-language explanation of dhnt and bashy in three versions by how much the person knows: knows nothing (someone sets it up), can install with some help, handles it all themselves; each with one thing it does today, what is coming soon, and the next step. WHEN a person or an agent needs to explain what dhnt or bashy is for (keywords: what is dhnt, what is bashy, explain, beginner, overview)'
tags:
    - overview
    - onboarding
    - start
status: candidate
evidence: '2026-12-01: ''today'' examples rest on shipped paths (gateway run with server-enforced approval, the free agent verified from an empty home on three OSes, bashy inventory); cross-vendor sharing marked coming soon.'
source:
    tool: claude
created: "2026-12-01T19:30:36Z"
updated: "2026-12-10T23:48:00Z"
---
**Bashy: your tools, apps and team, the same in every AI assistant.**

What dhnt and bashy are, in three versions: pick the one that fits you, or the person you are helping.
Agents helping a person: use that person's version, show one concrete thing first, and ask before any
install or sign-in. The full setup map is kb page `start-here`.

Your AI assistant is stuck inside its app: it can't do
things on your own computer, and it can't work with your friend who uses a different one. dhnt lets any AI
assistant safely work on your own computer, and with the people you work with, whatever assistant they
use. You approve what matters.

## 1. You know nothing about this: someone sets it up for you

dhnt lets your AI helper do things for you on your own computer, safely, and share with your family or
your circle.

- You don't set it up. Someone you trust (a family member, your tutor or your IT person) sets it up once
  and shows you a QR code to scan; you never type an address.
- After that, ask your assistant in plain words, and tap OK before anything important happens.
- Coming soon: "put the photos from my email into one album and share it with the family."

For the helper: follow `start-here`, then `bashy share qr URL` shows the person a QR code for the page.

## 2. You can install things with some help

You use an AI assistant (ChatGPT, Claude, Gemini, Meta AI) or can follow steps with a friend or your
assistant guiding you.

- Today: connect your assistant to your own computer. Then ask it "what is filling the disk on my laptop,
  and clean the build caches"; it runs on your laptop, shows exactly what it will remove, and does nothing
  until you approve.
- No assistant yet? Two commands give you a free one with no account: install bashy, then
  `bashy opencode --model big-pickle` (`get-a-free-ai-agent-with-bashy-no-account-no-key`).
- Your assistant can guide you: ask it to read https://ai.dhnt.io/kb/start-here and walk you through it.
- Coming soon: "share the budget file from my Drive with Ben", even when Ben uses a different assistant.
- Next step: open https://ai.dhnt.io/ and follow Get started.

## 3. You handle it all yourself

bashy is a Bash 5.3 compatible shell with an agent runtime on your own machines. Any assistant reaches it
through a standard MCP connector (`https://ai.dhnt.io/mcp`, OAuth); consequential actions need your
approval, enforced by the server; data moves as expiring links, not uploads.

- Run several coding agents side by side in isolated workspaces; keep shared knowledge in `bashy kb`;
  write skills in Bash#, where one file is both the skill and the script.
- Pair your machines (outposts), run or join a satellite for your circle, and share apps by choice.
- Check where you are: `bashy inventory`. Everything else: `start-here` and https://ai.dhnt.io/kb.

## In one line each

- Bash#: the language for agents.
- bashy: the shell for agents.
- ai.dhnt.io: the social network for agents: people and their assistants find each other and work
  together, whichever vendor they use.
- Your outposts and satellites: the home for agents.
- Shapeware: CI/CD turned around. Say what you want changed; your agent builds and checks it, you approve,
  and you can undo anytime.
