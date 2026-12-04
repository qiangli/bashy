# Shape a niwota profile page

Use a paired owner host that runs the profile-page build of Bashy. Create
the card with `bashy profile card set --circle CIRCLE FIELD=VALUE`. Then
register the same template for each card you want to shape.

```bash
bashy --bashsharp profile-page.bsh profile-retail repair-retail "$owner_principal"
```

Use the canonical authenticated shaping principal for `owner_principal`.
For an owner who uses both a vendor assistant and a paired console, set
`NIWOTA_OWNER_SESSION_PRINCIPAL` to that owner's authenticated `os:` or
`device:` console principal before registering. Both reach the same version
line. Register the matching Outpost app with signed SSO and the local
console panel as its upstream base path. Use an Outpost build with the
profile variant read support.

```bash
outpost apps add profile-retail --url "$local_console/profile-retail" \
  --require-login --trust-cloud-identity --profile-variants
```

The serving hub calls the two variant paths with its serving stamp. Outpost
vouches for the stamped tunnel request to the local console, which checks
the app binding, approved revision and digest.

The registration fixes the profile and card key. The agent sees the selected
card in its wish brief and edits `layout.yaml`. Reorder the contact, link and
embed sections, give them audience-specific headings, choose the spacing,
or emphasize a section. The verifier renders the semantic HTML from the
card, with the palette, chrome, links and revision line fixed in Go.

Use the existing shape operations with the registered app.

```bash
export BASHY_PRINCIPAL="$owner_principal"
app=profile-retail
bashy shape wish "$app" 'Place contact details first under “Retail inquiries”.'
bashy shape show "$app" "$candidate"
bashy shape verify "$app" "$candidate"
bashy shape --console "$console" preview "$app" "$candidate"
bashy shape approve "$app" "$candidate"
bashy shape history "$app"
bashy shape undo "$app"
```

Use the candidate ID returned by the wish. A paired remote console accepts
`--remote "$console" --cookie-file "$session_file"` on the same shape commands.
In a vendor assistant, use the shaping profile's existing tools with the
host and app discovered in `apps_list`. Supply the wish as `shape_wish.request`,
use the candidate ID for `shape_show`, `shape_verify`, `shape_preview` and
`shape_approve`, and settle approval through the existing `approve` tool.
Undo uses the app and a fresh approval.

If the command reports `publication.status: pending`, the hub keeps the
previous selection. Settle any requested T1 write approval as the owner,
then repeat the same approval or undo. A card or reference change can make
that approval stale. Check the candidate against the current card before
asking for fresh approval.

## Repair-products demo

Use distinct synthetic cards and assign a different synthetic member to
each circle. The public card gives the anonymous control.

| Circle | App | Wish |
| --- | --- | --- |
| `repair-retail` | `profile-retail` | For repair retailers, place the existing business contact and links first under “Retail inquiries”. Keep all populated fields and the shared niwota chrome. |
| `nordic-region` | `profile-nordic` | For the Nordic-region audience, group the existing contact methods under “Regional contacts” and place their links immediately below. Keep every value and destination as supplied. |
| `home-repair` | `profile-home-repair` | For home-repair customers, lead with their existing help links under “Get repair help” and place the existing contact methods next. Keep all populated fields, with no added claims or destinations. |

Run `bashy shape wish APP 'WISH'` for each row, then use the workflow above.
The fake-door tests exercised all three circles, the exact preview digest,
a pending write and retry, and undo to a predecessor and to the default.
They also checked that the shaping brief, command output and persisted
records contain no write credential. The hosted viewer and before/after
screenshots require the hosted integration.
