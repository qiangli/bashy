---
id: d1281b63-1f70-4de6-81f2-79e15bfd2c96
seq: 35
form: page
type: runbook
title: Form a team space and connect a member's agent
description: Owner and member steps for a circle, team group, shared room and shaped app.
tags: [team-space, circle, group, room, shaping, mcp]
status: candidate
---

# Form a team space and connect a member's agent

Run the team-space skill-script from the source tree with
`examples/team-space/team-space.bsh --help`. The owner works on the host
that will serve the app. Each member works under their own account.

1. Choose a circle and a fresh group name. The shared board uses the circle's
   Git storage. People outside the group who belong to that circle may see
   the room. Use a dedicated circle if the room needs the team's audience.
2. The owner runs `team-space invite CIRCLE EMAIL...`. Each invited member
   runs `onboard accept INVITATION_ID` after pairing their own machine.
   The owner then runs `team-space members TEAM EMAIL...` for accepted
   members. These command names stand for the scripts in examples/team-space
   and examples/onboard.
3. Choose the working style. For business, populate TEAM-admins and
   TEAM-contractors using the members step. For classmates, populate
   TEAM-students with the students. Teachers can open the shared app as
   members of TEAM. Family and friends use TEAM directly for both scopes.
4. Run `team-space setup TEAM CIRCLE HOST STYLE`. Keep the room ID it prints.
   Use `bashy meet invite ROOM AGENT` for each registered participant who
   needs a seat. A group label grants app access and does not seat an agent.
   If a step fails, use the individual steps in the skill guide to continue.
   Check the result with `bashy group ls TEAM`, `bashy share ls`,
   `bashy shape scope ls --app TEAM` and `bashy shape autonomy TEAM`.
   The starter app can read the caller's groups from its verified identity.
   The example website's identity.go and audience.go implement the group check.
5. Business uses owner approval. For the other styles, setup stops after
   setting scopes and autonomy because the CLI has no app co-approver grant.
   If the owner accepts the available policy, finish with
   `team-space share TEAM CIRCLE HOST`. Hosted provisioning and connector
   authentication on the hosted side are outside this recipe.
6. Give the member the app's actual site MCP URL. Probe it from their machine
   with `onboard connect URL --account REF --json`. A local MCP client that
   can launch a stdio command uses the absolute bashy executable with arguments
   `mcp connect URL --account REF`. Leave off --json for the running bridge.
   Verify from the agent by listing the site's tools.

## When the agent needs the person

Use P1 before accepting a change of approval policy, and continue only after
the owner answers yes. Use P3 when a working style has not been chosen.
Use P2 for a required credential. P4 applies only if a separate paid action
is proposed. Run the applicable command and wait for its answer.

```sh
bashy approve request --kind decision --title "Share with the owner as sole approver?" --option yes --option no --recommend no
bashy approve request --kind decision --title "Which working style?" --option business:Business --option family:Family --option friends:Friends --option classmates:Classmates --recommend business
bashy ask --prompt "Which credential does the client require?" --name CONNECTOR_CREDENTIAL
bashy approve request --kind decision --risk money --title "Approve the quoted plan cost?" --option yes --option no --recommend no
```

## Vendor clients

Hosted clients require a compatible remote MCP endpoint. A successful local
stdio probe proves only the member's local route. Check the current vendor
and account with `bashy connect --gateway CLIENT`.

- ChatGPT Business and Enterprise/Edu support full remote MCP subject to
  workspace permissions. Pro supports read/fetch. [OpenAI plan and permission details](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt)
- Claude Free allows one custom connector. Pro, Max, Ultra, Team and
  Enterprise also support custom connectors. [Claude connector guide](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)
- For Gemini, consult the account eligibility and custom app controls.
  For other vendors, use the client's catalog entry and stop if it lacks
  a compatible connector. [Vendor setup runbook](connect-vendor-agent-uis.md)
