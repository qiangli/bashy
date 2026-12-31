---
name: kb
description: Contract for kb search by words and meaning, one-time model preparation, bounded sync, ring isolation, forgotten-page vector removal, and the kb_search MCP tool.
status: draft
---

# kb: search by meaning contract

## Rules

1. **Modes (`--mode auto|lexical|semantic|hybrid`).**
   - `auto` is the default: joins word (BM25) and meaning (cosine vector) ranking via weighted reciprocal rank fusion when the prepared local model and vectors are ready; otherwise answers with words only, sets `fallback: true`, and emits one line naming `bashy kb prepare`.
   - `lexical` ranks words only and never loads a model, touches the vector store, or makes a network call.
   - `semantic` and `hybrid` require a ready local model and vectors; when absent or broken they return an explicit error rather than silently substituting words only.
   - Any mode outside `auto|lexical|semantic|hybrid` is refused.
   - Nonsense or off-topic queries below the minimum cosine closeness (and below lexical coverage when semantic abstains) return no pages.

2. **One-time preparation and model integrity (`bashy kb prepare`).**
   - `bashy kb prepare` downloads the pinned model (`BAAI/bge-small-en-v1.5`, MIT, pinned revision) once into `$BASHY_HOME/models/`, checks each file's SHA-256 before use, prints size and licence, initializes `$BASHY_HOME/index/documents.db` if needed, and indexes visible kb pages into the shared `kb` vector collection.
   - `kb search` never downloads a model.
   - A missing or SHA-256-mismatched model file causes `auto` mode to serve words only with the one-line notice naming `bashy kb prepare`, and causes explicit `semantic`/`hybrid` modes to fail clearly.

3. **Bounded sync and non-blocking search.**
   - `kb search` may incrementally sync changed, added, or removed pages into the `kb` vector collection only within a ~2-second budget and a short lock wait.
   - If the budget expires or another process holds the index lock, `kb search` never fails and never stalls: it answers with the vectors already present and reports how many pages are not up to date.

4. **Ring isolation and lifecycle (changed, superseded, deleted, forgotten).**
   - Private stores (agent ring, host store) and repo stores share `$BASHY_HOME/index/documents.db` (`kb` collection), keyed by store identity. No search result in one ring or principal may ever cross into another ring or principal.
   - A changed page's vectors are updated and excess tail chunks trimmed; a deleted page is never returned and its vectors are removed on sync.
   - A superseded page stays on disk (`status: superseded`) and is excluded from search unless `--all` is passed.
   - A forgotten page (`kb forget --reason ...`) is hidden from search (`--all` included) and its vectors are physically removed from the `kb` collection in `documents.db`.

5. **CLI and MCP parity (`kb_search`).**
   - The `kb_search` MCP tool exposes the same parameters (including `mode`) and structured JSON result (`pages`, `mode`, `fallback`, `notice`, `report`) as `bashy kb search --json`.
   - Verified by a real MCP `CallTool` request over an MCP transport.

## Assertions

- **A-01 (missing/broken model fallback):** With no model or a corrupted (SHA-256 mismatch) model file, `kb search --mode auto --json` succeeds with `mode: "lexical"`, `fallback: true`, a one-line `notice` naming `bashy kb prepare`, and zero network fetches. Explicit `--mode semantic` and `--mode hybrid` fail.
- **A-02 (bounded sync & lock contention):** When syncing exceeds the ~2s budget or another process holds `state.lock`, `kb search --mode auto` returns results promptly without error and reports the count of out-of-date pages.
- **A-03 (ring isolation):** Host, repo, and agent rings indexed into the same `$BASHY_HOME/index/documents.db` never leak results across rings or across agent principals.
- **A-04 (forgotten vector deletion):** Forgetting a previously indexed page removes it from search results and deletes every vector entry (`<store>:<slug>~*`) for that page from `documents.db`.
- **A-05 (changed, deleted, superseded):** Updating a page re-embeds it and trims excess chunks; deleting a page removes it from results; superseding hides it unless `--all`.
- **A-06 (real MCP call):** Calling `kb_search` through a real MCP client/server session with `mode` returns the same structured JSON envelope as `kb search --json`.
