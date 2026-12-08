## 1. Gateway

- [x] 1.1 Catalog: `mcpjungle-install` and `mcpjungle` for both systems; the Mac downloads 0.4.6 (shasum) to `~/.local/bin`; service user, tokens, firewall, Caddy and Docker DNS Linux only; the remove script per OS. Verify: catalog tests.
- [x] 1.2 `launchd.go`: plist, state, ensure (bootstrap once, again when changed, kickstart when stopped). `go:mcpjungle_unit` on a Mac: the agent, the settings mcp-sync reads, `~/.mcp` 0700. Verify: steps tests.
- [x] 1.3 Paths per OS: mcp-sync, mcpjungle, the gateway's settings and approved specs (`paths.MCPEtc`).

## 2. mcp-sync and the CLI

- [x] 2.1 mcp-sync: settings in `~/.config/yardo/mcpjungle`, yardo's `mcpjungle` by path, the home's catalog, `yardo` in messages, the Mac's system folders refused as mounts. Verify: assets tests, `sh -n`.
- [x] 2.2 `yardo mcp` edit and sync call the home's mcp-sync; `aws relogin` runs as the user on a Mac; its watch is a launchd agent.

## 3. On a Mac

- [ ] 3.1 Apply Docker, the gateway and context7; `launchctl print gui/$UID/dev.yardo.mcpjungle` shows it running; `yardo mcp status` says ready; `claude mcp list` shows mcpjungle connected and a tool call works. On Colima and on Docker Desktop or OrbStack.
- [ ] 3.2 An AWS server: `aws sso login` restarts it.
- [ ] 3.3 Remove the gateway: the agents are gone, `~/.mcp` stays.
