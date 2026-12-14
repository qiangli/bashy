---
id: 01a27472-07d5-7c6f-baec-5da39481976f
seq: 91
form: page
type: decision
title: One word, vendor first, built-in as fallback
description: How agents choose a provider for plan, search, review and delegate. Use the same dhnt-lang word or sentence across tools. Apply this vendor first rule when mapping capabilities or deciding whether to extend a Bashy built-in.
tags:
    - vendor
    - agents
    - fleet
status: candidate
evidence: Sprint 858 owner direction and fleet command definitions, December 2026.
source:
    tool: codex-fe457f28
    episode: ep-97c23e4bb71d29c9
created: "2026-12-14T12:05:59Z"
---

# One word, vendor first, built-in as fallback

Keep the person’s request the same across assistants. For example, someone
asking to review a change should be able to say `review` in any tool.

Honor an explicit provider choice. Otherwise, choose a provider in this order.

1. Use the current assistant’s own feature if the person has enabled it.
2. Look for another enabled vendor feature the person can reach through
   their fleet or circle, including authorized outposts and team spaces.
3. Use the Bashy built-in if no eligible vendor provides the capability.

Keep the person’s permissions and approval requirements in force, including
before sending work to a cloud agent. If no option is available, explain
which capability is missing.

For implementers, the `commands` block of each fleet tool definition maps
common words to that vendor’s operations. For a worked example of how Bashy
selects a search provider, see `chooseSearchProvider` in
`bashy/internal/agentos/search_provider.go`.

Extend an existing built-in only to fill a gap for a supported vendor.
If a vendor already covers the request, map its feature to the common word.
