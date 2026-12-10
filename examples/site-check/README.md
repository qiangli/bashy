# site-check

Review the public HTTP and TLS configuration of a site. The example uses a
standalone Go module and a Bash# adapter. Register it from a stable checkout:

```sh
bash examples/site-check/register.sh
bashy site-check --help
```

Use an HTTPS origin. For local testing, HTTP is also accepted with a loopback
IP. The passive check makes three sequential GET requests to the origin,
`/robots.txt`, and `/agents.txt`, with one second between requests and a
10-second timeout per request. It follows no redirects. The root response
supplies the headers and the TLS connection supplies the negotiated protocol
and certificate expiry.

```sh
bashy site-check passive https://example.org
bashy site-check report REPORT_ID
bashy site-check report REPORT_ID > report.md
bashy viewer add site-check --title "Site checks"
bashy viewer append site-check --title "Passive checks" -f report.md
bashy viewer open site-check
```

To prove control of an origin, run `bashy site-check token SITE` and serve the
printed token as plain text at `/.well-known/bashy-site-check.txt` on that
origin. Send HTTP 200 directly from the proof URL. Then run
`bashy site-check verify SITE`. Issuing a new challenge replaces the local
challenge for that origin. Remove the published token when finished.

## For agents

- `passive SITE` prints the saved report ID. `report ID` prints Markdown
  grouped by severity with remediation steps.
- `verify SITE` checks the live proof. `scan SITE` uses the same live gate
  and then exits with guidance to run the passive check. Active scanner
  integrations are unavailable.
- State lives in `${BASHY_HOME:-$HOME/.bashy}/site-check`. Set
  `BASHY_SITE_CHECK_DIR` to choose a private writable directory.
- Run the local fixture suite with `cd examples/site-check && GOWORK=off go test ./...`.
