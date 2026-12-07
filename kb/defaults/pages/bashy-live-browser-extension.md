---
id: 01a232a9-b705-740f-9114-1694e230e8c6
seq: 49
form: page
type: runbook
title: 'bashy live: install the browser extension (Chrome, Edge, Brave) and fill online forms with an agent'
description: 'Install the bashy live extension from the Chrome Web Store (Edge: allow other stores), connect it to bashy (one hub for every browser and profile, --browser/--profile, hub status), and fill online forms in the person''s own signed-in browser, with copysheet for forms that refuse automation. WHEN a person or agent wants help with online forms or browser tasks (keywords: browser extension, Chrome Web Store, Edge, forms, fill, copysheet, live mode, hub, profile, several browsers)'
tags:
    - browser
    - extension
    - forms
    - onboarding
status: candidate
evidence: '2026-12-01: store id from the cloudbox landing O2 data; bashy browser setup live, hub, status (extension_connected=true, v0.12.0) and copysheet help checked on the current bashy; form-filling gotchas from live use the same day. 2026-12-06: one hub for every browser and profile, --browser/--profile and hub status checked live with Chrome (two profiles) and Edge, extension 0.15.1.'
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

One hub on this computer (`127.0.0.1:58082`) reaches every browser and every browser profile that has
the extension. bashy's services keep it running; with no service, start it with
`bashy browser --mode live hub` (foreground: keep that terminal open).

1. See what is connected: `bashy browser hub status`. It lists each profile with the flags that reach it:
   `chrome profile 1`, `chrome profile 2`, `edge profile 1` and so on.
2. Extension 0.15.0 or newer connects by itself when it is installed, in every profile that has it;
   nothing is clicked. The popup shows the profile's number and has Disconnect to turn it off.
3. Extension older than 0.15.0 (the Chrome Web Store copy until it is updated; the popup shows the
   version): click the extension icon on the tab to work in, then **Connect this tab**. It serves one
   profile per browser at a time.
4. Check one profile: `bashy browser --mode live --browser edge status` reports
   `extension_connected=true`.

## Name the browser and the profile

```sh
bashy browser --mode live tabs                               # no name: one profile, marked in `hub status`
bashy browser --mode live --browser edge tabs                # Edge, its first profile
bashy browser --mode live --browser chrome --profile 2 tabs  # Chrome's second profile
```

`--browser` is `brave`, `chrome` or `edge`; `--profile` is the number `hub status` shows (default 1).
A browser's profiles are numbered in the order they first connected and keep their numbers. When
several profiles are connected, a call with no name still runs and says on stderr which profile it
reached: put both flags on every call once you know which profile the person means, and ask them when
you do not. A profile that never connected is an error that lists the ones the hub knows.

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
- With more than one profile connected, name `--browser` and `--profile` on every call; tab ids belong
  to one profile.
- Address every action by `--id TAB` (one tab you opened); a URL substring that matches two tabs fails.
- Menus that ignore clicks (Radix-style dropdowns): focus the trigger, then `keyboard-press Enter`.
- Wait a few seconds after `navigate` on single-page apps before reading state.
- It also drives connector setup in vendor assistants where their terms allow it:
  `connect-vendor-agent-uis`.
