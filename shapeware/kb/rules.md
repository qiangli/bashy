---
name: kb-rules
description: Contract for keeping approval-rule pages out of kb knowledge surfaces while keeping kb show and rule readers working.
status: draft
---

# kb approval rules (story c6bc7a418b40, part 1)

Approval rules created by `bashy approve` live as markdown files in a kb store
carrying `type: rule` and/or `rule_key`. They are policy decisions, not general
knowledge pages.

## Rules

1. **Approval-rule predicate.**
   - A page is an approval rule when `type` is `rule` (case-insensitive) or
     `rule_key` is non-empty.

2. **Hidden from knowledge surfaces.**
   - `kb search` (all modes: `auto`, `lexical`, `semantic`, `hybrid`, `--all`,
     `--why`, `--json`, and the `kb_search` MCP tool) never returns approval-rule
     pages and never includes them in BM25 statistics, `Diagnose` totals or
     vocabulary, or vector embeddings (`kb prepare` / `SyncKBVectors`).
   - `kb list` (text and `--json`) and `index.md` (`Store.RebuildIndex`) omit
     approval-rule pages.
   - `kb doctor` (text and `--json`) keeps approval-rule pages known as link
     targets so a kb page or a todo linking to an existing approval rule gets
     no "dangling link" warning, while omitting the rule pages' own report
     lines (never reported as orphans, missing descriptions, missing form/id,
     duplicate seq, dangling links, or near-duplicates).
   - Agent context (`kb context`, `kb recall`, `kb ask`, `recall.Preamble`,
     multi-hop graph walks, and weave `KB.md` injection/diagnosis) excludes
     approval-rule pages before ranking.
   - Duplicate reconciliation (`NearDuplicate` on `kb add` / `kb note add`)
     ignores approval-rule pages.

3. **`kb show NAME` still shows them and says what they are.**
   - `kb show <slug>` (and `kb show kb:<slug>`, `#seq`, `uuid`) still resolves
     and displays an approval-rule page.
   - In text mode, stdout stays the page bytes (preserving `kb show x > x.md`),
     and stderr prints a line identifying it as an approval rule (including its
     `rule_key` when set) and noting that it is hidden from search, list, doctor
     and context.
   - In `--json` mode, `outcome` is `"found"`, `content` holds the page, and
     additive fields `approval_rule: true`, `rule_key` (when set), and `note`
     identify it as an approval rule. Non-rule pages omit these fields.
   - Showing an approval-rule page does not append an open to `reads.jsonl`.

4. **Rule readers keep working; nothing is deleted.**
   - Existing approval-rule files stay on disk untouched.
   - `Store.Load`, `Store.LoadByHandle`, `Store.List`, `kb.FindRule`,
     `kb.UpdateRule`, and `pkg/ask` approval precedent and learning continue to
     read and update them unchanged.

## Assertions

Binding Go contract cases live beside the code in
`yoke/pkg/kb/rules_contract_test.go` (package `kb_test`):

- **R-01 (search & MCP):** Approval-rule pages (both `type: rule` and `rule_key`
  variants) do not appear in `kb search` (`lexical`, `auto`, `semantic`,
  `hybrid`, `--all`, `--why`, `--json`), `kb prepare`, or MCP `kb_search`, and do
  not inflate `Diagnose` counts.
- **R-02 (list & index):** Approval-rule pages do not appear in `kb list`,
  `kb list --json`, or generated `index.md`.
- **R-03 (doctor & reconcile):** Approval-rule pages stay known as link targets
  in `kb doctor` (so kb pages and todos linking to an existing rule get no
  dangling-link warning), while the rule pages' own report lines stay out of
  `kb doctor` (text and `--json`) and approval rules do not block `kb add` as
  near-duplicates.
- **R-04 (agent context & recall):** Approval-rule pages do not appear in
  `recall.Context`, `recall.Recall`, `recall.Preamble`, or multi-hop expansion.
- **R-05 (kb show):** `kb show <slug>` and `kb show kb:<slug>` (text and
  `--json`) still return the page, say what it is on stderr / in JSON, and do
  not record a `reads.jsonl` open.
- **R-06 (rule readers & non-deletion):** `kb.FindRule`, `kb.UpdateRule`, and
  `Store.Load` continue reading and updating approval rules, and no rule file is
  deleted.
