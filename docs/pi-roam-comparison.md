# Pi Roam and dhnt bashy, side by side

Date: 2026-12-22. Written by the dhnt bashy project, so read it as a comparison
from one side. Pi Roam was read about, not run: "none found" means it was not
in the sources below. Both projects are young and will change.

| | Pi Roam (public alpha) | dhnt bashy (public beta) |
|---|---|---|
| **Idea** | Shared workspace where people and agents build apps | Shared tools, apps and team under any AI assistant |
| **Agent** | Pi's own harness, any model | The agent you already use (Claude Code, Codex, OpenCode), or Genie on your own models |
| **Changing software** | **Craft:** agents build apps and plugins | **Shape:** agents change apps you already run, with checks, preview and approval |
| **Undo** | None found; backups on the roadmap | Undo, or restore any revision |
| **Reaching and sharing** | **Radius:** Earendil's optional paid service, or your own tunnel | **Satellite:** a server in your own cloud account; free dhnt signup, you pay the cloud provider |
| **Several people and agents on one app** | Yes: one host, people join from a browser | Yes: the owner hosts and approves, an admin asks from a browser, a contractor uses their own machine and agent |
| **Several people working with the same agents, live** | Yes, in Roam's own app | Yes: shared rooms and sprint sessions, from a terminal, a browser, or assistants such as Duet and Dots, with owner approval for sensitive actions |
| **Join by link, no account** | Yes | Some apps only |
| **Permissions** | Viewer, Participant, Editor, Admin | Anonymous, account, member, owner, plus circles and groups; edit, shape and approve set per app |
| **Confinement** | None yet; roles do not limit the shell | Your choice: native, `bashy oci`, `bashy contain`, or contained Genie |
| **Scope** | Workspace | Six tiers: userland, workplace, sandbox, sphere, cluster, cloud |
| **Runtime** | Node 26 | One Go binary with Bash 5.3 and POSIX tools; manages OpenTelemetry, Ollama and containers |
| **Shell conformance** | Not applicable: not a shell | 86 of 86 on GNU Bash's own test suite; POSIX certification application in preparation |
| **Platforms** | macOS app, Linux server, Windows experimental | Linux, macOS, Windows |

## Limits on the bashy side

- The owner, admin and contractor workflow is not a separate app. It is composed
  from the same bashy commands that work in a terminal. Automated tests cover
  it with stand-in agents, and the author has used the commands by hand from a
  browser, Duet and Dots across two machines. A complete run by a real team on
  a real project is still to come.
- Several people or agents can steer one running agent at the same time, and
  the author works this way daily: a supervising agent on one machine steers
  several live terminal sessions on another, while the author types into the
  same sessions. Lines sent with `bashy chat steer` are queued and delivered
  one at a time, so they do not mix. One edge case: a steer that arrives while
  you are halfway through typing a line joins that line. Sharing the terminal
  screen itself in a browser is planned, not built.
- Native means native: an agent run without a container has your user's access.

## Sources

- <https://pi.dev/roam>
- <https://earendil.com/posts/pi-roam/>
- <https://earendil.com/posts/announcing-roam-and-seed/>
- <https://techcrunch.com/2026/12/21/earendil-releases-pi-roam-an-open-source-agentic-operating-system/>
- <https://github.com/earendil-works/pi>
- <https://news.sulat.com/2026/12/22/pi-roam/> (hands-on)
- dhnt bashy: <https://dhnt.io>, <https://github.com/qiangli/bashy>
