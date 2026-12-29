# Setting up bashy on a new machine

This guide takes you from nothing to a working fleet: an account, your own
satellite, and your machines (PCs and cloud VMs) paired with it. It covers
Windows, macOS and Linux.

## The onboarding journey

| Stage | What happens | Recommended: an AI agent does it | Manual |
|---|---|---|---|
| 1. Account | sign up / log in at ai.dhnt.io and create an owner token for your agents | you sign up in the browser, then hand the token to the agent with `bashy ask` | [stage 1](#stage-1-account) |
| 2. Satellite | create your own satellite on your cloud account (AWS Lightsail verified; DigitalOcean unverified) | the agent runs `bashy satellite-provision` ([cloud servers](#cloud-servers-digitalocean-aws-azure-google-cloud-)) or the portal's provisioning API | [stage 2](#stage-2-satellite) |
| 3. This machine | install bashy here and pair it with the satellite | the agent runs [path 2](#2-ai-agent-on-the-new-machine) | [path 1](#1-manual-on-the-new-machine) |
| 4. More machines | add PCs and cloud VMs to the satellite | [path 3](#3-bootstrap-then-an-ai-agent-from-another-machine) for PCs, [cloud servers](#cloud-servers-digitalocean-aws-azure-google-cloud-) for VMs | [path 1](#1-manual-on-the-new-machine) on each PC; cloud-init for VMs |

With an AI agent you only ever do three things yourself: sign up in the browser,
answer `bashy ask` prompts (tokens, pairing codes, passwords), and, for a PC
the agent cannot reach yet, start the bootstrap command on it.

## Install bashy

The installer fetches the current stable release, verifies the archive against
`checksums.txt`, and runs `bashy self install`. Use one of these commands:

**macOS or Linux (curl):**

```sh
curl -fsSL https://dhnt.io/install.sh | sh
```

**Windows (PowerShell):**

```powershell
irm https://dhnt.io/install.ps1 | iex
```

Both install scripts show no operating-system prompt.

**Package managers are not yet available.** Homebrew, Scoop and winget
channels are **not supported** — no tap, bucket or winget package is
published. Use an install script above or a release archive below.

The v1.0 macOS and Windows binaries are not yet code-signed. A browser-downloaded
archive prompts at launch: on macOS, right-click the executable and choose
**Open**, or remove quarantine from it with
`xattr -d com.apple.quarantine <file>`; on Windows, choose **More info → Run
anyway**, or unblock the downloaded file with `Unblock-File <file>`. DHNT Inc.
signed builds arrive in v1.0.x.

For Linux, you can download the matching `bashy-linux-amd64.tar.gz` or
`bashy-linux-arm64.tar.gz` from the
[latest release](https://github.com/qiangli/bashy/releases/latest), verify its
checksum, and install it. This command sequence selects the host architecture:

```sh
case "$(uname -m)" in x86_64|amd64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; *) echo "unsupported architecture" >&2; exit 1 ;; esac
asset="bashy-linux-$arch.tar.gz"
curl -fSLO "https://github.com/qiangli/bashy/releases/latest/download/$asset"
curl -fsSLO https://github.com/qiangli/bashy/releases/latest/download/checksums.txt
grep "  $asset\$" checksums.txt | sha256sum -c -
tar -xzf "$asset"
./bashy self install --dir "$HOME/.local/bin"
```

Starting with v1.0, Linux releases also publish `.deb`, `.rpm`, and `.apk`
packages. See the
[release assets](https://github.com/qiangli/bashy/releases/latest) for all
platform archives.

### Stage 1: account

1. Sign up or log in at <https://ai.dhnt.io> (GitHub, Google, LinkedIn, …).
2. Create an owner token for your agents: Cloudbox, then Settings, then Access
   Tokens, preset **Fleet owner (agents)**. Copy it once.
3. Give it to your agent through `bashy ask` (never paste it into a chat). The
   agent keeps it as `BASHY_FLEET_TOKEN` and can mint narrower tokens from it
   with `bashy token create`.

### Stage 2: satellite

A satellite is your own control plane: it runs on your cloud account, at your
cost, and your machines pair with it instead of the shared portal.

1. Give the portal a scoped provider token for your cloud account (Cloudbox,
   then Satellites; for DigitalOcean a custom-scoped API token without delete
   rights).
2. Create the satellite: Cloudbox, then Satellites, then Provision, or let the
   agent call the provisioning API (`POST /api/v1/provisioning/requests`, owner
   token). Follow it with `bashy infra request ls` / `status`; it is ready when
   the request says `installed`.
3. Note its URL (for example `https://<ip-dashed>.sslip.io`): stages 3 and 4
   pair with it.

### Stage 3 and 4: machines

The rest of this guide. Three paths add a PC; cloud VMs are set up at first boot:

| Path | Where the work happens | Who does it |
|---|---|---|
| [1. Manual](#1-manual-on-the-new-machine) | on the new machine | you |
| [2. AI agent on the machine](#2-ai-agent-on-the-new-machine) | on the new machine | an agent running there, with you answering its prompts |
| [3. Bootstrap, then an AI agent remotely](#3-bootstrap-then-an-ai-agent-from-another-machine) | you start one command on the new machine; the rest from another machine | an agent on your laptop |
| [Cloud servers](#cloud-servers-digitalocean-aws-azure-google-cloud-) | the VM's first boot | an agent (or you) generates the user-data |

Every path uses only bashy and outpost. No OpenSSH server, package manager or
other tool is needed on the new machine.

Status: this describes what works **today**. A shorter flow is planned
([coming next](#coming-next)).

The steps in this guide are also a Bash# recipe you can read as a skill and run as
a script: [`skills/bashy/recipes/outpost-setup.dag.md`](../skills/bashy/recipes/outpost-setup.dag.md)
(`bashy dag -f outpost-setup.dag.md setup …`).

## Before you start

**1. Install** bashy using one of the methods in [Install bashy](#install-bashy).
The release archives contain `bashy`, `outpost`, `bash` and `sh` (`.exe` on
Windows). If you choose a browser download, use the archive for your platform:

| Machine | Asset |
| --- | --- |
| Windows x86-64 | `bashy-windows-amd64.zip` |
| Windows arm64 | `bashy-windows-arm64.zip` |
| macOS Apple Silicon | `bashy-darwin-arm64.tar.gz` |
| Linux x86-64 | `bashy-linux-amd64.tar.gz` |
| Linux arm64 | `bashy-linux-arm64.tar.gz` |

Each archive holds `bashy`, `outpost`, `bash` and `sh` (`.exe` on Windows).

**2. Know where it will be paired.** A machine joins either the Tessaro portal
or one of your satellites. You will need a one-time **pairing code** (valid a few
minutes) from one of these:

- the portal: Cloudbox, then Hosts, then "Generate invite code";
- an already-paired machine, for a satellite:
  `bashy satellite invite --satellite https://<your-satellite> --name <new-host>`.

**3. Know the login name** of the account on the new machine (`whoami`). On
Windows this is the account name (for example `alexandra`), which can differ from
the profile folder name under `C:\Users` (for example `alexa`).

## 1. Manual, on the new machine

Run these in any terminal on the new machine: its own keyboard and screen, or a
remote session you already have on it (for example a cloud VM's console or SSH).
Driving the setup from another machine is what path 3's agent is for.

1. **Install** bashy with the command in [Install bashy](#install-bashy).
   The installer installs bashy and outpost into the standard per-user
   location. For an archive you downloaded in a browser, follow the prompt
   guidance above before running the executables.

   Open a new terminal afterwards if the installer asks you to add its install
   directory to `PATH`.

2. **Prepare it to stay reachable** (for an always-on outpost; skip on a laptop).
   As administrator: Windows: never sleep on AC power and set the network to
   Private (`powercfg /change standby-timeout-ac 0`,
   `Set-NetConnectionProfile -NetworkCategory Private`); macOS:
   `sudo pmset -c sleep 0 womp 1`; Linux:
   `sudo systemctl mask sleep.target suspend.target hibernate.target`.
   The recipe's `host-prep` step does this for you.

3. **Pair** with the code from "Before you start":
   ```sh
   outpost register --code <code>                                   # Tessaro portal
   outpost register --server https://<your-satellite> --code <code> --as-owner-node # a satellite
   ```
   For a satellite code, `--as-owner-node` accepts that the account that minted
   the code owns this host. See [pair first](../kb/defaults/pages/pair-first-then-connect-your-assistant.md)
   for the pairing journey.

   Pairing registers outpost to start automatically: a Task Scheduler task on
   Windows, a launchd agent on macOS, a systemd user unit on Linux. On a headless
   Linux machine also run `loginctl enable-linger $USER` so it runs without a login.

4. **Check**: `outpost status` shows `state active (paired as <name>)` and the
   portal or satellite lists the host as online.

## 2. AI agent, on the new machine

Use this when an agent (Claude Code, Codex, ycode, …) runs on the new machine.

1. Run one of the commands in [Install bashy](#install-bashy). If browser
   download is required, download and extract the archive first; only the human
   can do the very first download.
2. Give the agent this guide and say where to pair it, for example:
   > Install bashy from this folder following docs/setup.md path 1, and pair it
   > with satellite https://&lt;your-satellite&gt; as `<new-host>`.
3. The agent runs path 1. When it needs the pairing code it asks you with
   `bashy ask`; type the code into that prompt (never paste it into the chat).

## 3. Bootstrap, then an AI agent from another machine

Use this when an agent on your laptop sets the machine up. The only thing done
on the new machine is starting a temporary SSH server.

1. **On the new machine**, extract the archive and start the bootstrap SSH
   server (keep the window open until setup is done):
   ```sh
   outpost sshd            # Windows: .\outpost.exe sshd
   ```
   It listens on port **2222**, accepts the machine's login name and OS password,
   and announces itself over mDNS as `<host>.local`. On Windows, if the network is
   set to **Public**, the firewall blocks it: set it to Private first (Settings,
   Network, or as Administrator `Set-NetConnectionProfile -NetworkCategory Private`).
2. **Tell the agent** the host name (`<host>.local`), the login name and where to
   pair it, for example:
   > Set up `<host>.local` (login `<login-name>`, bootstrap sshd on 2222) following
   > docs/setup.md path 3 and pair it with satellite https://&lt;your-satellite&gt;.
3. The agent then:
   - asks you for the OS password with `bashy ask` (type it there, never in chat)
     and connects with `ssh -p 2222 <login-name>@<host>.local`; the session runs
     bashy, so the same commands work on every OS;
   - installs bashy and outpost into the standard location (path 1, step 1);
   - mints a pairing code on your laptop (`bashy satellite invite …` or the
     portal) and passes it to the new machine as a short-lived file that the
     install step reads and deletes;
   - runs `outpost register --server … --code … --as-owner-node` there and verifies the host is online.
4. Close the bootstrap `outpost sshd` window.

Agent notes: run Windows PowerShell with `-NonInteractive -InputFormat None` and
redirect stdin from `/dev/null`; PowerShell 5 over SSH never sees end-of-input on
piped stdin, so never pass secrets that way. Copy files with `scp -P 2222` /
`sftp -P 2222`.

## Cloud servers (DigitalOcean, AWS, Azure, Google Cloud, …)

**Satellite owner, one command (AWS).** The satellite itself, from plan to
teardown, is one Bash# skill-script acting for the owner. A new computer gets
it with `bashy bashy-defaults apply --only satellite-provision`; then
`bashy satellite-provision check|register|plan|up|invite|share-llm|down
--satellite <id>` (`plan` creates nothing; mutating verbs refuse without
`--yes`). Runbook: `bashy kb show provision-a-satellite-on-aws-lightsail`.
The DigitalOcean path of the same script is not verified live: trust `plan`
only there.

A cloud VM joins a satellite as one more outpost, next to your Windows, macOS
and Linux machines. There is nobody at its console, so it is set up at first
boot from its user-data:

```sh
bashy fetch https://raw.githubusercontent.com/qiangli/bashy/main/skills/bashy/recipes/outpost-setup.dag.md -o outpost-setup.dag.md
bashy dag -f outpost-setup.dag.md cloud-init SATELLITE=https://<your-satellite> NAME=<vm-name> RELEASE_TAG=<tag>
```

This writes `<vm-name>.user-data.sh` (mode 0600). Pass it as the VM's user-data
(DigitalOcean user data, AWS EC2 user data, Azure custom data, Google Cloud
startup-script) when creating a Linux VM. On first boot it downloads bashy for the
VM's architecture, checks the release checksum, installs bashy and outpost into
`/usr/local/bin`, pairs with the satellite using a single-use invite (valid 30
minutes by default, `INVITE_TTL`), and registers outpost as a boot-time service.
Delete the user-data file after the VM is created: it holds the invite.

Then confirm it came online (polls the satellite, up to 15 minutes):

```sh
bashy dag -f outpost-setup.dag.md verify-remote SATELLITE=https://<your-satellite> NAME=<vm-name>
```

`cloud-init`, `invite` and `verify-remote` act for the satellite's owner: they
read the owner's Bearer token from `BASHY_FLEET_TOKEN` (`invite` and
`cloud-init` fall back to an already-paired machine's own token). If a VM registers but stays
offline, read its boot log (`/var/log/cloud-init-output.log`) from the provider
console.

Cleaning up a test VM with `bashy infra trash` needs the provider token in the
provider's usual variable (for DigitalOcean `DIGITALOCEAN_ACCESS_TOKEN`) and the
cloudbox ownership tag `bashy-owner-<owner>` on the VM; add it when you create the
VM (or later with `bashy infra harden --droplet <id> --tag bashy-owner-<owner>`).

If you already have the provider's SSH access to a VM, path 1 works there too.

## Worker credentials

Bashy withholds inherited credentials when it starts an agent. The selected
provider's sign-in still works. The owner can explicitly pass a credential by
setting `BASHY_ALLOW_AGENT_SECRETS=NAME[,NAME...]` for the launch. Bashy reports
withheld, granted, and later-dropped variables by name. Delegate's subscription
policy drops metered provider keys even when explicitly granted. The named
grant option is available to the owner and is ignored on worker-to-child
launches, including requests for names in `secrets.map`.

The credential filter includes database connection strings and passwords,
GitHub personal access tokens, Sentry DSNs, Anthropic custom headers, and Git
configuration parameters. `SSH_AUTH_SOCK` stays in the environment because
`git push` may need the SSH agent.

Local mail and sprint commands can operate without a remote sign-in.
Cross-host sends require a relay sign-in and fail before posting to the local
board if they cannot reach the relay. Inbox reports when it could not read
remote mail.

Bashy masks recognized values in agent transcript output, including the pipes
an agent harness uses to read shell output. Use `BASHY_OUTPUT_REDUCE=raw`
when a program needs exact bytes and inherits the agent marker.

A worker that runs as the owner's system user can read the owner's files.
This protects against accidents and is no security wall.

## Validate the new machine

Run after any path above (or after adding a cloud VM):

```sh
bashy dag -f outpost-setup.dag.md check        # mandatory: install + pairing + sshd work
bashy dag -f outpost-setup.dag.md spotcheck    # optional: 3 layers, 6 tiers, local Ollama
bashy dag -f outpost-setup.dag.md tutorial     # optional: one runnable example per layer
```

`check` must pass. `spotcheck` is a quick ladder (`PASS` / `SKIP` for "not set up
here" / `FAIL`, stopping at the first failure); it never installs, starts or
downloads anything. **Agents:** run `check` yourself; then offer `spotcheck` and
`tutorial` to the user and run them only if the user wants them.

## Troubleshooting

| Symptom | Cause | Fix |
| --- | --- | --- |
| Host answers, then vanishes (Windows) | network profile **Public**: firewall drops inbound | set it to Private |
| `Permission denied` with the right password | profile folder name used instead of the login name | use `whoami` on the machine |
| `outpost is already running (pid N)` but nothing runs | stale pidfile after a reboot (fixed in outpost 0f2c3eb and later) | upgrade outpost |
| `outpost scan` finds nothing | discovery is off on the other outposts | connect by `<host>.local` |
| outpost stops after you log out (Linux) | systemd user units stop without linger | `loginctl enable-linger $USER` |

## Coming next

- **`bashy setup` + `bashy fleet adopt`**: the human runs one command and reads
  a setup code off the screen; an agent on another machine finishes everything,
  with no OS password, user name or bootstrap window.
- **Supervised `outpost.sshd`** on port **2223** with key authentication, its own
  firewall rule and mDNS by default (the bootstrap keeps 2222).
- **Windows**: `winget install dhnt.bashy` and Authenticode-signed binaries.
- 
