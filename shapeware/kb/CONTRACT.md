---
name: kb
description: Contract index for the kb surface. Search cases live in search.md; origin cases live in origin.md.
status: draft
---

# kb: contract

This folder holds the contracts for the `kb` surface, split by slice so concurrent stories extend the surface cleanly:

- [search.md](search.md) — `kb search --mode auto|lexical|semantic|hybrid`, `kb prepare`, bounded sync, ring isolation, forgotten-page vector removal, and `kb_search` MCP parity (story `74993a0941c9`).
