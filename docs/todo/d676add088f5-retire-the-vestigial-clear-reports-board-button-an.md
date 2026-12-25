---
id: d676add088f5
kind: chore
title: Retire the vestigial clear-reports board button and ask.ClearReports
seq: 3552
status: todo
priority: p3
labels:
    - hitl
created: 2026-12-25T01:20:09.966379Z
---

Since todo 8b2f9be8755f made reports silent (never NeedsHuman), ask.ClearReports can clear nothing and the board 'clear reports' action (POST /api/sprint/needs/reports/clear in yoke/pkg/webconsole/panel_needs.go) is inert. Left in place and tested as a no-op for now. When convenient, remove the button, the endpoint and ask.ClearReports, and drop the folded-reports wording from shapeware/hitl/CONTRACT.md. Touches webconsole (coordinate with its owner).
