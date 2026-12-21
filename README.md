# yardo

**Set up a Linux dev machine for you and your AI agents.** Run `sudo yardo`
on a fresh machine (a VM, a cloud server, a box under your desk), tick what
you want in a tabbed picker, and yardo installs and configures it: dev tools
and languages, cloud, IaC and Kubernetes CLIs, Docker, coding agents (Claude
Code, Codex, Gemini, OpenCode, Goose, …) wired to an MCP gateway, system
hardening, SSH and git keys, your dotfiles. It remembers what you picked and
re-applies it idempotently. Teams share TOML profiles and roll them across
many machines; `yardo status` shows what's installed and what isn't right.

yardo is a single static Go binary for Linux and macOS (amd64, arm64) with
everything it needs embedded. On Linux it needs root (it configures the OS)
and Ubuntu (22.04 or later) or Debian (12 or later), or a derivative of one.
On a Mac it runs as you (see [On a Mac](#on-a-mac)). On anything else
`install.sh` and yardo stop before changing anything.

## Install

On the machine:

```sh
curl -fsSL https://github.com/eugenetaranov/yardo/releases/latest/download/install.sh | sudo sh
sudo yardo
```

`install.sh` downloads the release for the machine's architecture and checks
it against the release's `checksums.txt`; `--version v0.1.0` (or
`YARDO_VERSION`) picks a release. Homebrew on Linux: `brew install
eugenetaranov/tap/yardo`. From source: `go install
github.com/eugenetaranov/yardo/cmd/yardo@latest`.

`yardo --help` lists every command and flag (`yardo status --help` and so
on for one command's). `--dry-run` shows what a run would do, changing
nothing; every command and its output goes to `/var/log/yardo.log`.

To upgrade later, run `yardo version up` (`--check` only says whether a newer
release is out). It downloads the release, checks it against
`checksums.txt` and that it runs, and replaces the binary (as root); a
Homebrew install upgrades through `brew`.

In cloud-init, to set a machine up unattended at first boot:

```yaml
runcmd:
  - curl -fsSL https://github.com/eugenetaranov/yardo/releases/latest/download/install.sh | sh
  - yardo --profile https://example.com/team.toml --yes --user ubuntu
```

[pmox](https://github.com/eugenetaranov/pmox) (Proxmox VMs for developers)
installs yardo on every VM it launches and drives it across VMs (`pmox yardo
apply|verify|gitkey`).

### On a Mac

```sh
curl -fsSL https://github.com/eugenetaranov/yardo/releases/latest/download/install.sh | sh
yardo
```

macOS 13 or later, with [Homebrew](https://brew.sh) installed first. yardo
runs as you, never with sudo (Homebrew refuses root); when a step needs
root it asks for your password once, before the run. It installs with
Homebrew where Linux uses apt, and with mise as on Linux.

On a Mac the Tools screen has the everyday items: zsh and the CLI tools,
Neovim, tmux, the languages, the cloud, IaC and Kubernetes CLIs, Docker,
the coding agents with their settings and skills, git. Docker is Docker
Desktop or OrbStack when one is installed (yardo starts it), else Colima,
installed and started at login. What's a server's stays on Linux: the
firewall, SSH hardening, fail2ban, system tuning, VPN profiles, pages and
the Network and Connect tabs. A profile that picks one of those
says it's not available on macOS and applies the rest.

A Mac's own settings are items too, each ticked on its own (System › Mac
settings, or the first run's Mac settings): tap to click and three-finger
drag, fast key repeat, switching layouts with 🌐 or Control-Space, no
autocorrect or smart quotes, the Dock hiding itself, Finder's path bar and
list view, screenshots in `~/Pictures/screenshots`, and iTerm2 with a
profile where ⌥←/⌥→ jump words and ⌘←/⌘→ go to the line's ends (made the
default for new windows). The trackpad and key repeat take effect after you
log in again. Taking one off puts back macOS's default for each setting you
haven't changed since.

The MCP gateway runs on the Mac too, so your agents keep their MCP
servers when a VM is down: MCPJungle, run by launchd as you
(`dev.yardo.mcpjungle`, its log in `~/Library/Logs/yardo-mcpjungle.log`), on
this Mac only, with its servers in your Docker. There's no service user as
on Linux: `~/.mcp` is yours (0700), and the agents' settings keep Claude
Code and Codex from reading it.

yardo keeps its state in `~/Library/Application Support/yardo` and its log
in `~/Library/Logs/yardo.log`.

## Using it

`sudo yardo` sets up the user who ran it (`--user ada` for another; a missing
account is created). Once something is set up, it opens on the home:

```
 yardo  ·  vm  ·  ada                                                       Ubuntu 24.04  ·  100.64.0.7
 [Home]  Tools 4   Accounts   Agents ○   Network   Connect   Settings
──────────────────────────────────────────────────────────────────────────────────────────────────
 ▲ 3 things need you  ·  Install 1 update: node 22.12 → 24.11, gh 2.80 → 2.83

┌─ Needs you ────────────────────────────────────────────────────────────────── enter goes there ┐
│ ›↑ Install 1 update                          Tools    ○ jira: fill in JIRA_API_TOKEN  Agents    │
│  ▲ Check review again                       Agents                                              │
└─────────────────────────────────────────────────────────────────────────────────────────────────┘

┌─ Quick actions ─────────────────────────────────────────────────────────────────────────────────┐
│   + Install tools                + Add MCP server                 + Add AWS profile             │
│   + Add Git account                Configure network                Check for updates           │
└─────────────────────────────────────────────────────────────────────────────────────────────────┘

┌─ Machine ───────────────────────────────────────────────────────────────────────────────────────┐
│ CPU 3% ▁▂▁▁▃▁ now · Load 0.12 0.08 0.05 on 4 cores                                              │
│ Mem ▰▱▱▱▱▱ 23% 1.8 GB of 7.8 GB · Disk ▰▰▱▱▱▱ 31% of 78 GB · Uptime 3d 4h                        │
└─────────────────────────────────────────────────────────────────────────────────────────────────┘

┌─ Services & containers ───────────────────────┐  ┌─ MCP servers ─────────────────────────────────┐
│   service    port       reachable from        │  │ Gateway ● up  local only                      │
│ ● ssh        22/tcp     any network           │  │                                               │
│ ● fail2ban   running                          │  │ ● github           ● jira-work                │
│ ● tailscale  41641/udp  any network           │  │ ○ jira             needs JIRA_API_TOKEN       │
│ ─ containers ──────────────────────────────── │  │ ▲ opensearch       didn't register: check i…  │
│ ● postgres:16  myapp-db-1  :5432  VPN only    │  │ + 1 more in ~/.mcp                            │
│ MCP servers: github, jira-work ×2             │  │                                               │
└───────────────────────────────────────────────┘  └───────────────────────────────────────────────┘

┌─ Connection ────────────────────────────────────────────────────────────── Connect has the rest ┐
│ SSH      ssh vm                              ada@vm.tail1234.ts.net · Host vm in ~/.ssh/config  │
│ Docker   docker context use vm               over SSH, no port to open · -p ports: VPN only     │
│ MCP      http://vm.tail1234.ts.net:8081/mcp  token: sudo cat ~/.mcp/clients/client.token        │
└─────────────────────────────────────────────────────────────────────────────────────────────────┘

 ←→ tabs   ↑↓ choose   enter go there   u updates   / search   ? keys   q quit
```

The tabs along the top are on every screen: the one you're on a block of
the accent colour in brackets (it shows without colour too).
←→ open the one before or after, `1`–`7` jump to one, a click opens one;
a tab with something on it that needs you carries its mark.
Under them, the home's panels:

- **Needs you**, only while something does: one row each, saying what and
  the tab it's on; enter goes there. **Start** something stopped,
  **Restore** a file edited by hand (putting back yardo's version),
  **Update** what an older yardo set up, **Fill in** a value, **Install**
  the newer versions, a key to add to a git host, a skill changed since
  it was installed or held for review, a run that failed. Updates open
  Tools on its Updates tab with every fix and update queued (**a** applies
  them all in one run, space on one leaves it out); a fix or a value opens
  Tools on that tool's row. The cursor starts in it; ↑↓ go one row at a
  time, ↑ past the first leaves it, ↓ or tab goes back in.
- **Quick actions**, under it on the same cursor: **Install tools**,
  **Add MCP server** (the catalog, searching; **Set up MCP servers**
  until the gateway is installed), **Add AWS profile** (with the AWS
  CLI), **Add Git account**, **Configure network** and **Check for
  updates**. Enter does it. On a short screen, the panels below fold
  first.
- **Machine** in two lines: CPU (the average since yardo opened, up to 15
  minutes, across all cores) and load, then memory, disk and uptime.
- **Services & containers**: what's running or failed to start, the ports
  each listens on and who can reach them (*any network*, *VPN only*,
  *local*, or one address; *any network* in yellow when it isn't ssh or a
  VPN), then the containers by image, name, ports and reach. Containers
  the MCP gateway runs for its servers are counted on one line, by server.
- **MCP servers** and **Connection**: the everyday lines to type on your
  computer (ssh, the Docker context, the gateway's URL and where its
  token is, pages), the same rows as Connect, which has the rest.

The tabs:

- **Tools** (the full screen, below); its note says how many tools work,
  how many changes are queued there, and when updates were last checked.
- **Accounts** groups AWS profiles, Git hosts and Kubernetes contexts.
  Select a row and press **Enter** for its actions. On AWS profiles you
  can edit, check identity, sign in with SSO, disable, re-enable or delete.
  On Git hosts you can test access, edit, replace a key or delete the
  account where supported. Press **m** on an active AWS profile or a
  Kubernetes context to start MCP setup with that selection.
  Press **n** in a section to add a profile, add a Git account or find
  EKS clusters using your AWS profiles.
- **Agents**: what your coding agents get, in two lists, tab going
  between them. **MCP servers** (the gateway's list: **space** turns one
  off or on immediately, All servers asks for confirmation, **n** adds
  one, or another instance of one, **e** edits its settings, **d**
  deletes one, asking first) and **Skills**. Marked when a server needs a
  value or didn't register, or a skill changed or is held.
- **Network** (below): the machine's networks, **Who can reach this machine** (who
  reaches the MCP gateway, pages and containers' published ports) and
  keys to add.
- **Connect** (below): how to reach this machine from your own computer:
  the lines to set up there, and the MCP gateway's tokens.
- **Settings**, in sections. **Look & shell**: the **Look** (theme,
  accent colour), **Session on login**, the **Shell prompt** and the
  **Dotfiles repo**. **Git & SSH**: your **Git name and email** and
  **Accept new hosts' SSH keys**. **Activity**: **Last run** (Settings is
  marked while it failed) and **History**, past runs and what changed.
  What's asked (the git name, the prompt, the dotfiles) is asked again,
  then applied.

**u** opens the updates from any screen, or checks for newer versions
when there are none.

**Search**: typing on the home (or `/`) searches everything at once, in
groups: **Actions** (Add AWS profile, Manage Git accounts, Turn all MCP
servers off, Install 3 updates…), **Accounts** (AWS profiles, Git hosts,
Kubernetes contexts), your **MCP servers** (by name, kind or
state: `token` finds the ones that need one), **Add an MCP server**,
**Skills**, **Tools** and **Settings**. Each word you type starts a word
of what it finds (`add git`). Enter goes where it's done; the last row
searches all tools, mise's registry too, on Tools. Esc closes it.

yardo looks for newer versions (apt and mise) in the background while
the home is up, once a day; a run waits for it, as both use apt.

**One program, one key map.** The home, Tools, Accounts, Agents,
Network, Connect and Settings are one screen that changes,
without a flicker: Tools keeps its queue, its tab, each tab's row and
its filter while you go home and back (q on the home with changes queued
asks once). Only a question that needs typing (a name, a key) and a run
leave the screen. Every screen has the same top lines (who and where, the tabs, and
the path when it's deeper than a tab: `Network › Who can reach this machine`) and
the same bottom line, listing
every key that screen takes (zellij's status bar, Midnight Commander's
key bar); the line above it says what just happened. The keys mean the
same everywhere:

| Key | Does |
|---|---|
| ↑↓ (`j` `k`) | move |
| ←→ (`h` `l`) | the tab along the top before or after, on any tab's own screen; deeper, pick a setting's choice |
| `1`–`7` | go to a tab along the top, from any screen |
| tab | Tools' next list, the next section (Network, Connect), Agents' other list, into Needs you (the home) |
| enter | open the row, or do what it says |
| space | tick: queue a tool, turn a server off or on (on its own screen too), go round a setting's choices |
| `a` | apply what's queued or changed (Tools, Who can reach this machine, Look, Git & SSH, Skills) |
| `n` | add an MCP server, skill or account, or find EKS clusters |
| `d` | delete or uninstall, asked first (an AWS profile, Git account, MCP server, skill or pending key) |
| `e` | edit an AWS profile, Git account or MCP server |
| `x` | disable or restore the selected local AWS profile |
| `/` | search: everything, from any screen (Tools and History filter their own list) |
| `u` | the updates, from any screen; with none, check for them |
| PgUp PgDn, Home End, `g` `G` | a screenful up or down, the first or last row |
| `?` | every key of the screen, then the ones every screen shares (as in tmux) |
| esc, `q` | back (the bottom line says esc); on the home, `q` quits. A screen with changes not applied (Skills, Who can reach this machine, Look, Shell) says so first; a tab, `u` or a review open waits too |
| ctrl+c | quit, from anywhere |

Every question (apply, uninstall, delete, quit with a queue) is the same
framed box over the screen: enter, `y` or `n` answers it, esc cancels it.
The mouse works too, over SSH and in tmux or zellij with their mouse on:
a click selects a row, a double-click opens it, a click on a tab or a
key in the bottom line does what it says, and the wheel
scrolls. Nothing needs the mouse. Esc goes back one screen too, and
never quits, but over SSH, in tmux or zellij it can arrive late or not
at all, so q goes back as well, but in a field you're typing in, where q
types a q.

**After a run** yardo comes back to the home, saying how it went on the
line above the keys: `✓ Done: Docker Engine`, or `✗ Docker Engine failed ·
Last run shows what happened`. **Last run** (Settings › Activity, the
tab marked while it failed) keeps what the run printed, from one session to the
next: each step's result, the last lines of a failing step's output, the
notes and hints, and the log's path. While a run is on, its line counts
the steps: `12 of 43 · Docker Engine (1m20s)`.

**The first run** has three steps. Choose a setup, answer its configuration
questions, then review everything before installing.

- **Recommended** includes the base tools and Docker, without a Git host or MCP gateway.
- **AI development** adds Claude Code, the MCP gateway and GitHub to Recommended.
- **Base tools** installs the base described below, without Docker.
- **Custom** opens the checklist below and lets you choose a zsh prompt.
  Escape returns to the presets.

| Choice | What it installs | Starts |
|---|---|---|
| Languages | any of Python, Node.js, Go, each on its own | none |
| Docker | Docker and its tools, published-port limits, the MCP gateway | on |
| Kubernetes tools | kubectl and its aliases, kubectx, helm, k9s, the extras | off |
| Terraform tools | Terraform, OpenTofu, Packer, Ansible, tack, Vault | off |
| Cloud providers | any of AWS, DigitalOcean, Hetzner, cloudflared, Google Cloud, Azure | none |
| Coding agents | any of Claude Code, Codex, Gemini, OpenCode, Aider, Goose, omp, API keys | Claude Code |
| Git hosts | any of GitHub, GitLab, Bitbucket (each logs in) | GitHub |
| VPN or mesh | one of Tailscale, NetBird, the OpenVPN or WireGuard client | none |

Everything else in the base comes without asking: zsh, Neovim, tmux,
zellij, mosh, shell helpers, dev CLIs and linters, DB clients, admin and
debug tools, etckeeper, OpenSpec, agent setup and
skills, git name and email; and what every machine gets (security
updates, SSH keys only, fail2ban, zram, …). Then every question the
choices need, a page each: git name and email, timezone, who can reach
the MCP gateway, Docker's published ports, wiring the agents, the
dotfiles repo, API keys, a key per git host. During the questions,
Esc or Shift+Tab steps back and keeps your draft. Ctrl+C asks before
quitting. Then
the review: the whole list, item by item, and every answer (keys by name,
never shown), and **Install** (it starts at once: nothing more to ask),
**Customize…** (the full screen below, with it all queued; **a** there
asks only what the added items need, then the review again) or **Quit**
(nothing is saved; the next `sudo yardo` starts over). The rest (Java, Rust, Podman, NFS/SMB clients, Ollama, jiractl,
restic, your dotfiles, commit signing, more agent add-ons) is on Tools.
A machine set up before the base had all it has installs what's new in
it on its next run, once, before the home opens.

**Tools** opens the full screen: tabs by area
(**Installed** first, once anything is: every tool installed, from all
the tabs, to fix or uninstall one; **Updates** next, while something
needs fixing or filling in, a check runs, or it has found newer
versions; then **Dev**, **DevOps**, **AI**, **Shell & CLI**, **System**, **Git &
SSH**) above a checklist, where a ticked box means installed and a mark
beside it how it is, said in a word beside it: `✓` working, `✗` stopped
or not installed, `~` half set up, edited by hand, or set up by an older
yardo (this one ships newer files; Fix applies them), `○` needs a value,
`↑` a newer version is out.

- **space** ticks a tool to install (`[+]`), or unticks an installed one
  to uninstall it (`[−]`); space again takes it off the queue. The queue
  shows on a line above the keys, in words.
- **Updates** lists what needs you, one row each: first the tools to
  fix (stopped, edited by hand, set up by an older yardo, half set up),
  then the empty values, then each tool with a newer version: the
  version it has and the one that's out (`node 22.12 → 24.11`), and
  whether it comes from mise or apt. **space** queues a fix (`[~]`) or
  an update (`[↑]`), in the same queue as adding and uninstalling;
  **enter** on a value opens its file in your editor. **a** applies it
  all in one run: the fixes applied again, the queued tools each updated
  to its latest version, the others still listed until the next check.
  A tool a team profile pins says "pinned by your profile" and isn't
  queued. yardo looks for newer versions once a day, in the background;
  **u** there (or on the home) looks again, and every key keeps working
  meanwhile. Updating yardo itself is `sudo yardo version up`.
- **d** asks to uninstall the row now (with anything else queued to
  uninstall).
- **enter** acts on the row: fix what's broken (now), fill in a missing
  value (in your editor), change an answer (git name and email, the
  prompt, the dotfiles repo, the MCP servers), log in or out (a VPN), or
  show an item's details, with Reinstall (after `yardo version up`, to
  take a newer yardo's files; tools installed from a git repo, such as
  rds-mysql, are fetched again too), Uninstall, and Forget it (it stays
  installed, and yardo stops checking it). On a row not installed, enter
  queues adding it, as space does.
- **d** is in the bottom line on an installed tool.
- **a** applies the queue: it asks first (see [Removing
  tools](#removing-tools)), uninstalls, then asks what the new items
  need (git name, prompt, MCP servers, keys) and installs.
- **Typing** (or `/`) filters every tab. Spaces are part of the search.
  **Enter** goes into the list with the filter kept, **esc** clears it
  while you type, **q** after. For a tool the catalog
  doesn't have, ctrl-a adds it as an extra mise tool.
- **AI** has Agent setup (agent notes, safety settings, skills), under
  its own heading. A VPN's login is part of its row: enter on Tailscale
  or NetBird logs in or out.

**Team profiles.** On a machine set up from a named team profile, the
home says how many tools came from it, the Tools screen notes each, and
unticking one warns that applying the profile again adds it back.

**Theme.** Settings → Look → Theme, or `--theme` for one run:
**Classic** (the default: calm, in your accent colour, rounded panels),
**Nord** (arctic frost: calm blues), **Gruvbox** (warm orange on earthy
browns), **Rosé Pine** (rose and gold on deep pine), **Bridge** (a
starship console: navy, cyan and amber, ● ✕ ◧ marks, titles in
capitals) or **Tactical** (a shooter HUD: graphite, white and orange).
Each has colours for a dark terminal and for a light one: yardo asks the
terminal its background when it starts (waiting 300 ms at most; else
dark), and `YARDO_BACKGROUND=light` or `dark` says it instead. A theme
is yardo's own screens only; it's kept at once, without a run. Your
terminal's background and font stay yours, so it works over SSH
anywhere. Covert is gone: a machine that had it shows Classic.

**Editor theme.** Settings → Look → Editor theme: Vim's and Neovim's
colours. Tokyo Night (the default), Catppuccin, Kanagawa, Rose Pine,
Gruvbox, and the schemes both editors ship: Retrobox, Habamax, Sorbet,
Unokai, Wildcharm, Zaibatsu. Vim takes the nearest one it has for the
four Neovim plugins. It's kept at once, in `~/.config/yardo/editor-theme`,
and used from each editor's next start; a colorscheme in your `~/.vimrc`
or Neovim's `local.lua` wins.

**Accent colour.** Settings → Look → Accent colour: Coral (the default),
Lagoon (aqua blue), Pistachio, Lavender, Amber or Rose. yardo's screen
takes it in the Classic theme, and so does your shell, so each machine's terminals can be
told apart at a glance: the prompt (Powerlevel10k's OS icon, directory
and prompt character, or Starship's), tmux's status bar and active pane
border, and `$YARDO_ACCENT` for your own scripts. yardo only rewrites a
prompt config it wrote (its first line says so); after `p10k configure`,
or once you take that line off your `starship.toml`, the file is yours.

On a first run, **Customize…** opens Tools with your selections queued.
Space takes off what you don't want and **a** continues to review.
Later runs show what's installed ticked and checked, and ask only about
what's new. `sudo yardo --ui board` opens on this screen instead of the
home (q goes to the home, the queue kept).

The run follows the same order: everything is installed first (the extra
mise tools at the end of that), then configured, with your dotfiles last.

yardo is opinionated: what every machine should have isn't offered, it's
always applied (see "Always" below), and related tools come as one item.

Just start typing to fuzzy-search every tab of the screen at once: `ssh`
lists what mentions SSH wherever it lives, each with its category. For a
tool the catalog doesn't have, search for it and press ctrl-a on Install:
it's added, ticked, as an extra mise tool (`mise use -g <tool>`; a
version or a `backend:tool` such as `pipx:pytest` or
`github:owner/repo` works too), under an Extra tools tab. A profile lists
them under `mise_extra`. yardo keeps them on re-runs until you untick
one. Extra tools aren't pinned: mise fetches whatever the name resolves
to. Esc clears the search; it never quits (q does; on Configure, Esc
goes back).

**Always**, on every machine, with nothing to pick. Installing: essentials
(git, curl, jq, yq, gh, build tools). Configuring: automatic security updates
(no auto-reboot) with needrestart restarting services quietly; weekly
updates of your tools (a systemd timer running `mise up` and `krew upgrade`
as you); SSH keys only, no root login
(skipped, with a note, while you have no authorized key; a config sshd
rejects is rolled back); fail2ban for SSH, on a machine with a public IPv4
on an interface (Tailscale addresses are never banned; a cloud VM behind
1:1 NAT only sees its private address, so it gets none); dev limits
(inotify, open files), zram swap, a journal size cap, timezone (asked once)
+ locale. Keeping the clock in sync is left to the machine's launcher.

### Removing tools

On Tools, untick a tool (**space**) and press **a**, or press **d** on it;
or from a shell:

```sh
sudo yardo remove aws netbird --dry-run   # what would go, and what stays
sudo yardo remove aws netbird             # asks, then uninstalls
```

An item goes by its name or id (`yardo --list` lists them); `--yes`
doesn't ask. Before it changes anything, yardo asks, saying for each tool:

- **what its removal does**, in a line: "Disconnects from NetBird,
  uninstalls it and deletes its keys". **List everything that goes**
  shows every package, mise tool, file and line it takes off: its
  packages, apt repo and mise tools, and what yardo set up for it (its
  files, the lines it added to `.bashrc`, yardo's block in `.zshrc` (the
  rest of `.zshrc` stays), its config block,
  links, clones, services, sysctl and git settings, agent skills).
- **what stays, and why**: what another installed tool uses ("fzf
  (Shell helpers uses it)"), a file or git setting you changed ("edited
  by hand"), a clone with local changes, the file with your agent keys.
  Your own data never goes: `~/.aws`, `~/.kube`, `~/.ssh`, shell history,
  Docker's volumes.
- **what goes with it**: the installed tools that need it are
  uninstalled too, first (uninstalling Node takes Gemini CLI with it);
  one yardo can't uninstall is forgotten (it stays installed).

A VPN's login is part of its row: uninstalling NetBird logs out, uninstalls
it and deletes its keys; the peer stays in your NetBird dashboard (or the
machine in your Tailscale admin console) until you delete it there. To
log out and keep NetBird, enter on its row → Log out.

After, a box says how it went, a line per tool, until you close it. A
tool that fails stays installed (it shows as half set up); the box offers
**Retry**, which picks up where it stopped, and the others still go.
`yardo remove` exits 1 then, and 2, removing nothing, when a tool isn't
installed or can't be removed.

A tool you uninstall that your team profile lists stays off: applying the
profile again skips it and says so. Adding it on Tools clears that.

A few tools yardo won't uninstall, and says why: ECC, your GitHub login,
commit signing, your dotfiles and the agents' settings (they sit among
your own), and zsh (the shell you log in with). For all but zsh it offers
to forget them instead.

When apt has dependencies left that nothing needs, yardo says so; it
doesn't run `apt autoremove` itself, which could take packages you
installed by hand.

### The tabs: what to install

1. **Dev → Languages** (mise): Go + gopls, delve, govulncheck,
   golangci-lint; Python 3.13 + uv + ruff; Node + pnpm + TypeScript;
   Java 25 + Maven + Gradle + Kotlin; Rust + rust-analyzer +
   cargo-binstall. Any other language is a search and ctrl-a away (an
   extra mise tool: `bun`, `deno`, `zig`, `dotnet`, …).
2. **Dev → Dev tools:** dev CLIs and linters as one item (just, Task,
   watchexec, hyperfine, xh, hurl; shellcheck, shfmt, actionlint,
   gitleaks, pre-commit), database clients (psql, pgcli, usql, mariadb,
   sqlite3, redis-cli), jiractl (Jira from the terminal), restic + rclone
   (backups, cloud storage).
3. **DevOps → Containers & Kubernetes:** Docker (with log rotation and
   10.200.0.0/16 networks) and its tools (lazydocker, dive, hadolint, crane,
   cosign), Podman + skopeo + buildah; Kubernetes as one item (kubectl,
   with oh-my-zsh's aliases such as `kgp`, `kdp`, `kl` under zsh;
   kubectx/kubens, Helm 3, k9s, stern, k3d for local clusters in Docker);
   Kubernetes extras as another (kustomize, helmfile + helm-diff,
   kubeconform, kubelogin, kubie, kubecolor, krew with plugins, Argo CD,
   Flux, Tilt, Skaffold, ctlptl, kind, talosctl).
4. **DevOps → IaC** (mise): Terraform with terragrunt, tflint,
   terraform-docs and checkov, OpenTofu, Packer, Ansible, tack,
   Vault.
5. **DevOps → Cloud** (mise): AWS, Google Cloud, Azure, DigitalOcean, Hetzner,
   cloudflared. AWS is one item with what goes with the
   CLI: AWS's session-manager-plugin (pinned) and aws-ssm-connect (a
   shell on an EC2 instance, picked with fzf, through Session Manager),
   ssmsearch (search SSM Parameter Store) and
   [rds-mysql](https://github.com/eugenetaranov/rds-mysql) (pick an RDS
   MySQL cluster, writer or reader, and connect; the password from an SSM
   parameter it remembers once it logs in, or typed in), and
   your profiles and SSO logins from the shell (`yardo aws`, as you, no
   sudo; `~/.config/yardo/aws.sh` puts it in zsh and bash):
   - `aws-profile`: your profiles, each with its kind (SSO, role, keys),
     account, region and, for SSO, until when its login lasts. Enter
     switches this shell to one (through oh-my-zsh's `asp` when it's
     there), n adds one, e edits, d deletes, l logs in, w says who it
     is. `aws-profile NAME` switches straight to NAME. In `yardo aws`,
     Enter opens actions for the selected profile. After filtering with
     `/`, press Tab to use shortcuts on the matching rows.
   - `aws-profile disable NAME` and `aws-profile enable NAME` (or **x**
     in the list) comment out and restore local AWS CLI sections.
     Credentials remain on disk in comments and backups. Disabling
     leaves active sessions, running servers and AWS permissions intact.
     Resolve dependent role profiles before disabling or deleting.
   - `aws-profile add [sso|keys|role]`: **SSO** picks an SSO login your
     profiles already use (an `sso-session`, or the start URL legacy
     profiles carry themselves) or makes a new one (its start URL and
     region), logs in if needed, lists the accounts and roles it can see
     (one you have already is marked, green, `✓` and its profile's name)
     and adds a profile for each you pick, named `<account-name>-<role>`
     (change any name before it's written); profiles of one login share
     it, so one login signs them all in. Picking a legacy login offers
     to move its profiles to an `sso-session` first (default no): the
     CLI keeps a session logged in by itself, where a legacy login runs
     out; it edits those profiles (a backup kept) and logs you in once.
     **keys**: an IAM user's access key (the secret isn't shown as you
     type). **role**: a role assumed from another profile, with an MFA
     device or an external ID when it needs one. A name that's taken is
     never overwritten: the next free one is offered.
   - `aws-profile edit NAME [region|output|name]`, `aws-profile rm NAME`:
     both first copy `~/.aws/config` and `credentials` beside them
     (`.bak-<time>`), keep your comments and other sections, and say
     which kubeconfigs and MCP servers use the profile (they aren't
     changed). Deleting a login's last profile offers the login too.
   - `aws-sso login [LOGIN]`: AWS's device-code login, so it works over
     SSH: open the link it prints in your laptop's browser (the code is
     in it) and approve. `aws-sso status`: each login, its profiles,
     and when it runs out.
   - `aws-whoami [NAME]`: the account and role a profile signs in as,
     with a warning for an admin role.
   - A new shell says, in one line, when an SSO login runs out within
     the hour or has; the prompt (Starship or Powerlevel10k) shows it
     for the shell's profile. Both read the AWS CLI's cache: no network.
   - Given too little (`aws-profile rm`), a command asks: a list (up and
     down, / filters) or a line to type; esc changes nothing. Without a
     terminal it says what's missing. `aws_profile`, the name before
     these, still works for now.
6. **AI → Coding agents:** Claude Code, Codex CLI, Gemini CLI, OpenCode,
   Aider, Goose, omp.
7. **AI → Add-ons & models:** OpenSpec, ECC for Claude Code (agents, rules
   and commands, no hooks), the MCPJungle gateway (runs in Docker; its
   servers: MCP servers, on the menu), Ollama (local models).
8. **Shell & CLI:** one zsh item that brings everything: zsh as the login
   shell, oh-my-zsh with autosuggestions, syntax highlighting, fzf history
   search and completions, fzf-tab (Tab opens an fzf list with directory
   previews), the modern CLI tools (ripgrep, ag, fd, bat, eza, zoxide, fzf,
   delta, direnv, glow) turned on with keys and aliases (z, fzf keys, direnv
   with a quiet `direnv.toml` that loads `.env` files too,
   eza/bat aliases, a shared Terraform/OpenTofu provider cache, kubecolor;
   oh-my-zsh's `gcm` checks out the main branch and pulls it too)
   through `~/.config/yardo/shell.sh` (sourced from yardo's zsh setup and
   `.bashrc` too), and man pages + tldr. It asks for the prompt: Powerlevel10k (ready
   in a one-line lean style with the OS icon, time and Nerd Font icons;
   needs a Nerd Font in your terminal; `p10k configure` restyles it, and an
   existing `~/.p10k.zsh` is kept) or Starship (one line;
   `~/.config/starship.toml`, kept if you have one). zsh's plugins follow
   what's installed: git, wd, sudo, extract, fzf history search and the
   terraform and opentofu aliases (`tfp`, `tfa`, … even before a project's
   `.tool-versions` brings the tool in) always, and aws, kubectl, kubectx,
   helm, docker, gh, mise, rust and golang whenever the tool is on PATH, so
   a tool added later completes in the next shell. Tools without an
   oh-my-zsh plugin (k9s, stern, just, task, uv, terragrunt, vault,
   packer, …) get Tab completion from their own scripts, cached in
   `~/.cache/yardo/zsh-completions` and refreshed only when the tool is
   upgraded. Also: Neovim (latest, from mise) with a curated
   `~/.config/nvim/init.lua` and plugins (fuzzy finding, a file browser,
   git signs, language servers through `:Mason`, completion; space ?
   lists the keys, and space then a pause shows what follows; `nvim`
   alone opens the directory; space / finds text in files below the
   directory, as typed, slashes and all, as IntelliJ does, without
   `.terraform`, `node_modules`, `.venv` and the like, comment lines last;
   space s lists what the file declares (Terraform's blocks), space S
   finds one in the project, space R replaces in files with every change
   shown first; Terraform and Go are formatted on save; under space g:
   blame (b, B for the whole file), the file's history (h), a diff with
   the last commit (d; from the file browser, the branch's changes since
   the default branch, or the last commit on it), changed files (c), stage (s) or undo (u) a
   change, and the link to the line on GitHub, GitLab or Bitbucket (y); `sudo nvim FILE` edits through sudoedit, with
   your config), tmux (with `~/.tmux.conf`: mouse, splits, 50k history),
   zellij, mosh. Over SSH, `y` in Neovim or Vim and a mouse drag in tmux
   copy to your laptop's clipboard (OSC 52; Vim through
   `~/.vim/plugin/yardo-clipboard.vim`, your `~/.vimrc` untouched);
   iTerm2 lets that through once you allow it, on the laptop:
   `defaults write com.googlecode.iterm2 AllowClipboardAccess -bool true`,
   then quit and reopen iTerm2 (Ghostty, kitty, WezTerm and Alacritty
   need nothing; Terminal.app can't). `.zshrc` stays yours; the
   Neovim and tmux files replace yours, keeping the old ones as `.orig`; keep your
   own lines in the local files instead (see [Your own
   settings](#your-own-settings)).

   **ssh in, and you're in your session.** Over ssh, the shell attaches to
   your running tmux or zellij session, or starts one, so a dropped
   connection loses nothing: ssh in again and you're back where you were.
   The first time, with both installed, one line asks: `t` tmux, `z`
   zellij, `n` never (any other key: not now). Detaching leaves you in the
   plain shell, still connected; if tmux or zellij can't start, you get
   the plain shell and a line saying so. Nothing starts inside tmux or
   zellij, for `ssh vm command`, scp, rsync or git, on the console, or in
   an editor's terminal (VS Code, Cursor, JetBrains). Skip it once with
   `ssh -t vm YARDO_SESSION=off zsh`; for good, or to change your answer,
   Settings → **Session on login** (tmux, zellij, ask, off), or
   `sessions = "off"` in a profile. **Shell helpers**, in
   `~/.config/yardo/helpers.sh` (zsh and bash): `git-make-branch
   <ticket>`, `recent_branches`, `fzf-git-checkout`,
   `default_branch_git`; `kev`, `kgn`, `kdn`, `kgpres`, `sternf`, `keit`,
   `kgpf`, `kdebug` (a throwaway netshoot pod), `kgnami`,
   `k8s_config_switch` (a menu of the kubeconfigs in `~/.kube`, then
   the picked one's contexts), `k8s_pods_restarted_pods_stats`,
   `k8s_node_terminate` and `k8s_delete_ns` (both ask first); `tfreset` (Tab completes
   the workspaces of the `*.tfvars` here), `tftargets`, `tfat`, `tfpt` (`-target`s picked
   with fzf, Tab on `tfa -target`, or every resource and module a file declares:
   `tfat network.tf -var-file=dev.tfvars`; `tfatg`, `tfptg`: what the branch changed,
   or commits picked from the last 10 that touched the directory or its modules;
   a changed `.yaml`, `.tpl`, `.json`, … here targets the blocks that name it, directly
   or through a local or data source);
   `tfa`, `tfp`, `tfd`, `tfat`, `tfpt`, `tfatg`, `tfptg` add the `.tfvars` here when
   no `-var-file` is given (several: picked, the workspace's first), and Tab completes
   them as the terraform command they run (`tfa -var-file=<Tab>`),
   `tf-format`, `tfl`; `aws-list-rds`, `aws-ec2-list`, `ec2ctl`; `openssl_connect`, `openssl_info_text`.
9. **System → System (root):** etckeeper, admin and debug tools (dig, mtr, tcpdump,
   iperf3, nmap, strace, htop, btop, ncdu, …), NFS/SMB clients.
10. **System → Connectivity (root):** Tailscale and NetBird (log in from
   their details: enter on the row), and the OpenVPN and WireGuard
   clients, connecting this machine to a VPN elsewhere. `~/designs` (what
   agents make with SolidCraft) on your laptop, over Samba (Finder,
   Windows: `smb://<host>/designs`, you only, the password in
   `~/.config/yardo/smb-password`) or NFS (mount it on a Mac or Linux);
   never ticked by default, and either is let in only from this machine
   and the VPNs, whatever the gateway's access. Removing one stops the
   share; `~/designs` and its files stay. yardo no longer
   sets up VPN servers, the Docker API over TLS or k3s: a machine that
   has one keeps it running, and yardo says once how to stop it.

### Configuring it

1. **Who can reach this machine** (on Network): who can reach the MCP gateway,
   containers' published ports (any network, Docker's way; local and your
   VPNs; or local only), each a row of choices.
2. **Git & SSH:** git name, email, your SSH key and defaults as one item,
   with lazygit (rebase on pull, push sets upstream, delta diffs, aliases,
   a global ignore file); one item per git host (GitHub with act to run
   Actions locally, GitLab with glab, for gitlab.com or your own host,
   Bitbucket), all reached over your SSH key; commit signing with SSH,
   global git ignores in
   `~/.config/git/ignore` (`.claude/`, `.python-version`, `.env` and
   `.env.*` but examples, `.envrc`, `.venv/`, `.terraform*` and local state,
   `node_modules/`, Go coverage and `go.work`, caches, editor files; yardo
   keeps them as a block at the
   top and leaves your own lines below it alone), and your dotfiles repo:
   cloned to `~/.dotfiles` (pulled on later runs), then its `install.sh`,
   `bootstrap.sh` or `setup.sh`, or else `stow` for each top-level
   directory. It runs after everything else, so your files win (`[dotfiles]
   repo = "…"` in a personal profile).
3. **Agents:** one item for a `CLAUDE.md` / `AGENTS.md` describing the VM and settings for
   agents left to run unattended (Claude Code may not force-push, sudo, or
   read `~/.mcp`, `~/.ssh`, the agent keys, `~/.aws`, `~/.kube`, gh's,
   Docker's or git's stored credentials; Codex asks first and works in
   a sandbox; OpenCode is denied the same commands and reads; all are
   told never to rewrite pushed history; merged
   into your settings, not replacing them), agent API keys (Anthropic,
   OpenAI, Gemini), and MCP servers on the MCPJungle gateway (GitHub,
   Jira, Confluence, Bitbucket, Linear, Slack, Figma; Postgres, MySQL,
   Supabase, OpenSearch; Cloudflare (the whole API, with an API token);
   UniFi (your home network's controller, read-only unless you allow);
   Rundeck (4.x and newer, its version picked; jobs, executions and nodes;
   it runs jobs, as its token allows);
   AWS (AWS's managed AWS MCP Server, through its SigV4 proxy, signing
   with a profile of the AWS CLI's: adding or editing
   it lists your `~/.aws` profiles, checks the one you pick (an SSO login
   run out is renewed there and then, `aws sso login --use-device-code`)
   and asks whether the agent may call AWS APIs. New guided setups
   default to AWS documentation only. Opting in lets the agent use the
   profile's permissions. When editing, the prompt keeps API access
   selected for a verified, unchanged profile that already allowed it.
   The server screen shows access, profile, account and SSO login
   (until when, or that it
   ran out, with the `aws-sso login` to run, which Needs you says too);
   one server signs in as one account, whatever the shell's profile:
   `sudo yardo mcp aws [PROFILE…]` adds an `aws-<profile>` server for
   each (a list when none is named; read-only roles marked recommended,
   admin ones warned, never refused); it reads `~/.aws` read-only, as
   you, but writes `~/.aws/sso/cache` and `~/.aws/cli/cache`, so an SSO
   login that refreshes itself goes on working and EKS's `aws eks
   get-token` can cache the role credentials it gets; after you log in again (`aws-sso login` or
   `aws sso login`) a watch (`yardo-aws-login@<user>.path`) restarts,
   within seconds, the AWS servers and the Kubernetes ones whose EKS
   clusters sign in with that login, those that failed or lived through
   its running out only (a refresh restarts nothing); it replaces
   the retired AWS API server, `aws-api`, which a
   machine set up before shows as retired, to delete), Azure, Kubernetes,
   Docker, Grafana, Jenkins;
   Playwright, context7; SolidCraft, a parametric CAD whose STL, STEP and
   3MF land in `~/designs` (no image of its own: one is built here from its
   newest release, checked against the release's checksums; it runs with
   no network and writes only there, as you); …; read-only where the server allows it (Postgres
   in restricted mode, OpenSearch with writes off, Slack's read tools only,
   Grafana, Azure, MySQL and Kubernetes read-only; each server's settings
   say how to let it write), no usage reports, and
   Docker is root on the machine), added to
   Claude Code, Codex, Gemini CLI, OpenCode and Goose. The gateway can be
   reached from local only; from local and your VPNs
   (Tailscale, NetBird, WireGuard, OpenVPN: it listens everywhere, and
   yardo's firewall lets its port in on those interfaces only, so a VPN
   that comes up later needs nothing redone); from the internet, at a
   domain name (Caddy, from its own apt repository, serves it over HTTPS
   with an automatic certificate and passes requests to the gateway on
   loopback; fail2ban bans addresses that keep failing its token; point
   the name's DNS here and open TCP 80 and 443); or from everywhere, plain
   HTTP. Beyond this machine it needs a token
   (MCPJungle's enterprise mode): yardo makes the admin token (kept in
   `~/.mcp`, the gateway user's) and one for the agents on the VM, wired
   into them, and one for your computer, in `~/.mcp/clients/client.token`
   (read it with `sudo cat`; the home's Connection says where). More
   computers: Connect's **n** (or `mcp-sync client <name>`), sent as
   `Authorization: Bearer <token>`; **d** there revokes one. Neither shows a token: it goes to
   `~/.mcp/clients/<name>.token`. Your
   computer only ever talks to the gateway: the servers' own tokens
   (GitHub, Jira…) stay on this machine. On this machine only, there
   are no tokens: anything on the VM can use the gateway.
   **The servers** are the menu's **MCP servers**: each one you have, by
   name and type (`jira-work` · jira), with how it is (ready, needs
   `JIRA_API_TOKEN`, didn't register), and the ones found in `~/.mcp` that
   yardo didn't make. **Space turns one off** (or on): it stays
   registered with its settings, but the gateway hides its tools from
   every client, so they're not in your agents' context or within their
   reach; **All servers**, above them, turns them all off and back on,
   each as you left it. A server that's off doesn't ask for anything on
   the home. New agent sessions see the change. It keeps tools out of
   everyday sessions; it isn't a lock (an agent with sudo can turn one
   back on). Enter on one edits its settings (a form, then it
   registers), opens its settings file (`~/.mcp/<name>/env` in your
   editor, every option), renames it (its
   settings move with it) or deletes it (off the gateway, with its
   settings). **Add a server** shows the catalog, the popular ones first,
   each with how many you have (`✓ 2`); type to search it (`aws`,
   `search`), Esc clears. The first server of a kind is named after it
   (`github`) and added at once. One you have already shows yours first,
   each with the AWS profile or Kubernetes context it signs in with, and
   the ones none uses yet (the naming screen shows them as a table too),
   then **+ Add another**, named after an AWS profile or Kubernetes context
   no server uses yet (`aws-production`, `k8s-staging`; type over it, or
   `work` makes it `jira-work`), and that profile or context is chosen
   for it next. Once the run has made its env, a form asks for its
   values, each with how to get it: tokens typed without echo (one set
   already is kept unless you type over it), addresses checked, the
   options behind **Advanced settings**. A required value left empty asks
   whether to go back (what you typed is kept) or finish later; Esc leaves
   the file as it was. Registered doesn't mean signed in: a server's token
   or login is checked on its first call. Adding tools doesn't ask about
   MCP servers. Whatever you change through yardo registers right after,
   and it says how that went (or why not, on the server's screen, with Try
   again). yardo keeps watch: opening it registers servers whose settings
   changed since. From the shell: `sudo yardo mcp` (the screen),
   `sudo yardo mcp edit <name>` (`--file`: the editor), `sudo yardo mcp sync`,
   `sudo yardo mcp update`, `sudo yardo mcp status`,
   `sudo yardo mcp off|on [<name>…]` (no name: all of them),
   `sudo yardo mcp restart [<name>…]`. **Versions**: yardo pins none, so
   none it ships is outdated. A run, once a day (Fix and `sudo yardo mcp
   update` at once), moves each server to what's newest, each image and
   package looked up once however many servers share it: its image's tag pulled and its digest
   kept, its npx/uvx package's newest version on npm or PyPI, both in
   `~/.mcp/<name>/.resolved`. Between runs a server runs exactly that, and
   its row says which (`2.2.0 · sha256:abc1234`); a registry that can't be
   reached leaves it as it was. A newer image that doesn't work with what
   the server talks to isn't taken either: Rundeck's lists your projects
   first, at the API version your Rundeck's version picked, and keeps the
   image it has unless that answers 200. A server added from elsewhere runs the
   digest you approved until you update it (`sudo yardo addons update`). **Restart** (`r` on
   the list, or Restart it on a server's screen; on All servers, every
   one) starts a server afresh: it's taken off the gateway, its Docker
   containers are removed, and it registers again as it was (one off
   stays off). The gateway runs each with `--rm`, but a session it drops
   leaves its container running; restarting all removes those too, and
   deleting or renaming a server removes its own. yardo spots those
   **orphaned containers** without restarting anything: a server's
   container that no `docker run` of the gateway's accounts for (none
   started when it was made), older than two minutes. Home marks MCP
   servers and says how many; on MCP servers, `c` (or a click on that
   line) removes just them, and `sudo yardo mcp status` says so too
   (`sudo yardo mcp cleanup` from the shell). A profile lists another instance as
   `"grafana:prod"` in `[mcp] servers`.
   **Logins you already have** fill in what's empty, so a token isn't
   typed twice: GitHub (github.com) gets gh's token after `gh auth login`,
   and `jira` and `confluence` get jiractl's server, user and token after
   `jiractl configure` (Confluence's URL only on Atlassian Cloud;
   `jira-work` and other instances are other accounts, so not those).
   yardo marks each key it filled (`# yardo fills KEY from gh`) and keeps
   it current on every run; delete that line to keep a value as it is. A
   token you put in yourself is never replaced: gh's token reaches all you
   can, so put a fine-grained one there to narrow it.
   **Agent skills** (on by default): yardo's `git-commits`,
   `git-branches`, `pr-descriptions`, `jira-tickets` and `jira-workflow` skills, in `~/.agents/skills`
   (Codex, Gemini CLI, OpenCode, Goose, pi, omp) and `~/.claude/skills`
   (Claude Code): short commit messages that say why, branches named
   `DEVOPS-142-short-description` (the Jira key first, when there's one;
   a project's own convention wins: its docs, its recent branches, or a
   prefix kept with `git config yardo.branchPrefix tech/`, per repo or
   `--global`; `git-make-branch` names them the same), a PR description
   that's a note to the reviewer, and tickets a teammate would write: a
   title, one to three plain sentences, and three to five acceptance
   criteria, each checkable (required), under a hundred words.
   `jira-workflow` moves your issues along: a new one gets the title
   prefix the project uses (`[Devops]`, `[AWS]`, `[Alice/AWS]`, learned
   from its recent issues; asked when unsure) and is shown before it's
   made; starting one puts it in the active sprint, assigns it to you,
   asks for an estimate when it has none and takes it In Progress;
   finishing one checks its pull requests are merged and moves it to
   review or testing (Done only when you say). It uses the agent's Jira
   MCP tools, or Jira's API with `JIRA_URL`, `JIRA_USERNAME` and
   `JIRA_API_TOKEN` (the environment, `~/.config/jira-workflow/env`, or
   the Jira MCP server's settings), and keeps what it learns of your Jira
   (boards, fields, transitions) in `~/.config/jira-workflow/notes.md`. yardo
   updates only the copies it wrote; one you edit stays yours. **No
   agent's name on commits** (on every machine, not something to untick):
   Claude Code's `attribution` setting is off, the agents' notes say so,
   and on Git 2.54+ a global commit-msg hook (config-based, so your repos'
   own hooks still run) drops any coding agent's `Co-authored-by` and
   "Generated with" lines (Claude, Codex, Cursor, Gemini, OpenCode, Goose,
   Aider, Copilot, Amp, …), never a person's (older
   git on Ubuntu is upgraded from the git-core PPA first). Codex
   takes it from your ChatGPT account: turn commit attribution off there.
   **Community skills** (off by default), shipped inside yardo at pinned
   commits with their licences: superpowers' `systematic-debugging` and
   `verification-before-completion`, Matt Pocock's `tdd` and `grill-me`,
   Sentry's `find-bugs`, `humanizer`, and Anthropic's `skill-creator` and
   `webapp-testing`. Nothing is fetched on the VM; `scripts/update-skills`
   re-vendors them (`internal/assets/skills.lock.toml`).
   **Archify** (off by default; needs Web pages and Node): the
   [archify](https://archify.si) skill (Apache-2.0) turns a plan, system or
   repo into an interactive HTML diagram or explainer. It's 23 MB, too big
   to ship inside yardo, so yardo downloads its folder from GitHub at the
   commit in `skills.lock.toml`, checks every file against that commit and
   the whole against the lock's hash, and only then puts it in
   `~/.claude/skills` and `~/.agents/skills`, like the community skills
   (no `npx`, nothing newer than what was reviewed). An Archify installed
   before by its own installer isn't yardo's, so it's left as it is:
   delete both folders and apply Archify again to have the pinned one.
   yardo never writes a skill through a link: if `~/.agents/skills`, a
   skill's folder or a file in it is a link, that place is skipped and
   the run says so. Skill names must be lowercase letters, digits and
   hyphens.
   **Turning skills off**: Agents › Skills lists every skill in
   either folder (yardo's, yardo's but edited, or not yardo's), and space
   on one, or on All skills, marks it off or on; `a` applies. From a shell:
   `sudo yardo skills` lists them, `sudo yardo skills off|on [<skill>…]`
   switches them (no name: all). Off moves a skill's folders, as they are,
   to `~/.local/share/yardo/skills-off/{claude,agents}/`, out of every
   agent's reach, and on puts them back; new agent sessions see the change.
   A skill that's off stays off through yardo runs and profiles: an update
   of yardo's goes to the copy held off. While all are off, a skill that
   appears is moved off too, and all back on returns each skill to what
   you chose for it. If another copy of the same name was put in a skills
   folder meanwhile, turning it on leaves both and says which is in the way.
   **Skills and MCP servers from elsewhere** are held and checked before
   they're installed. `n` on Agents › Skills, or `sudo yardo skills add
   owner/repo[/path][@ref]`, fetches a GitHub repository at a fixed
   commit; MCP servers › Add › Custom, or `sudo yardo mcp add
   <image | https URL | spec file>`, pulls an image by its digest (never
   creating a container) or takes a URL or a spec. An image you built
   here (`docker build -t my-mcp:dev .`; yardo doesn't clone or build) is
   used as it is, by its ID, never pulled: `sudo yardo mcp add` with
   nothing after it lists the images here, newest first, to pick by
   typing part of the name; once it's installed its settings file opens
   in your editor (KEY=value: its addresses, tokens…, the image's own
   defaults listed, commented), and it starts with them. Rebuild the
   same tag and it shows as an update, reviewed like any other
   (`sudo yardo addons update my-mcp`). Each is held in
   `/var/lib/yardo/quarantine`, which only root reads, and checked:
   yardo's own rules (programs, archives, links, hidden Unicode, hooks
   and tool grants in a skill's frontmatter, Docker options beyond a short
   list, MOUNT_AWS, piping a download to a shell, your secrets' paths) and
   [skill-veil](https://github.com/seifreed/skill-veil), a pinned
   scanner run as nobody with no network. Its review opens at once:
   what it can do (worked out from its own code: the programs it runs,
   the hosts it contacts, what it reads and writes, what it does as the
   agent), the few things to look at, numbered, what each check read and
   what it didn't, and the rest as notes folded by kind. ←→ go along
   Summary, Findings (each by file and line, its code beside it, enter
   opens it read only in your editor), Changes (an update's) and Files
   (by role, with where it's held). `i` installs, listing what you're
   OK-ing; `x` fixes yardo's copy (drops a file or a Docker option) and
   checks it all again; `r` rescans; `d` declines (its files and a pulled
   image go); esc leaves it held, and enter on its row (on Skills, MCP
   servers, or Needs you) reviews it again. A blocked one can't be
   installed as it is; one that needs your OK wants its name typed. On
   the command line, `sudo yardo addons` lists what's held and what was
   approved; `sudo yardo addons review <name>` shows the review (printed
   when it isn't on a terminal, or with `--plain`: exit 2 needs your OK,
   3 can't be installed as it is), and `addons install <name> [--ok
   <name>]`, `addons fix <name> <fix>`, `addons rescan <name>
   [--careful]` and `addons decline <name>` decide. With `--yes`, only
   an add-on with nothing to look at installs, a line each; the rest stay
   held. Installed, it's recorded with its source, pin and findings, and
   what you OK'd: an update shows only what's new since; mcp-sync
   registers a server from elsewhere only while its spec is the one you
   approved, and a skill reads as checked on Agents › Skills. Check it, on
   a skill another tool put there, turns it off while a copy is checked.
   Then Claude reads it: `claude -p` with your own Claude Code login (no
   API key; it uses your plan, a cent or so on the quick model), as you,
   from an empty folder, with no tools, no MCP servers, no skills and none
   of your hooks or settings, the add-on given on its input. It reads each
   text file (up to 32 KB each, about 150 KB in all; the report names any
   it didn't read in full) and, for a Docker server, the `docker run`
   yardo would use, the image's settings and, when the image names its
   GitHub source, its Dockerfile and README at that version, but never
   the program inside the image. Its findings are marked claude: one of
   harm needs your typed OK, and it can only add to the other checks,
   never clear them. Its answer must come back in a fixed form with the
   run's marker, naming files and lines that exist, or it doesn't count.
   Logged out, too old, or slower than 90 s, the report says Not checked
   by AI, and why. When it finds nothing, the report says Claude read it
   and found nothing harmful, and that it can miss things and be fooled.
   esc stops Claude's reading (the review says Not checked by AI); `c`
   reads it again with the larger model. A review is kept by content, so the same add-on isn't
   read twice. `scripts/review-eval` runs it on test skills.
   **Updates** are offered, never applied: when a skill's branch or tag
   moves, or a server image's tag points to a new digest (looked for at
   most once an hour, nothing pulled), its row reads update available.
   Update it, or `sudo yardo addons update [<name>…] [--yes]`
   (`sudo yardo addons outdated` lists them), fetches the new version into
   the holding area and checks it like an install; Changes says what it
   can do now that it couldn't, what's new since you approved it, and the
   files added, changed and removed, each with its full diff, and Claude is given the
   diff and every new or changed script in full. The approved version
   stays installed until you approve the update; declined, it stays as it
   was. A commit or digest you pinned is never outdated. yardo keeps a
   copy of each approved version in `/var/lib/yardo/approved`: a checked
   skill edited since (by you, or an agent) reads changed since checked,
   with Restore it (the approved files back; `sudo yardo skills restore
   <skill>`) or Check it again (these files, approved). A remote server's tools (names, descriptions,
   inputs) are recorded once it registers; if they change, mcp-sync turns
   it off until you check them again (`sudo yardo addons recheck
   <server>`).
   **Every Docker MCP server runs with limits**: no capabilities, no new
   privileges, a read-only root with a 256 MB scratch `/tmp` (HOME is
   there), 256 processes, 1 GB of memory, and nobody as its user (unless
   it mounts `~/.aws` or `~/.kube`, which run as you). A catalog spec
   names any it goes without in `LIMITS` (`writable`, `root-user`, `caps`,
   `new-privileges`, `pids`, `memory`), with a comment saying why; a
   server from elsewhere can't go without any, and has no network unless
   its approved spec says `NETWORK=1`. `sudo yardo mcp restart` starts
   running servers afresh with them.
   Not checked: an image's own files, and anything a skill or server
   fetches when it runs; the checks stop simple attacks, not a careful
   one.
4. **System → Pages & inbox**, next to Connectivity's NFS and SMB shares;
   tick or untick either any time and run to set it up or take it away.
   **Web pages** (off by default): `~/pages` served over HTTP by Caddy
   (as you, `yardo-pages@you`, port 9080, from `/etc/yardo/pages/Caddyfile`;
   a file list at `/`; Caddy's own port-80 server stays off), so the HTML agents make
   (diagrams, reports) opens on your laptop. It's reached as the MCP gateway is
   (Settings › MCP gateway and web pages): this machine only (the home
   shows the `ssh -N -L` tunnel), your VPNs (yardo's firewall keeps the
   rest out), the internet under the gateway's domain (`/pages/`, user
   `pages`, password in `~/.config/yardo/pages-password`) or everywhere.
   `pages-url NAME` prints a page's link, at the address your SSH session
   came in at; the `pages` skill has agents save there and end with it.
   **Inbox** (off by default; needs Web pages): the other way, a page at
   `/inbox/` on your pages link (same port and login) where you drop
   files, choose them, or paste a screenshot (⌘V). They land in `~/inbox`
   and the page copies each one's path, to paste into your agent; click
   one to preview it (←/→ for the others, Esc to close). Files older than
   7 days are removed, checked once a day (`--keep DAYS`, 0 for never).
   `yardo inbox serve` runs it as you (`yardo-inbox@you`, on loopback,
   port 10080), Caddy passes `/inbox/` to it, and Claude Code's
   `CLAUDE.md` and Codex's `AGENTS.md` get a Screenshots section, so "my
   last screenshot" means the newest file there. Its link is on the
   home's Connection panel, in Connect and in `yardo connect`.
   Removing it leaves `~/inbox` as it is.
5. **VPN logins** (in Tailscale's and NetBird's rows): the Tailscale login (an auth key, or `sudo tailscale
   up` later), the NetBird login (a setup key, on NetBird's cloud or your
   own management URL, or `sudo netbird up` later).

In a profile, a split item's old id means both halves: `tailscale` and
`mcpjungle` are the configure items, and each pulls in its install item
(`tailscale-install`, `mcpjungle-install`), which a profile can also list
alone. sops + age is no longer an item (the ones installed stay). Merged items' old ids still work in
saved choices: `ctools` is `docker`, `lint` is `devcli`, `gitcfg` is
`gitid`, `lazygit` is `gitid`, `agentsafe` is `agentcfg` and `k3d` is `kind`.

Downloads are pinned: vendor apt keys are checked against their
fingerprints and release binaries against their sha256 before they're
installed. The few vendor installers that change in place (Tailscale,
Ollama, krew, omp, Neovim's plugins) can't be pinned; `~/yardo.txt`
lists the installed ones under "Installed without a pinned checksum", with
why. A `catalog.d` item that downloads must do the same (`sha256`, or
`unverified = "why"`), or yardo refuses to load it.

When you press a and confirm, it asks every typed question in one place:
git name and email, timezone, and the credentials of
the items you added, then installs. To change an answer later (git name
and email, the zsh prompt, the dotfiles repo, the MCP servers), press enter
on the item and choose Change: yardo asks again and applies just that item. `~/yardo.txt` lists everything installed so far,
grouped by how it was installed, with how to update or remove it.

### Your own settings

`~/.zshrc` is yours. yardo keeps one small marked block at its top,
which loads yardo's zsh setup (`~/.config/yardo/zshrc`: oh-my-zsh, the
plugins, the prompt), and never touches another line. Add aliases,
exports and tools' install lines below the block: they stay through every
run, and they load after yardo's setup, so yours win. If you delete the
block, the next run puts it back on top. On a machine set up by an older
yardo, the first run saves the `.zshrc` it wrote as
`~/.zshrc.before-yardo-split` and says so: copy any lines you'd added
there into `.zshrc`.

yardo rewrites `~/.config/nvim/init.lua`, `.tmux.conf` and
`~/.config/yardo/shell.sh` on a re-run, so lines you add to them are
lost (your first version of each is kept once, as `.orig`). Put your own
settings in these files instead. yardo never creates or changes
them, and the files it writes source them last, so yours win:

| File | Read by |
| --- | --- |
| `~/.zshrc.local` | zsh (end of yardo's zsh setup, still read) |
| `~/.config/yardo/local.sh` | zsh and bash (end of `shell.sh`) |
| `~/.tmux.local.conf` | tmux (end of `.tmux.conf`) |
| `~/.config/nvim/local.lua` | Neovim (end of `init.lua`) |

For example, `echo 'export KUBECONFIG=~/.kube/work' >> ~/.config/yardo/local.sh`
survives `sudo yardo --yes`.

### Credentials

yardo never stores or ships a credential. An item that needs one
(agent API keys, MCP server keys, a GitHub token) asks for it once and writes it straight into that tool's own
config file, readable only by you (0600). The agent keys are optional:
Claude Code, Codex and Gemini can each log in by themselves instead. Leave a value empty, or run with
`--yes`, and the file is still written, with each key left empty and a
comment saying where to get it. Either way, `~/yardo.txt` ends with
**Secrets to fill in**: one line per value still missing, with its file,
the key, where to get it, and the command that applies it (`mcp-sync`,
…). The run ends with how many are missing.

| Item | File |
|---|---|
| Agent API keys | `~/.config/yardo/agent.env`, exported by interactive shells only (not services or cron) |
| MCP servers | `~/.mcp/<name>/env`, owned by the gateway's user: `sudo yardo mcp edit <name>` (it registers it after) |

Each user's MCPJungle gateway runs as a system user of its own,
`mcp-<you>`, which owns `~/.mcp`: a coding agent running as you can use the
MCP servers through the gateway but can't read their tokens. `mcp-sync` and
`mcp-sync edit <name>` switch to that user through sudo for you. This only
holds while the agent can't get root: with passwordless sudo (the default
for the VM's user) or membership of the docker group, it can; the
"Set up agents for this VM" item denies Claude Code sudo.

`sudo yardo --yes` never waits for input: a step that would (`tailscale
up` without a key) leaves a note naming the command to run instead.

**Git and SSH.** The Git item asks your name and email and sets them
globally. Adding GitHub, GitLab or Bitbucket asks for its SSH key, on one
page: **Make a new key** (ed25519, at `~/.ssh/identities/<github|gitlab|bitbucket>`,
shown with where to add it), **Use a key on this machine** (one of your
private keys under `~/.ssh`, left where it is), **Paste a key** (saved to
`~/.ssh/identities/<host>`), or **No key here** (a forwarded agent, or
HTTPS). A key in `~/.ssh/identities` is never replaced without asking: its
type, fingerprint and comment are shown, with Use it or Replace it (the old
one is moved to `<host>.old-<date>`). Change a host's key from its settings.
`--yes` and profiles ask nothing: a new host gets `~/.ssh/identities/<host>`,
made when missing. A machine set up by an earlier yardo keeps the key it
uses (`~/.ssh/id_ed25519`, `~/.ssh/<host>`, a sent key, or an agent).

yardo's SSH settings are in a file of their own, `~/.ssh/config.d/yardo-git`,
which one `Include` line at the top of `~/.ssh/config` brings in; nothing
else in your config changes (an earlier yardo's block there is moved out).
A git host your own `~/.ssh/config` sets (`Host github.com`, say) is left to
you, and yardo says so. Bitbucket is reached at `ssh.bitbucket.org` (remotes
naming `bitbucket.org` keep working), and GitHub's and Bitbucket's host keys
come from their published lists, not a first-use scan. **Accept new hosts'
SSH keys** (Settings, off by default; `ssh_accept_new = true` in a profile)
has ssh trust a host it hasn't seen before without the fingerprint prompt,
still refusing a changed key; it's in `~/.ssh/config.d/yardo-defaults`,
included at the end of `~/.ssh/config`, so a `StrictHostKeyChecking` of
yours wins. Nothing is uploaded and nothing logs in: run `gh auth login`
yourself when you want gh to. **Sign commits with SSH**
signs commits and tags with the agent's key or the VM's key, uploads it as
a signing key, and writes `~/.config/git/allowed_signers`.

**`sudo yardo forget`** undoes what yardo created, and only
that: the GitHub keys it uploaded, the values in the credential files it
wrote (the keys stay, so a re-run asks again), the gh and Tailscale
logins it made, and the registry logins and `~/.npmrc` block that older
versions made. It lists them and
asks first (`--yes` doesn't), then prints where to revoke the tokens it
can't revoke itself. Run it before you throw a machine away.
Old records without an account use the sole registered user. If several
users share the machine, specify the owner with `sudo yardo forget --user ada`.

Run it again any time to add more. Yardo keeps machine settings and each
account's choices separately in `/var/lib/yardo/yardo.db` (root only) or
`~/Library/Application Support/yardo/yardo.db` on macOS. Credentials stay
in each tool's own files. Use `yardo export` to take a profile elsewhere.

The first command that saves state imports all accounts together, including
their gateway ports, previous results and records for `forget`. Previewing
with `--dry-run` leaves the files alone. After import, editing `system.json`
or `answers.json` has no effect. If import fails, fix the reported input and
retry. To roll back, stop Yardo, back up the closed database and export
current profiles before restoring the previous binary and original files.
The old version sees only pre-import choices and resources. Reconcile later
changes before using it; don't alternate between versions.

`sudo yardo --yes` re-applies everything for every user set up;
`--yes --user ada` only ada's. Several users can share a VM: each gets their
own MCPJungle gateway (`mcpjungle@<user>`, on port 8080, 8081, …), wired into
their own agents.

**History** shows setup and removal results, newest first. Open Settings ›
History, press `/` and enter an item ID to filter (`Enter` on an empty filter
clears it). Use `]` and `[` to page, or `c` to compare live state. From
the terminal, run `sudo yardo history`, `sudo yardo history docker` or
`sudo yardo --user ada history`. On a Mac omit `sudo`.

`sudo yardo diff` checks the machine now. It shows missing or partial
items and version changes since the last successful setup. An unavailable
check is inconclusive. Old records may lack tool versions until the next
setup. A completed comparison exits zero, even if it finds changes.
Command errors exit nonzero. Neither history nor diff changes saved state.

**Git accounts.** The Accounts tab's Git accounts (or `sudo yardo git`) lists your git
accounts, GitHub, GitLab, Bitbucket and hosts of your own, one each: the
SSH key each uses, the commit name and email, and whether the key signs
in. `n` adds one (a new key, one of yours under `~/.ssh`, a pasted one, or
none for a forwarded agent), shows its public key with the page to add it
on, and tests it. In Accounts, Enter opens actions for the selected host.
In the standalone Git list, `e` edits, `k` replaces a key (moving the old
one aside), `d` deletes and Enter tests. A test that doesn't sign in says which
key ssh offered the host (your `~/.ssh/config` may pick another than
yardo's, and then it says so, with the line) and asks what now: **Copy
its public key** (shown, put on your clipboard, with the page to add it
on), **Test again**, **Use another key** (one of yours, a pasted one or
a new one), **Edit ~/.ssh/config** (in your editor, at the host's line)
or go back. Each account's name and email apply to
repositories whose remote is on its host (git 2.36+), so work and home
commits keep their own email.

```sh
sudo yardo git                 # the accounts
sudo yardo git add             # asks the provider, key, name and email
sudo yardo git test github     # exit 1 unless the key signs in
```

**An SSH key for git you send.** Send a private key (a deploy key, or one
on your GitHub, GitLab or Bitbucket account) from your machine:

```sh
ssh ubuntu@web1 'sudo yardo gitkey' < ~/.ssh/deploy_key
ssh ubuntu@web1 'sudo yardo gitkey bitbucket' < ~/.ssh/bitbucket_key
ssh ubuntu@web1 'sudo yardo gitkey --host git.example.com' < ~/.ssh/id_ed25519
```

GitHub's (the default), GitLab's and Bitbucket's key goes to
`~/.ssh/identities/<host>`, as a pasted one does; a key already there is
kept unless you add `--replace` (the old one is moved aside). Another
host's goes to `~/.ssh/yardo_git_key`. `~/.ssh/config.d/yardo-git` points
the host at it, so it works for any repo the key may reach: a deploy key's
one repo, or all of yours for an account key. yardo saves only the hosts,
never the key.

**Your team's own items and MCP servers.** yardo reads extra items from
`/etc/yardo/catalog.d/*.toml` (the catalog's format; see
`internal/catalog/data`) and extra MCP server specs from
`/usr/local/share/mcp-catalog/*.spec`; specs named in that directory's
`.team-files` win over yardo's own of the same name. yardo reads a spec's
fields as `nobody`, with an empty environment, so a spec's commands can't
act as root or see your secrets; `mcp-sync` reads them as the gateway's
user, and `sudo mcp-sync` hands over to the gateway user of whoever ran it
(as plain root it stops). A spec whose `DOCKER_ARGS` would let its
container act on the machine isn't registered, and `sudo yardo mcp
status` says it's refused and why: `--privileged`, a host namespace
(`--network host`, `--pid host`…), `--cap-add`, a device, a published
port, a security option that turns confinement off, or a mount of `/`, a
system folder, the Docker socket or a home (only the server's own
`~/.mcp/<name>` is fine). Those are root on the VM in all but name. yardo's
own Docker, MySQL and Postgres servers need some of that (the socket; the
host's network, to reach a database at 127.0.0.1) and say so in
`HOST_ACCESS`, which counts only in yardo's own specs. A download in an item
must be pinned (`sha256`) or say why it can't be (`unverified = "…"`), or
yardo refuses to load it.

**Away from home, and back.** For a VM on your home network (Proxmox,
say), run a mesh VPN on the VM itself (Tailscale or NetBird, on Tools →
System → VPN logins) and on the laptop, and always use the VM's VPN
address or name (`devbox.<tailnet>.ts.net`, `devbox.netbird.cloud`), at
home too. At home Tailscale finds the
direct path over your LAN, so it's as fast as the LAN; away it goes
through the tunnel. The name and address don't change when the laptop
changes network, so ssh, known_hosts and VS Code Remote-SSH keep one host.
Connect's SSH row (and `yardo connect`) has the name and a ready
`~/.ssh/config` block (one `Host`, `HostKeyAlias`, keep-alives), **c**
copies it; tmux on the VM keeps sessions across sleep. Things to avoid:
- The VM's LAN address: VPN-only services (the MCP gateway, container
  ports) aren't open on it, and it's unreachable away from home.
- A subnet router for the whole home LAN (192.168.0.0/24): traffic arrives
  on the VM's LAN side, where those services are closed, and cafés and
  hotels use the same range. If you need the Proxmox UI, advertise just its
  /32 from a small LXC.
- Port forwards on your router for ssh or the gateway.
- Ephemeral auth keys for VMs (the node is removed once offline). Use a
  tagged auth key: tagged nodes never expire, and a grant like
  `{"src": ["autogroup:member"], "dst": ["tag:devvm"], "ip": ["tcp:22", "tcp:8081"]}`
  limits who reaches them. An untagged VM's key expires after 180 days;
  Network's Tailscale row (and `yardo connect`) says when.
- NetBird: the same with a reusable setup key (not ephemeral) whose
  auto-group, `devvm` say, is in a policy like *laptops → devvm, TCP 22
  and 8081*; a peer that needs approval waits for it in the dashboard
  (yardo says so). Run a self-hosted NetBird on a VPS, not on the home
  network it's meant to reach.
- Two mesh VPNs on the laptop at once (Tailscale and NetBird share
  100.64.0.0/10).

yardo sets Tailscale to accept no subnet routes on the VM and makes you
its operator (`tailscale serve` without sudo), names the NetBird peer
after the machine, and logs in to neither again once the VM is on it;
`sudo yardo forget` logs the VM out of both (a deleted VM stays in your
tailnet or NetBird network otherwise).

**A VPN client on the VM** (the WireGuard or OpenVPN client item, to reach
another network from it) doesn't take the way in: even with a profile that
sends all traffic into the tunnel, replies from the VM's local address and
traffic to the local network go out the way they did before (a routing
table of yardo's, set up each time the tunnel comes up), so ssh over the
LAN still works, and Tailscale and NetBird keep their own routes.

**Network and Connect.** The home's **Connection** panel has the
short version (`ssh vm`, `docker context use vm`, the gateway's URL and
where its token is). The **Network** tab is the machine's side:

- **Networks**: Tailscale and NetBird when installed, each WireGuard and
  OpenVPN client profile (`/etc/wireguard/<name>.conf`,
  `/etc/openvpn/client/<name>.conf`), and the local network, each with
  its state, address and name, and the one your session came in by
  marked *← this session*. **space** stops a network or starts it again
  (`tailscale down`/`up`, `netbird down`/`up`, `systemctl stop`/`start`
  of the profile's unit), in the background, the screen kept; it never
  logs out or deletes anything. A failure says its last line on the row.
  **b** turns a profile's start at boot on or off.
- **The warning.** Stopping or removing the network your ssh session came
  in by (yardo reads `SSH_CONNECTION`) asks first, no by default, and
  names the way back: another address of the machine, or its console.
  Any other network stops without a question. When yardo can't tell
  which network a session came by, every stop warns.
- **Setting up.** Enter on Tailscale or NetBird not set up asks for its
  key and logs in (the login item's run); Tailscale with no key shows its
  login link on the row (**c** copies it) and turns connected once you've
  logged in in a browser. **n** adds a profile: WireGuard or OpenVPN, a
  name (it names the interface: lowercase, 15 at most), and a file on
  the machine or the profile pasted. yardo checks it's a profile of that
  kind (`[Interface]` with a `PrivateKey` and a `[Peer]`; a `remote`
  line) or refuses it, storing nothing; stores it root's only (0600);
  starts it at boot and now; and says whether it connected. One that
  sends all traffic through it says so first. The client is installed
  first when it isn't.
- **Removing.** **d** asks, saying what goes and what stays: Tailscale is
  logged out (the machine stays in the tailnet's admin console until you
  delete it there), NetBird is disconnected and logged out, a profile is
  stopped, taken off boot and its file deleted. `yardo forget` then has
  nothing left to log out.
- **Who can reach this machine**: who reaches the MCP gateway and pages, and
  containers' published ports (any network, Docker's way; local and your
  VPNs; or local only); enter changes one.
- **Keys to add**: a key a run made (a git host's, with where to add it
  and the key alone on a line), until the host reads working on Tools or
  you dismiss it with **d**.

The **Connect** tab is your computer's side:

- **All of it, one script**: `ssh you@vm sudo yardo connect --script >
  yardo-vm.sh`, read it, then `sh yardo-vm.sh` on your computer. It adds
  the Host block, the Docker context and, with claude there, the gateway
  to Claude Code, each once (run it again: it adds nothing). It holds no
  token: it reads it over ssh when it runs.
- **Connect**: SSH (the Host block), Docker (a context over SSH,
  which opens no port and needs no certificate; bind mounts are this
  machine's paths, `-p` ports open here), and with the MCP gateway
  Claude Code (`claude mcp add`), Codex (`~/.codex/config.toml`) and
  other clients (the URL and the header), each with this machine's
  address (its VPN's first), the exact lines and how you sign in. **c**
  copies the row's lines to your computer's clipboard through the terminal
  (OSC 52; through tmux too); with a token, it's read from its file as
  it's copied, never drawn. iTerm2 needs it allowed once (the screen
  says how), Terminal.app can't. When the gateway is this machine's
  only, the rows have the ssh tunnel to use instead.
- **Once per computer**: the iTerm2 clipboard, so copies here (y in
  Neovim, a drag in tmux) reach your computer.
- **Gateway tokens**: a token per client, by name and file, never the
  value. **n** makes one (`mcp-sync client <name>`), **d** revokes one,
  asked first: the gateway refuses it from then on and its file goes
  (`mcp-sync client-rm <name>`).

Tools' VPN details say the same: Log in and Log out there run the same
login and logout. `sudo yardo connect` prints your computer's side as text.

Containers' published ports are
reachable from everywhere, as Docker does it, unless Network › Network
access › "Container ports" keeps them to the VPNs or local only.
yardo's firewall rules are nftables tables of its own in
`/etc/yardo/firewall` (loaded at boot by `yardo-firewall.service`): they
only keep these ports out, and leave Docker's, the VPNs' and anyone
else's rules alone.

**Status.** `sudo yardo status` checks every item you picked, changing
nothing, and lists the ones that aren't right first: `down` (set up, but
its service isn't running), `partial` (some of its steps done),
`missing`, `drifted` (applied by yardo before, not right now), then
values to fill in (a credential left empty: which file,
which key), then `ok`. `--json` prints it for scripts (`"schema": 1`, every
user set up), and each run keeps the latest in
`/var/lib/yardo/status/<user>.json`. `--updates` also asks apt and mise
what's newer (slow: it refreshes apt's lists) and lists it per item; it
never upgrades (`mise up`, `sudo apt upgrade` do; the home looks once a day,
in the background, and its Install updates row opens Tools › Updates,
everything queued).
Each run leaves a copy for you in
`~/.cache/yardo/status.json`: `yardo status` without sudo shows that one,
and how old it is. `sudo yardo` shows the same marks on its screen. `sudo yardo --verify` is the same
check, failing when something is down, partial or missing.

**Profiles.** `sudo yardo export --name team > team.toml` writes the choices on
a VM as a profile: a TOML file of picks and plain settings (git identity,
timezone, MCP servers), never secrets. `sudo yardo --profile team.toml
--yes` applies one (`--profile` repeats, later files win, so a team file and
a personal one combine); a profile can also be an https URL. Without `--yes`, `--profile` shows the plan for review and asks for the
secrets it can't hold; `--dry-run` shows what it would do, changing
nothing. A profile with `name = "team"` (what `export --name team` writes)
is a layer: applying a newer `team` profile replaces the picks the old one
made, and lists the ones it dropped (they stay installed, but aren't
re-applied). An unnamed profile only ever adds picks. `yardo --list` lists
every item's id, for writing `picks` by hand. Picks you
made yourself are never dropped. `user = "ada"` in a profile, or
`--user ada` (which wins), sets up that account, creating it like the VM's
first user (passwordless sudo, same groups) if it doesn't exist.
`yardo export --lock` adds a `[lock]` table with the installed
versions of the picked items' mise tools and apt packages. Applying a
locked profile installs exactly those mise versions, and those apt
versions while the archive still has them (otherwise the current one, with
a note naming the package), so a machine built next month matches.

**Automatic security updates.** Some launchers' cloud-init turns
unattended-upgrades and the apt-daily timers off at boot, since on first boot
they hold the dpkg lock and make installs fail. The "Automatic security
updates" item (System) turns them back on and leaves
`/etc/yardo/auto-upgrades`, which such a cloud-init can check to stand down.

## Development

```sh
task build        # bin/yardo for this machine
task build:linux  # bin/yardo-linux-amd64, -arm64
task build:darwin # bin/yardo-darwin-amd64, -arm64
task test         # go test -race ./...
task lint
HOST=ubuntu@10.0.0.5 task e2e   # every item on a throwaway machine over SSH
```

MCP server specs pin nothing: an image is named by a tag (`:latest`,
`node:lts-slim`) and an `npx`/`uvx` package by its name, or the spec test
fails. mcp-sync resolves them once a day on a run (see MCP servers). Before a
release, drop a server its maker retired and check that a description
saying read-only still is.

The bash part (`internal/assets/yardo.sh`, `picker.py`) still runs the GitHub
login and commit-signing items, and is the fallback on other architectures;
it goes once those are ported to Go (see `openspec/`).

## License

MIT
