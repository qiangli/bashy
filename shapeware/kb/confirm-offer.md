---
name: kb-confirm-offer
description: Contract for offering once at the end of a story to confirm kb pages that were opened and helped, from reads.jsonl.
status: draft
---

# kb end-of-story confirmation offer (story c6bc7a418b40, part 2)

At the end of a completed story (`todo done`, `todo status <id> done`, or
`sprint accept`), kb pages that were opened and helped during the story
(recorded in `reads.jsonl`) are offered once for person confirmation.

## Rules

1. **Source and eligibility (`reads.jsonl`).**
   - Candidates come only from `reads.jsonl` opens (`op: "open"`) within the
     story's lifetime (at or after story creation, or explicitly tagged with
     the story ID) across the story's repo store (`<repo>/docs/kb`) and the
     host store (`~/.bashy/kb`).
   - Unopened pages are never offered.
   - Pages opened before the story started are never offered for this story.
   - Pages explicitly marked `helped: false` in `reads.jsonl` are never offered.
   - Approval-rule pages (`type: rule` or `rule_key`), superseded pages,
     forgotten pages, missing pages, and pages already confirmed by a person
     (`kb.Confirmed(p) == true`) are never offered.
   - Closing a story without success (such as `todo status <id> wontfix`) does
     not offer confirmation.

2. **Offered once.**
   - Multiple opens of the same page during a story collapse into one entry in
     one end-of-story offer.
   - Offering appends an `op: "offer"` record (carrying `slug`, `story`, and
     the page's current text digest) to `reads.jsonl`. `UseHistory` and
     `ObservedFrom` ignore `op: "offer"` records so activation ranking is
     unaffected.
   - The same story never offers the same page twice, and an unchanged page
     already offered once is not offered again on later stories until its text
     changes and it is opened again.

3. **Nothing is confirmed by itself.**
   - Ending a story never confirms or validates a page automatically.
   - Without a person at an interactive terminal (non-interactive runs, piped
     input, `--json`, or when `PersonCheck` fails), the offer lists each
     candidate and the exact `bashy kb confirm` command to run, writes no
     confirmation, and does not wait for input.
   - With a person at an interactive terminal, the offer waits for the answer.
     The default answer is No (empty line, `n`, `no`, EOF, or unrecognized
     input confirms nothing); only an explicit `y`/`yes`/`all` or explicit slug
     selection confirms the chosen page(s).
   - The confirmation counts for the text that was shown.

4. **Only a person's confirmation counts as a person's.**
   - Confirmation always runs through `kb.PersonCheck` (the `pkg/ask`
     `provePerson` check) and writes `status: validated` and
     `evidence: person sha256:<hex>` via the store's `"confirm"` write path.
   - When `PersonCheck` fails (an agent or non-person process closing a story),
     no interactive confirmation is accepted and no person confirmation is ever
     written — even if `"y"` is supplied on stdin. The offer names the pages
     and notes that only a person can confirm them.

## Assertions

Binding Go contract cases live beside the code in
`yoke/pkg/kb/confirm_offer_contract_test.go` (package `kb_test`) and in
story-end CLI tests in `yoke/pkg/todo/kb_confirm_offer_test.go` and
`yoke/pkg/weave/sprint_kb_confirm_test.go`:

- **C-01 (opened and helped selection):** Only live, unconfirmed, non-rule pages
  opened during the story and not marked `helped: false` are offered; unopened,
  pre-story, already-confirmed, superseded, forgotten, and approval-rule pages
  are excluded.
- **C-02 (offered once & activation untouched):** Multiple opens collapse to
  one offer; re-offering for the same story or a later story with unchanged
  page text does not re-offer; updating the page text and opening it again
  allows one fresh offer; `UseHistory` counts only `op: "open"`.
- **C-03 (nothing confirmed by itself):** Non-interactive runs and interactive
  No/empty/EOF answers leave every page candidate/unconfirmed on disk.
- **C-04 (person-only confirmation):** Under a proven person answering yes, the
  chosen page becomes `status: validated` with `Confirmed(p) == true`; under a
  non-person (`BASHY_ASK_PERSON_PROOF=none`), answering yes confirms nothing
  and writes no `person ` evidence.
- **C-05 (story-end CLI wiring):** `todo done`, `todo status <id> done`, and
  `sprint accept` offer once at story end (and `todo status <id> wontfix` does
  not).
