---
name: kb
description: Contract index for the kb surface. Search cases live in search.md; origin cases live in origin.md.
status: draft
---

# kb: contract

This folder holds the contracts for the `kb` surface, split by slice so concurrent stories extend the surface cleanly:

- [search.md](search.md) — `kb search --mode auto|lexical|semantic|hybrid`, `kb prepare`, bounded sync, ring isolation, forgotten-page vector removal, and `kb_search` MCP parity (story `74993a0941c9`).
- [origin/CONTRACT.md](origin/CONTRACT.md) — page `origin`, `kb confirm`, and quoted outside text (story `6cda7aa26efd`).
- [rules.md](rules.md) — approval-rule pages stay out of `kb search`, `list`, `doctor`, and agent context while `kb show` and rule readers keep working (story `c6bc7a418b40`).
- [confirm-offer.md](confirm-offer.md) — one-time end-of-story confirmation offer for opened, helpful kb pages from `reads.jsonl` (story `c6bc7a418b40`).
