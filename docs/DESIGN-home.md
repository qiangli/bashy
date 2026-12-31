# Installing on the home network too

Sprint 1006 · story b52f72ce2038 · design only, no build here

## The problem

iPhone adds any page to the Home Screen regardless of scheme; Android
installs a real app only from HTTPS. On the home network today's page is
plain HTTP, so Android gets a browser-tab shortcut, not the app this
sprint otherwise ships (story 4585b9b725b4, which covers the remote,
already-HTTPS page).

## The three options on the story

**A. Install at the remote address; jump to the computer directly when
both are on the same network.**
Fails, but not on mixed content: "mixed content" blocking stops an HTTPS
page from loading an insecure *subresource* into itself (a `fetch`, an
`<img>`, a script) — it does not stop a whole-page navigation to a plain
HTTP address, which browsers allow (with a "not secure" warning, nothing
more). What actually fails is scope: navigating to the home address takes
the installed app clean out of its own scope, so the browser opens it as
an ordinary tab — no app window, no manifest, and none of the installed
origin's sign-in state, since a different origin means a different cookie
jar. The person lands on a bare sign-in page in a browser tab, not inside
the app they installed. Making it work would mean either (a) the
installed app secretly round-trips everything through the remote relay
even on the same network — slower, and a privacy/availability
dependency on a remote service for local-only use, which this story is
trying to avoid, not add — or (b) the local computer also serves HTTPS,
which is just option B wearing option A's clothes. On its own, A does not
work.

**B. A real certificate for a name of this computer under our own
domain, as other home servers do.**
This is the established pattern (Plex, Synology, the Tailscale/Caddy/
Cloudflare home-lab stack): issue a publicly-trusted certificate for a
name under a domain we control, backed by a DNS-01 challenge (no inbound
port needed, no exposure), and resolve that name to the LAN address only
from inside the home network (split-horizon DNS) — never a public A/AAAA
record pointing at the house. That sidesteps the story's own two sharpest
pitfalls:
- *A public name that shows a home address*: avoided by split-horizon
  resolution — the name is real and publicly issuable, but nothing
  public ever answers it with the home IP. (A plain public DNS record
  would leak the address to anyone reading it; a certificate request
  itself is also logged publicly by Certificate Transparency, so the
  *name* existing is not hidden — only its address is.)
- *Renewal without a person*: DNS-01 automation (the same ACME account
  that minted it renews it; no person clicks anything, same as any other
  Let's Encrypt-style setup).
- *The key stays on the computer*: the private key is generated and
  used on the computer itself; only the DNS challenge response (not the
  key) needs to reach whatever issues the name.
No self-signed certificate is involved anywhere, so there is nothing for
the person to trust by hand — satisfying the story's hard constraint.

**C. Leave Android at home a shortcut, and say so.**
Already true today, costs nothing, and is honest: a browser-tab shortcut
still opens Brief in Bashy, it is just not a standalone installed window. The
plain page in Phone access can say exactly this where it detects HTTP
(Android only; iOS already gets the full installed experience either
way).

## Recommendation

**Ship C now, build toward B, never build A alone.**

C is not a placeholder — it is the correct behavior for anyone who hasn't
set up B, forever, and needs no new infrastructure: Phone access already
distinguishes iOS/Android instructions (4585b9b725b4), so add one more
branch — Android *and* the page is HTTP: say plainly that this becomes a
browser shortcut here, and that a full install needs either the remote
address or (once it exists) a home address with a real certificate.

B is real work — a naming + DNS-01 + split-horizon-resolution service is
a new capability, not a config flag — and belongs in its own story after
this one, sized and scoped on its own, not folded into this sprint.

A is not worth building in isolation: it fails the browser's own rules
and every workable version of it collapses into B anyway.

## Smallest build in order

1. **Now, in this sprint's spirit of "smallest form":** the Android+HTTP
   branch of the existing Phone access copy (C, worded honestly). No new
   service, no new story needed — the same reasoning that kept
   4585b9b725b4 to a manifest and a button keeps this to one more string.
2. **Next story, after this one, security-reviewed before it starts
   (per the story's own instruction):** a name-and-certificate service
   for "this computer," DNS-01 only, split-horizon resolution only, no
   public record of the home address, automatic renewal, key never
   leaves the computer.
3. **Only after 2 is proven:** teach the installed app (or its service
   worker) to prefer the home address when it resolves and answers, and
   fall back to remote otherwise — now safe, because both addresses are
   HTTPS and same-scheme switching inside one installed app is not a
   mixed-content problem.

## Still open, needs a real phone

Whether switching the active address while the installed app stays open
(network change mid-session, the story's own test case) works cleanly on
both platforms is untested by design here — it needs the real iPhone and
Android check the story asks for, after step 3 exists.
