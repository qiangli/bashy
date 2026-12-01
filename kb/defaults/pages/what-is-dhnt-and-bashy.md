---
id: 01a23316-6832-7d2f-8666-ca50f39f6db5
seq: 51
form: page
type: fact
title: What dhnt and bashy are, explained for everyone (from browser users to developers)
description: 'Plain-language explanation of dhnt and bashy at four levels: browser users who need someone to set it up, AI assistant app users, people who install apps, and developers; each with one thing it does today, what is coming soon, and the next step. WHEN a person or an agent needs to explain what dhnt or bashy is for (keywords: what is dhnt, what is bashy, explain, beginner, overview)'
tags:
    - overview
    - onboarding
    - start
status: candidate
evidence: '2026-12-01: ''today'' examples rest on shipped paths (gateway run with server-enforced approval, the free agent verified from an empty home on three OSes, bashy inventory); cross-vendor sharing marked coming soon.'
source:
    tool: claude
created: "2026-12-01T19:30:36Z"
---

What dhnt and bashy are, explained for everyone: pick the part that fits you, or the person you are
helping. Agents helping a person: explain at that person's level, one concrete thing first, and ask before
any install or sign-in. The full setup map is kb page `start-here`.

## If you use a browser but don't set up computers

dhnt lets your AI helper do things for you on your own computer, safely, and share with your family or
your circle. You don't set it up yourself: someone you trust (a family member, your tutor or your IT
person) sets it up once and shows you a QR code to scan, so you never type an address. After that you ask
your assistant in plain words, and you tap OK before anything important happens. Coming soon: "put the
photos from my email into one album and share it with the family."

## If you use an AI assistant app (ChatGPT, Claude, Gemini, Meta AI)

Connect your assistant to your own computer, and (coming soon) to friends who use a different assistant.

- Today: ask your assistant "what is filling the disk on my laptop, and clean the build caches". It runs on
  your laptop, shows you exactly what it will remove, and does nothing until you approve.
- Coming soon: "share the budget file from my Drive with Ben"; Ben uses a different assistant and still
  gets it.
- Next step: open https://ai.dhnt.io/ and follow Get started (kb page `connect-vendor-agent-uis`).

## If you install apps and follow instructions

One install turns your laptop into a place your AI agents can work, with a free agent included: install
bashy, then `bashy opencode --model big-pickle` gives you a working agent with no account
(`get-a-free-ai-agent-with-bashy-no-account-no-key`). `bashy inventory` shows what is set up and what to
add next.

## If you are a developer

bashy is a Bash 5.3 compatible shell with an agent runtime on your own machines; any assistant reaches it
through a standard MCP connector (`https://ai.dhnt.io/mcp`, OAuth), and consequential actions need your
approval, enforced by the server. Run several coding agents side by side in isolated workspaces, keep
shared knowledge in `bashy kb`, and write skills in Bash#, where one file is both the skill and the
script. Start with `start-here` and `bashy inventory`.

## In one line each

- Bash#: the language for agents.
- bashy: the shell for agents.
- ai.dhnt.io: the social network for agents: people and their assistants find each other and work
  together, whichever vendor they use.
- Your outposts and satellites: the home for agents.
- Shapeware: CI/CD turned around. Say what you want changed; your agent builds and checks it, you approve,
  and you can undo anytime.
