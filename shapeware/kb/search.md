---
name: kb-search
description: Contract for kb search by words and meaning, one-time local model preparation, bounded sync, ring isolation, forgotten-page vector removal, and the kb_search MCP tool.
status: draft
---

# kb search: search by meaning contract

## Rules

1. **Modes (`--mode auto|lexical|semantic|hybrid`).**
   - `auto` is the default: joins word (BM25) and meaning (cosine vector) ranking via weighted reciprocal rank fusion when the prepared local model and vectors are ready; otherwise answers with words only, sets `fallback: true`, and emits one line naming `bashy kb prepare`.
   - `lexical` ranks words only and never loads a model, touches the vector store, or makes a network call.
   - `semantic` and `hybrid` require a ready local model and vectors; when absent or broken they return an explicit error rather than silently substituting words only.
   - Any mode outside `auto|lexical|semantic|hybrid` is refused.
   - Nonsense or off-topic queries below the minimum cosine closeness (and below lexical coverage when semantic abstains) return no pages.

2. **One-time preparation and model integrity (`bashy kb prepare`).**
   - `bashy kb prepare` downloads the pinned model (`BAAI/bge-small-en-v1.5`, MIT, revision `5c38ec7c405ec4b44b94cc5a9bb96e735b38267a`, 133 MB `model.safetensors` + `vocab.txt` + `config.json`) once over HTTPS into `$BASHY_HOME/models/bge-small-en-v1.5/`, checks size and SHA-256 via atomic temp-file rename before use, prints size and licence, initializes `$BASHY_HOME/index/documents.db` if needed, and indexes visible kb pages into the `kb` vector collection.
   - `kb` records its own model identity (name, revision, SHA-256, dimension) on the `kb` collection, independent of `bashy search index model`. A mismatch means words only with the one-line notice, and `kb prepare` rebuilds.
   - `kb prepare` shows progress and is resumable after interruption.
   - `kb search` never downloads a model. A missing or broken (SHA-256 mismatch) model file causes `auto` mode to serve words only with the one-line notice naming `bashy kb prepare`, and explicit `semantic`/`hybrid` modes to fail clearly.

3. **Bounded sync and non-blocking search.**
   - `Store.Write` does no embedding; pages carrying `rule_key` are never embedded.
   - `kb search` may incrementally bring changed, added, or removed pages up to date only within a ~2-second budget and a short lock wait.
   - If the budget expires or another process holds the lock, `kb search` never fails and never stalls: it answers with the vectors already present and reports how many pages are not up to date.

4. **Ring isolation and lifecycle (changed, superseded, deleted, forgotten).**
   - Private stores (agent ring, host store) and repo stores share `$BASHY_HOME/index/documents.db` (`kb` collection), keyed by resolved absolute path (and principal for agent rings). Vector search filters by store before taking the first `k`; no result crosses from one ring or principal to another.
   - Changed pages are re-embedded and excess tail chunks trimmed; deleted pages are removed on sync and never returned.
   - Superseded pages stay on disk (`status: superseded`) and are excluded unless `--all`.
   - Forgotten pages (`kb forget --reason ...`) are hidden (`--all` included) and their vectors are physically deleted from `documents.db` without loading the model.

5. **CLI and MCP parity (`kb_search`).**
   - The `kb_search` MCP tool exposes the same parameters (including `mode`) and additive structured JSON result (`pages`, `mode`, `fallback`, `notice`, `stale_pages`, `report`) as `bashy kb search --json`.
   - Verified by a real MCP `CallTool` request over an MCP transport.

## Assertions

- **A-01 (missing/broken model fallback):** With no model or a corrupted (SHA-256 mismatch) model file, `kb search --mode auto --json` succeeds with `mode: "lexical"`, `fallback: true`, a one-line `notice` naming `bashy kb prepare`, and zero network fetches. Explicit `--mode semantic` and `--mode hybrid` fail.
- **A-02 (bounded sync & lock contention):** When syncing exceeds the ~2s budget or another process holds the index lock, `kb search --mode auto` returns results promptly without error and reports `stale_pages` (the count of out-of-date pages).
- **A-03 (ring isolation & independent model config):** Host, repo, and agent rings in the same `$BASHY_HOME/index/documents.db` filter by store before top-k and never leak across rings or principals; `bashy search index model X` leaves `kb search` unchanged.
- **A-04 (forgotten vector deletion):** Forgetting a previously indexed page removes it from search results and deletes every vector entry for that page from `documents.db` without needing the model.
- **A-05 (changed, deleted, superseded, rule_key):** Updating a page re-embeds it and trims excess chunks; deleting removes it; superseding hides it unless `--all`; pages with `rule_key` are skipped.
- **A-06 (real MCP call):** Calling `kb_search` through a real MCP client/server session with `mode` returns the same structured JSON envelope as `kb search --json`.
