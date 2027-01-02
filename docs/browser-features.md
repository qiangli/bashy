# What Bashy can do in your own browser

Bashy works inside the browser you already use, so your assistant sees the tab you see while you stay in charge.

## Setup for Chrome and Edge

1. Run `bashy browser setup` to get the **bashy live** extension (in Chrome, the store page opens right away).
2. Click **Add to Chrome** — in **Edge**, turn on extensions from other stores first, then add it.
3. Keep `bashy browser hub` running; the extension connects by itself, and `bashy browser hub pause` turns access off anytime.

<small>For agents: `bashy browser setup live` · `bashy browser hub` · `bashy browser --mode live --json status`</small>

## Features

### Fill a form

Bashy types into ordinary boxes and picks menu or radio choices in your open tab, asks you directly when a field is sensitive; your assistant is told to stop before Submit.

Ask your assistant: "Fill out the contact form on example.com with my project details and stop so I can check it."

<small>For agents: `bashy browser --mode live --url example.com type '#subject' 'Sample project'` · `bashy browser --mode live --url example.com select '#topic' 'Support'`</small>

### Page and sheet side by side

When you want to check every answer before pasting — or when a page blocks typing — Bashy opens a private copy-and-paste sheet right beside the form in your browser.

Ask your assistant: "Open a copy sheet beside the form on example.com so I can paste each answer myself."

<small>For agents: `bashy browser --json copysheet form.json`</small>

### Read pages that need your sign-in or load their content later

Bashy reads the finished page in your open tab, which works on signed-in pages and pages that load their text after opening — unlike a plain web fetch, which lacks your sign-in and never runs the page.

Ask your assistant: "Read the dashboard page I am signed in to on example.com and summarize the latest numbers."

<small>For agents: `bashy browser --mode live --active text` · `bashy browser --mode live --url example.com extract --json`</small>

### Side by side for posting

For sites that forbid assistants, Bashy opens the site and your private posting sheet in two windows (placed side by side in Chrome where supported) without touching the site.

Ask your assistant: "Open https://example.com/post/42 and a comment sheet side by side so I can paste my reply."

<small>For agents: `bashy posting open recipes/comment.json comment draft.json ./out --json`</small>

### Copied fields marked

Each copied field keeps a green check mark, the top of the sheet counts copied and required fields left, and Copy again always works.

Ask your assistant: "Make a copy sheet for example.com and mark the required fields so I do not miss one."

<small>For agents: `bashy browser --json copysheet form.json`</small>

### Check what a website allows

Before your assistant types into a website or picks a choice there, Bashy asks what the site allows. It fills only a site whose rules it knows and which allow it; a site that forbids it, or whose rules are unknown, gets the copy sheet or its official tool instead.

Ask your assistant: "Check whether example.com lets you fill its form or needs a copy sheet."

<small>For agents: `bashy apps may-fill https://example.com --json` · `bashy apps save-rule https://example.com --route fill|sheet|api --sentence TEXT --link URL`</small>

### Passwords and keys on the sheet

Passwords, codes, and keys stay masked on your local sheet so you can copy them or let Bashy fill that same site by name without your assistant seeing them.

Ask your assistant: "Open a sheet beside example.com with a spot for my password and one-time code."

<small>For agents: `bashy browser --json copysheet login-sheet.json` · `bashy browser --mode live --url example.com type --from-sheet example-login '#password'`</small>

### A view beside the page

Your assistant opens a clean summary, translation, or note page right beside your tab, using split view in Chrome or the next tab over.

Ask your assistant: "Put a short summary and key numbers beside this page on example.com."

<small>For agents: `bashy browser --json beside summary.html`</small>

### Pictures of a whole page

Bashy saves a picture of the tab it is working on, stitching the full page and any inner scrolling panels before returning you to where you were.

Ask your assistant: "Save a full-page picture of my open example.com tab, including the scrolling table."

<small>For agents: `bashy browser --mode live --url example.com screenshot --full-page --output page.png`</small>

### Tabs

Your assistant can list your tabs, open a new page, close a tab, or switch to one by its title or web address without guessing between matches.

Ask your assistant: "Find my open example.com tab and switch to it."

<small>For agents: `bashy browser --mode live --json tabs list` · `bashy browser --mode live tabs switch --url example.com`</small>

### Shape

Click Shape in the extension popup to send your current tab and a note to your assistant, or pick who shapes it and approve the result.

Ask your assistant: "Check the example.com tab and note I just sent you with Shape."

<small>For agents: `bashy inbox` · `bashy browser --mode live --id 4711 text` · `bashy meet shape list`</small>

### Several profiles and browsers

One local hub connects Chrome, Edge, and Brave across several profiles at once, numbering each profile so you can keep work and personal tabs separate.

Ask your assistant: "Read the example.com tab in Edge profile 2, not my Chrome window."

<small>For agents: `bashy browser hub status` · `bashy browser --mode live --browser edge --profile 2 --url example.com text`</small>

### Testing your own website

Your assistant can test a website you are building in a separate clean browser — clicking buttons, seeing what changed, and saving pictures — without touching your personal tabs.

Ask your assistant: "Open https://example.com in a clean test browser, click Sign up, and tell me what changed."

<small>For agents: `bashy browser --mode probe navigate https://example.com` · `bashy browser --mode probe --json click --text 'Sign up'` · `bashy browser --mode probe stop`</small>

## Where you stay in charge

- **You press the final button.** Your assistant is told to stop before Submit or Publish. You press the final button.
- **Protected secrets stay with you.** Bashy refuses to type into password, username, one-time-code, card, bank and tax-number fields, and refuses card, bank and tax numbers and saved secrets as values; you enter them yourself or from the sheet, where they stay masked, and your assistant gets only the outcome.
- **No filling where a site forbids it.** Before typing or choosing on a website, Bashy asks `bashy apps may-fill`. A site whose known rules forbid it, or whose rules are unknown, is not filled: you get the copy sheet or its official tool instead. Reading a page is not part of this check.

<small>Full command reference for agents: `bashy browser --help` and `bashy browser <subcommand> --help`.</small>
