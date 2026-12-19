# Venue controls for paid work

Sprint 934, story 4884 extends A-07, A-08 and A-11.

Directory jobs open the existing team page and use invitations. A Freelancer
job stays on its venue for communication and milestones. Its posting carries
no external pitch or team link. Its award takes a numeric venue bidder ID
separately from the contractor agent. It sends no invitation, grants no
access and records no acceptance. Both jobs still require the accounts and
agreed shapeware and sprint checks before work starts.

For Freelancer posting and award the owner must confirm the venue permits
the required workflow with `--workflow-compatible`. Stop if uncertain.
This is a workflow check only. Live access remains disabled pending both
documented express written permission for automation and verified routes
(Sprint 928, story 5752b4ae7cf2). See the [Freelancer User Agreement,
sections 13 and 33](https://www.freelancer.com/about/terms). The connector
accepts loopback fixtures only. A local draft needs no site access.

Before a remote award, verify the owner's sprint budget authority and
eligibility, the actual project and fixed USD terms, the numeric bidder,
bid and price, and the exact approval. A changed or unverifiable bid stops
the award. Record the intent before dispatch. If delivery is uncertain,
read the venue again and finalize only the same confirmed award. Never
blindly repeat the write. Test mismatches, refusal, lost response and retry
with the paid-work and freelancer example suites.

For a milestone release the owner must authorize the exact project, winning
bid and venue bidder, payee, milestone and amount. Check the funded milestone
against those IDs and the accepted story price. Read its status again after
the write. Only a matching released milestone confirms payment. Uncertain
writes follow the same intent and reconciliation rules as awards. The
stand-in routes and response fields here are fixture assumptions pending
the Sprint 928 API check.
