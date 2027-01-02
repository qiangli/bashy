# Site rules contract: may I fill this form, or does the person paste it?

    bashy apps may-fill URL [--json]
    bashy apps save-rule URL --route fill|sheet|api --sentence TEXT --link URL [--date YYYY-MM-DD] [--mine]

The answer is `fill`, `sheet` or `api`, with the reason in one sentence, the
rule's link, the day it was read and `next_command`. Neither command reads a
website or opens a browser, and no command of ours presses Submit or Publish.

| ID | Promise | Go test |
|----|---------|---------|
| S1 | The shipped records answer from `starters.yaml`; strict rules cover subdomains | TestSiteShipped |
| S7 | A shipped record may name the site's official tool, which is then the next command; a learned record cannot | TestSiteShipped |
| S8 | A `sheet` answer names `bashy browser copysheet` when the live hub is connected or the posting example is absent, else `posting open` | TestSiteShipped |
| S2 | Only the real host name matches: a look-alike, a part of a name, userinfo or a subdomain never gets `fill` | TestSiteLookalike |
| S3 | A first visit is `sheet` with the steps to find out; once saved, a second agent reads it from a private (0600) file | TestSiteLearn |
| S4 | A record older than 90 days is `sheet` until renewed | TestSiteOld |
| S5 | `fill` is saved only with a sentence and a link on the same site | TestSiteEvidence |
| S6 | Agents that disagree give `sheet` and both are shown; the stricter of learned and shipped wins; the person's own choice wins over both | TestSiteOrder |

`--mine` asks the person to type the host at a terminal. `bashy browser type`
and `select` ask `may-fill` first; that promise is yoke's.
