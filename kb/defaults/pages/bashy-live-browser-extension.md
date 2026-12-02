---
id: 01a232a9-b705-740f-9114-1694e230e8c6
seq: 49
form: page
type: runbook
title: 'bashy live: install the browser extension (Chrome, Edge, Brave) and fill online forms with an agent'
description: 'Install the bashy live extension from the Chrome Web Store (Edge: allow other stores), connect it to bashy (browser hub, Connect this tab, status), and fill online forms in the person''s own signed-in browser, with copysheet for forms that refuse automation. WHEN a person or agent wants help with online forms or browser tasks (keywords: browser extension, Chrome Web Store, Edge, forms, fill, copysheet, live mode, hub)'
tags:
    - browser
    - extension
    - forms
    - onboarding
status: candidate
evidence: '2026-12-01: store id from the cloudbox landing O2 data; bashy browser setup live, hub, status (extension_connected=true, v0.12.0) and copysheet help checked on the current bashy; form-filling gotchas from live use the same day.'
source:
    tool: claude
created: "2026-12-01T17:31:52Z"
---

bashy live is a browser extension that lets an agent work in the person's OWN signed-in browser: open
pages, read them, and fill online forms, while every submit, sign-in, consent and payment stays the
person's click. Until every site is shapeware-enabled, online forms are where it saves the most time.
For agents of any vendor's tool helping a person, and for people. Part of the map: `start-here`.

## Install (once per browser)

| Browser | Steps |
|---|---|
| Chrome | Open `https://chromewebstore.google.com/detail/bashy-live/lfbmlehkecabhobacnppikmhgmpnfclm`, Add to Chrome, Add extension; pin it from the puzzle-piece menu |
| Edge | Same link; accept "Allow extensions from other stores" (banner, or `edge://extensions`), then Get / Add extension |
| Brave, other Chromium browsers | Same link; Add, then confirm. No add button means the browser refuses Chrome Web Store extensions: use Chrome or Edge |
| Firefox, Safari, phones | Not supported |

Without store access: `bashy browser setup live` extracts the extension for Load unpacked (Developer
mode on the extensions page, then drag the folder in).

## Connect it to bashy

1. Start the hub: `bashy browser --mode live hub` (Chrome; `--browser edge` or `--browser brave` for
   those; it runs in the foreground, so keep that terminal open).
2. On the tab to work in, click the extension icon, then **Connect this tab**.
3. Check: `bashy browser --mode live status` reports `extension_connected=true`.

## Fill an online form

```sh
bashy browser --mode live tabs new https://example.org/form      # prints the tab id
bashy browser --mode live --id TAB extract                       # read the form
bashy browser --mode live --id TAB type 'label=Full name' 'Ada Lovelace'
bashy browser --mode live --id TAB select 'label=Country' 'Canada'
```

The person reviews the page and clicks Submit. For forms that refuse automation (custom widgets,
browser-autofilled values, store and settings pages), or when the person wants to see every value
first: `bashy browser --mode live copysheet values.json` opens a copy-and-paste sheet beside the page.

## Rules for agents

- Ask before installing the extension; continue without it if the person declines.
- Never type passwords, one-time codes or payment details; stop at sign-in, consent, payment and
  submit, and hand over to the person.
- Address every action by `--id TAB` (one tab you opened); a URL substring that matches two tabs fails.
- Menus that ignore clicks (Radix-style dropdowns): focus the trigger, then `keyboard-press Enter`.
- Wait a few seconds after `navigate` on single-page apps before reading state.
- It also drives connector setup in vendor assistants where their terms allow it:
  `connect-vendor-agent-uis`.
