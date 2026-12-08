## 1. Catalog

- [x] 1.1 `os` on `catalog.Item` and `catalog.Step`; validation (`linux`, `darwin`; a step's within its item's); `Catalog.For(goos)` filtering items and steps; plan and profiles skip what isn't for this OS. Verify: catalog and plan tests.
- [x] 1.2 `{{os}}` in step templates. Verify: catalog tests.

## 2. Runtime

- [x] 2.1 `internal/paths`: state, log, share and MCP catalog paths per OS; callers moved. Verify: tests.
- [x] 2.2 Executor per OS (`exec_linux.go`, `exec_darwin.go`), `steps.UserCmd` for the `runuser` call sites. Verify: executor tests.
- [x] 2.3 macOS gate (version, not root, brew), no sudo re-exec, `--user` refused, `newEnv` on darwin, legacy bash skipped. Verify: tests.
- [x] 2.4 `brew` step and the runner's brew batch; `sudo -v` before a plan with root steps. Verify: steps and run tests with a fake Exec.

## 3. Items

- [x] 3.1 Mac variants: mise, CLI tools, zsh, git and SSH, languages, cloud, IaC, Kubernetes, agents, agent settings, skills, Docker. Verify: catalog test that no darwin step is apt, apt_repo, systemctl or sysctl.

## 4. Screens

- [x] 4.1 Network and Local settings tabs hidden on a Mac (keys to add too: the run says each new key); Machine panel from sysctl, vm_stat and ps; Services from Docker (yardo's launchd agents join it with the Mac's MCP gateway, macos-mcp-gateway). Verify: ui tests.

## 5. Delivery

- [x] 5.1 GoReleaser darwin builds, `install.sh` darwin branch, `task build:darwin`, CI macOS job, `openspec/config.yaml`, README. Verify: CI; `install.sh` on a Mac.
- [ ] 5.2 On a Mac: `yardo --dry-run`, a profile applied with `--yes`, `--verify`, a second run that changes nothing; Linux e2e unchanged.

## 6. Mac settings

- [x] 6.1 `defaults` step: keys (bool, int, float, string; `{{home}}` filled), as the user, `restart` an app; undo deletes the keys still yardo's. Verify: steps tests (check, apply, global domain, remove keeps a key changed since).
- [x] 6.2 Items on a Mac settings tab and a first-run choice: trackpad, keys, layouts, typing, Dock, Finder, screenshots, iTerm2 (Dynamic Profile, made the default). Mac only: Linux has neither the tab nor the choice. Verify: catalog tests; dry run on a Mac.
- [x] 6.3 An item's remove script runs as the user on a Mac.
- [ ] 6.4 On a Mac: apply them, log out and in (trackpad, key repeat), check ⌥←/⌥→ in a new iTerm2 window; remove the Dock item and see the Dock come back.

## Left for later

- A profile's `[lock]` pins apt and mise versions; Homebrew can't install an old version on demand, so brew steps aren't locked.
- Linux only for now: Tailscale and NetBird, Ollama, omp, DB clients, skill-veil, gitsign and the GitHub login (the bash part), pages and inbox, MCPJungle (macos-mcp-gateway).
- The Updates screen asks apt and mise; brew's outdated formulae aren't listed yet.
