---
id: 34dbadaf-2b6d-405b-9e14-aa958c5d4b01
seq: 55
form: page
type: runbook
title: 'Pair first, then connect your assistant'
description: 'Install bashy, pair this computer (outpost) with your own account, then connect your assistant — and what to do in the three account states (paired and online, no host paired, paired but offline). WHEN a person or an assistant starts the connector setup, or next_steps or hosts shows no reachable host (keywords: pair first, pairing, outpost, register, install bashy, no paired host, host offline, next_steps, hosts, connector)'
tags:
    - pairing
    - outpost
    - onboarding
    - connect
status: candidate
evidence: 'Sprint 785 R2 (story 98fefbcfba07): install one-liners and the pair flow from kb page start-here steps 3-4; the three states and the fake-gateway contract pinned by examples/vendor-gateway/pairing_test.go (loopback fakes, no network). Hosted next_steps ladder: umbrella todo d6b05e2dffd2 (K5).'
source:
    tool: claude
created: "2026-12-04T09:05:45Z"
updated: "2026-12-04T09:05:45Z"
---

# Pair first, then connect your assistant

Pairing comes before the connector. An assistant can only reach apps on a
computer that is paired with the person's own account and online; connecting
the assistant first leaves it with nothing to work with. The order is always:
install, pair, connect. The map is [[kb:start-here]].

Ask the person before every install, sign-in and approval, and continue with
what is already in place if they decline.

## 1. Install bashy on the computer

| OS | Command |
|---|---|
| macOS, Linux | `curl -fsSL https://dhnt.io/install.sh \| sh -s -- --no-service` |
| Windows (PowerShell) | `& ([scriptblock]::Create((irm https://dhnt.io/install.ps1))) -NoService` |

Check with `bashy --version`. Without bashy there is no outpost to pair.

## 2. Pair this computer (outpost) with your own account

Get a one-time code from your OWN account (ai.dhnt.io, Hosts, Generate invite
code; or `bashy paired-host invite`), then pair:

```sh
outpost register --code <code>
```

Pair with your own account only: the account whose code pairs the machine
owns it ([[kb:satellite-sharing-model-one-owner-mutual-membership-pair-with-your-own-account]]).
Details, publishing apps and keeping a host private:
[[kb:set-up-outpost-install-pair-publish-apps-and-keep-a-host-private]].

## 3. Connect the assistant

Add `https://ai.dhnt.io/mcp` as a custom connector in the assistant and
approve the dhnt sign-in: [[kb:connect-vendor-agent-uis]]. Then verify with
the read-only `hosts` and `next_steps` tools before offering any app: with a
paired host online, `next_steps` leads to your everyday apps
(`apps_host_list`, then `apps_discover` —
[[kb:add-your-apps-from-your-assistant]]).

## The three account states

Call `hosts` and `next_steps` first; the account is in exactly one state.

1. **A paired host is online.** `hosts` lists it as online and `next_steps`
   leads to your everyday apps. Continue with `apps_host_list` and
   `apps_discover` on that host.
2. **No host is paired.** Name exactly one next step — install bashy and pair
   this computer (steps 1 and 2 above, with the commands) — and stop there.
   No app tool works until a host is paired: do not present
   `apps_host_list`, `apps_discover` or `run_tool` results as if a host
   existed.
3. **The paired host is offline.** Say so: the host is paired but offline,
   so no call can reach it. Bring it back on that computer with
   `bashy outpost check` and the start command it names (for example
   `outpost restart`; see [[kb:outpost-install-check-fix-upgrade]]).
   Nothing is queued while the host is offline; retry only when `hosts`
   shows it online again.

`bashy inventory` is the same checklist on the machine itself; see
[[kb:inventory-what-is-installed-for-dhnt-bashy]].
