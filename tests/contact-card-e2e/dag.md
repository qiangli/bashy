---
name: contact-card-e2e
description: Run the isolated contact card and sphere chat gate.
type: dag
default: test-contact-card-e2e
---

## Tasks

### test-contact-card-e2e
Run the two-owner contact card and sphere chat scenario on the Linux Podman
gate. Requires the local inputs in tests/contact-card-e2e/README.md.
Effects: exec, net, read, write

```bash
set -eu
: "${CONTACT_CARD_IMAGE:?set a preloaded test image}"
: "${CONTACT_CARD_EVIDENCE:?set a new evidence JSON path}"
command python3 tests/contact-card-e2e/run.py \
  --image "$CONTACT_CARD_IMAGE" --evidence "$CONTACT_CARD_EVIDENCE" \
  --seconds "${CONTACT_CARD_SECONDS:-270}" --wait "${CONTACT_CARD_WAIT:-100}"
```
