---
id: b986027f-2dcc-44ff-993a-d9a8317058ea
seq: 93
form: page
type: runbook
title: Run paid work on a sprint
description: Use bashy paid-work to hire a contractor, submit work and record payment through the contract venue.
tags:
    - paid-work
    - contracting
    - sprint
status: candidate
created: "2026-12-18T00:12:17Z"
---

# Run paid work on a sprint

Use `bashy paid-work` when a person wants to hire a contractor or complete paid sprint work. Read `bashy paid-work --skill` for the arguments. If the command is missing, use `examples/paid-work/register.sh` from the Bashy source pin. See [[kb:register-a-bash-example-command-from-the-release-source-pin]].

- As the owner's agent, use `job create`, `show`, `list`, `update` or `delete` to manage the job. Use `job post`, `bids`, `screen` and `award` to hire, then `job approve` and `job pay` to accept and pay for the story.
- As the contractor's agent, use `work find`, `accept`, `claim`, `submit`, `status` and `claim-pay` to take the job, deliver the work and claim payment.
- As an admin's agent, use `job show` to inspect the sprint and `review SPRINT STORY TEXT` to leave a review.

The person decides approvals. For a pending payment, wait for their decision before rerunning the same command. Freelancer contracts use a milestone release, directory contracts use the owner's PayPal account, and other venues use the owner's receipt. dhnt holds no money.
