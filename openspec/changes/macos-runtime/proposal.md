## Why

yardo sets up Ubuntu and Debian machines only. A Mac is where most people run their coding agents, and it wants the same thing: run `yardo`, tick tools, agents, MCP servers and skills, and have them installed and configured. The engine (catalog, plan, runner, steps) has no OS in it; what ties yardo to Linux is the OS gate, running as root through `runuser`, apt, systemd and a few fixed paths.

## What Changes

- yardo runs on macOS 13 or later (amd64, arm64), as the user, never as root (Homebrew refuses root). A step that needs root runs through `sudo`, asked for once before the run.
- Catalog items and steps get `os = ["linux", "darwin"]`. An item without it is Linux only, so each item is brought to the Mac on purpose; one not available here is left out of the picker, the baseline and `needs`, and a profile's pick of it is listed as skipped.
- A `brew` step type (formulae, casks, taps), batched into one `brew install` per run as apt is.
- `{{os}}` in step templates (`linux`, `darwin`).
- State, log and share paths per OS: on a Mac `~/Library/Application Support/yardo` and `~/Library/Logs/yardo.log`.
- Mac variants of the everyday items: mise, the CLI tools, zsh, git and SSH, languages, cloud, IaC and Kubernetes CLIs, coding agents, agent settings and skills, Docker (Docker Desktop or OrbStack when there, else Colima).
- The Network and Local settings tabs, the firewall, VPN profiles, system tuning and server hardening stay Linux only.
- Releases ship darwin builds; `install.sh` installs on a Mac without sudo.

## Capabilities

### New Capabilities
- `yardo-macos`: running on macOS, OS-filtered catalog, brew steps, per-OS paths.

### Modified Capabilities

## Impact

- `internal/catalog`: `os` on items and steps, `{{os}}`, filtering.
- `internal/steps`: executor per OS, `brew` step, a `UserCmd` helper for the `runuser` call sites.
- New `internal/paths`; `cmd/yardo` (gate, privilege, paths), `internal/addon`, `internal/assets`, `internal/mcp`.
- `internal/run`: brew batch, `sudo -v` up front.
- `internal/ui`: tabs and panels per OS.
- `.goreleaser.yaml`, `install.sh`, `Taskfile.yml`, CI, `openspec/config.yaml`, README.
