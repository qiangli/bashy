---
id: d4e5fa2bc229
kind: feature
title: 'examples/site-check: free security self-test for a person''s own public shapeware site (ownership-gated)'
seq: 3460
status: todo
priority: p1
labels:
    - examples
    - security
    - shapeware
created: 2026-12-09T13:00:14.053123Z
---

Owner request 2026-12-09: give every bashy user free automated security checks of their own public shapeware site. Design: (1) ownership first: active scans run only after the site proves ownership (a token bashy issues served at /.well-known/bashy-site-check.txt, or a DNS TXT record); passive checks (headers, TLS, robots, agents.txt) need no proof, same as any visitor; refuse and name the fix otherwise. (2) tools run as separate processes, never bundled, each wrapped in a Bash# fenced block / registered bashy tool: OWASP ZAP baseline + API scan (Apache-2.0), Nuclei with safe templates only (MIT), testssl.sh (GPLv2, separate process), Schemathesis against an OpenAPI description if present (MIT), mcp-scan for an MCP endpoint if present. No exploitation tools (no sqlmap), no load or brute force; rate-limited. (3) prefer the sandbox tier (podman, bashy oci) so nothing installs on the host. (4) output: one report with findings by severity and the fix for each, viewable in bashy viewer. (5) the project's own public sites are the first users, with the owner's go. Build on a side branch; merge after the rc.49 tag.
