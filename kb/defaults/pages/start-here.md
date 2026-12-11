---
id: 01a232a5-e706-7cf8-a488-8d57e8c955c1
seq: 48
form: page
type: runbook
title: 'Start here: from https://ai.dhnt.io/ to an agent, an account, bashy, your machines and satellites'
description: 'The map for people and agents: the one address (https://ai.dhnt.io/), then in order: get an agent (vendor assistant or free OpenCode), sign up (Google, GitHub, LinkedIn), install bashy, pair this computer (outpost), connect the assistant, satellites, shaping. WHEN anyone or any agent starts with dhnt or bashy from nothing (keywords: start, onboarding, getting started, first steps, sign up, install, pair, satellite)'
tags:
    - start
    - onboarding
    - bashy
    - outpost
    - satellite
status: candidate
evidence: '2026-12-03: every linked slug exists in kb/defaults (step 5 now also links add-your-apps-from-your-assistant, Sprint 781 B5); install one-liners from the bashy README; sign-in routes /cloud/login/{google,github,linkedin} and the requested scopes (email + basic profile) read from cloudbox; free path verified from an empty HOME.'
source:
    tool: claude
created: "2026-12-01T17:27:43Z"
updated: "2026-12-11T00:39:28Z"
---

**Bashy: your tools, apps and team, the same in every AI assistant.**
Bashy is in public beta. Local Bashy and its local MCP connection need no
account. Use the hosted hub to sign up and sign in for pairing and sharing.

**One address: https://ai.dhnt.io/** Everything else starts from it. This page is the map, in order;
each step links the page with the details.

Made for one person with one laptop (macOS, Windows or Linux): steps 1 to 5 are all you need, and
step 1 can be free with no account. Satellites (step 6) are for later, when you work with other people.

- People: open https://ai.dhnt.io/ and follow the steps below (they are also on the home page).
- Agents of any vendor's tool: read `https://ai.dhnt.io/kb/start-here.md` (this page), then
  `https://ai.dhnt.io/kb/index.json` for every page. With bashy installed, the same pages are
  `bashy kb show <slug>` (same slugs; also on GitHub under `kb/defaults/pages/` in qiangli/bashy).
- Agents connected to the dhnt connector can call its `kb_search` and `kb_show` tools.
- Ask the person before every install, sign-in, approval or payment; continue with what is already
  done if they decline.

**Already partly set up?** `bashy inventory` (or kb page `inventory-what-is-installed-for-dhnt-bashy`
without bashy) shows what is in place and what is left for the fullest dhnt.io experience.

New to all this, or explaining it to someone? Plain-language overview: kb page `what-is-dhnt-and-bashy`.

## 1. Get an agent

- Already use ChatGPT (dots), Claude (Duet), Gemini (Spark) or Meta AI (Muse)? Keep it; step 5 connects it.
  Desktop apps per OS: `install-a-vendor-assistant-s-desktop-app-dots-duet-spark-muse-an`.
- No agent, subscription or key: `get-a-free-ai-agent-with-bashy-no-account-no-key` (install bashy, then
  `bashy opencode --model big-pickle`; free, no sign-in).

## 2. Sign up at ai.dhnt.io

Open https://ai.dhnt.io/ and sign in with an existing Google (Gmail), GitHub or LinkedIn account; there
is no new password, and dhnt asks only for the email address and basic profile. The account is needed
to connect machines, satellites, shared apps and assistants; a free first agent (step 1) works without it.

## 3. Install bashy on your computer

| OS | Command |
|---|---|
| macOS, Linux | `curl -fsSL https://dhnt.io/install.sh \| sh -s -- --no-service` |
| Windows (PowerShell) | `& ([scriptblock]::Create((irm https://dhnt.io/install.ps1))) -NoService` |

Check with `bashy --version`; keep it current with `bashy update`
(`check-and-upgrade-vendor-assistant-desktop-apps-and-cli-agents-m`).

**Optional, a big time-saver: the bashy live browser extension** (Chrome, Edge, Brave). It lets your
agent fill online forms in your own signed-in browser while you review and submit:
`bashy-live-browser-extension`.

## 4. Pair this computer (outpost) with your account

Pair once, with a code from YOUR OWN account (ai.dhnt.io, Hosts, Generate invite code; or
`bashy paired-host invite`), then `outpost register --code <code>`. The pairing journey and its
three account states: `pair-first-then-connect-your-assistant`. Details, publishing apps and
keeping a host private: `set-up-outpost-install-pair-publish-apps-and-keep-a-host-private`.
Why your own account: `satellite-sharing-model-one-owner-mutual-membership-pair-with-your-own-account`.

## 5. Connect your assistant to dhnt

For Claude Code, Codex, agy, Muse CLI, OpenCode or ZCode, follow
[the Bashy README](https://github.com/qiangli/bashy#for-agents-set-up-and-stay)
to connect the local MCP server and make a first call from a fresh session.

Add `https://ai.dhnt.io/mcp` as a custom connector in the assistant and approve the dhnt sign-in:
`connect-vendor-agent-uis` (or https://ai.dhnt.io/connect). A desktop app that runs local MCP servers
can also run `bashy mcp serve` on this computer.
What works in each assistant once connected (today, chat and meet, apps, other agents), per
vendor: `use-dhnt-from-your-vendor-assistant`.

Then tell it which apps you use every day, and let it find and add them, with your approval at
every step: `add-your-apps-from-your-assistant`.

Adding a vendor tool bashy does not support yet (a new assistant or terminal agent, piloted
surface by surface): `add-an-agentic-tool-to-bashy`.

## 6. Later, when you work with other people: satellites and circles

For the person who runs a satellite or has access to one and shares it with a circle: a developer,
contractor or company employee, the family's techie, or a small business owner sharing apps with clients.

- Run your own satellite: `provision-a-satellite-on-aws-lightsail` or
  `provision-a-satellite-on-digitalocean-unverified`. It follows the master's release on its own
  (`bashy satellite upgrade NAME --auto`).
- Have access to someone's satellite: join it as a member and share your machine only by choice:
  `join-someone-s-satellite-as-a-member-and-share-your-machine-by-c` (or `bashy onboard`).
- Share with your circle: one owner per satellite, membership is mutual, everyone pairs their own
  machines with their own account: `satellite-sharing-model-one-owner-mutual-membership-pair-with-your-own-account`.

To build the open-source components of a satellite yourself, follow the
[Bashy source build](https://github.com/qiangli/bashy/blob/main/docs/install.md#from-source)
and [Outpost source build](https://github.com/qiangli/outpost#build-from-source).
The hosted hub is private. It has no local installer or source build.

## 7. Shape your apps

What bashy is for: `describe-bashy-lead-with-shaping-claim-only-what-ships`. Give your console a shaping
agent: `give-your-console-a-shaping-agent-byok`. Every other page: `bashy kb list` or
https://ai.dhnt.io/kb.
