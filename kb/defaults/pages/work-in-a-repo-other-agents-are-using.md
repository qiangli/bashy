---
id: 01a291b4-de5d-7bdb-82ac-04f24fbcbee1
seq: 96
form: page
type: runbook
title: 'Work in a repo other agents are using: look first, own clone, pathspec commits, claimed pins'
description: 'How to work in a repository or submodule that other agents and sprints are using at the same time: check overlap, claims, runs and inbox first; work in your own clone, not the shared checkout; commit with a pathspec, never stash or stage everything; rebase and retest before each push; push the producer before the pin; claim pin bumps and gate lanes; announce intent and merges. WHEN starting work in a repo other agents are using, or bumping a shared pin'
tags:
    - concurrent-work
    - shared-checkout
    - claim
    - pins
    - workspace
    - collaborate
status: candidate
evidence: 'Sprint 936 (S936.1-S936.4): rules from project instructions and recorded lessons; verbs delivered in yoke 7d757130, ed6570b5, a0226034, 6c1d7481 and the S936.1 workspace verb.'
source:
    tool: pool-cpyrvqfmzydyuqnu
created: "2026-12-20T04:27:59Z"
---

# Work in a repository other agents are using

Several agents and sprints often work in the same repositories at once.
Each step below exists because skipping it has already cost another
agent its work or a green test.

## 1. Look before you start

See who else is working where you are about to work:

```bash
bashy sprint prune SPRINT        # OVERLAP lines: live sprints and holders, runs in flight, uncommitted files, live claims
bashy claim list                 # who holds which repo, lane or resource right now
bashy weave list --all           # runs in flight, per repository
bashy inbox                      # messages waiting for you
```

The overlap report names live peer sprints and counts stale ones. It
never blocks you; it tells you whom to talk to.

## 2. Work in your own clone, never in the shared checkout

A shared checkout is where others build and test, so half-done edits there
break their runs. A dispatched worker already gets its own workspace. A
manager doing story work itself asks for one:

```bash
bashy sprint workspace SPRINT --repo PATH [--repo PATH]   # one full clone per repo, at the origin tip
```

`bashy sprint end SPRINT` removes those clones only when they are clean
and fully pushed; anything else is kept and named.

bashy uses full clones, not git worktrees. A worktree shares objects and
refs with the checkout it came from, so work in one can move the other's
branches.

## 3. Commit with a pathspec; never stash or stage everything

```bash
git add FILE...
git commit -m "MESSAGE" -- FILE...
```

Never `git add -A` or `git commit -a` where others work: one agent's
commit then sweeps in another's staged files. Never `git stash` in a
shared checkout; a stash hides someone else's unfinished work and can
be popped by the wrong agent.

## 4. Rebase onto origin and retest before each push

```bash
git fetch origin
git rebase origin/main
# rerun the unit tests for what you touched, then push
git push origin HEAD:main
```

If the rebase conflicts in a file that another live sprint changed (see
step 1), stop. Do not resolve it by guessing. Ask through your chain of
command: `bashy approve request`.

## 5. Producer first, then the pin; claim what you integrate

- Push the producer module before you bump a consumer's pin to it.
- Hold integration and gate lanes with a claim, and release it after:

```bash
bashy claim NAME --intent "WHAT" --story SPRINT/STORY
bashy claim release NAME
```

- `bashy mod sync` takes the hold `mod-sync@MODULE` on the consumer it
  bumps. A second bumper is refused with the holder, its intent and the
  command to wait for it.
- Check pins afterwards: `bashy mod drift`.

## 6. Say what you change, and announce the merge

Before a change others will feel, post your intent where they read it,
and after you merge, announce it so others rebase onto it:

```bash
bashy sprint comment SPRINT -m "pushing yoke pkg/weave change; pin bump next"
bashy mb post "merged ...; rebase onto origin/main"
```

When your change breaks someone else's work in flight, tell them
directly rather than leaving them to find it.
