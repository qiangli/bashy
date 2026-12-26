# Shopify Shell and dhnt bashy, side by side

Date: 2026-12-23. Written by the dhnt bashy project, so read it as a comparison
from one side. Shell was read about, and the package of its Mac app (0.5.7) was
inspected, but it was not run: "none found" means it was not in the sources
below. Shell launched on 2026-12-21 and both products will change.

Both start from the same idea: you say what you want in plain words, and the
software takes your shape. They differ in what they stand on. Shell shapes a
business on Shopify's platform. bashy shapes registered apps and tools on
machines you own.

| | Shopify Shell (Shopify Labs, experimental) | dhnt bashy (public beta) |
|---|---|---|
| **Idea** | Agents build custom software for a business | Software shaping: ask for a change to a running tool, get your own checked, reversible version |
| **For** | Shopify merchants | Anyone, starting with one person and one computer |
| **Agent** | Sidekick and agents you create in Shell; choice of model: none found | The agent you already use (Claude Code, Codex, OpenCode), or Genie on your own models |
| **What you can change** | The store's website, custom apps, the Products, Orders and Customers pages, scheduled routines | Registered web apps, command-line tools and services, and bashy itself |
| **Who sees a change** | A draft first, then live when applied; a separate version per person: none found | Per person for web apps, per host for command-line tools and services; others keep theirs until you promote it |
| **What gates a change** | You review the draft (the default); automated checks: none found | The app's declared checks must pass, then you approve; approval runs them again |
| **Undo** | Discard a draft; going back after a change is live: none found | Undo, or restore any revision |
| **Connecting other tools** | Yes; custom remote MCP servers are reported by a third party | MCP in both directions, registered commands, and assistants through the dhnt gateway |
| **Permissions** | Each person's Shopify permissions; banking and payment verification stay with the owner | Anonymous, account, member, owner, plus circles and groups; edit, shape and approve set per app |
| **Hosting and data** | Shopify; shared with the Shopify admin | Your own machines; a satellite server in your own cloud account is optional |
| **Selling and getting paid** | Shopify checkout and payouts, built in | No payment processor; the storefront starter takes pickup orders and bookings |
| **Getting started** | Sign in with a Shopify account | Install bashy, register an app, connect an agent |
| **Where it runs** | The Mac app is an Electron client for Shell's web app; no agent or model code was found in it, so the agents appear to run on Shopify's servers | Agents, checks and apps run on your machines |
| **Shell (command line)** | None found for the person or the agent; the Mac app calls the system's `/bin/sh` only to install its own updates | Its own: Bash 5.3 and POSIX tools in one Go binary, for people and agents |
| **Local files** | The Mac app has list, read, write and delete for a folder, for Sidekick's file tools | Your files, with your user's access or confined to a container |
| **Source** | None found: no public repository or licence | Open source |
| **Platforms** | Mac app and web; mobile announced for January; English | Linux, macOS, Windows |
| **Price** | Included with every Shopify plan | Free software; dhnt signup is free, and you pay your cloud provider for a satellite |

**Which one?** To sell online, Shell is the shorter path: live store data,
checkout and payouts are already there. To shape other tools, keep them on your
own machines and choose your own agent, use bashy.

## Sources

- <https://www.shopify.com/news/introducing-shell>
- <https://shell.app/>
- Shell's Mac app package, 0.5.7, from shell.app (inspected 2026-12-23, not run)
- <https://www.prodofoto.com/blog/shopify-shell-vs-sidekick> (third party, for
  custom MCP servers; its author sells one)
- dhnt bashy: <https://dhnt.io>, <https://github.com/qiangli/bashy>,
  [software shaping](software-shaping.md),
  [storefront starter](https://github.com/dhnt/examples/blob/main/storefront/README.md)
