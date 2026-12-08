## Why

On a Mac, the agents' MCP servers come from a VM's gateway today, and only when the VM is up and reachable. A gateway on the Mac itself, with its servers in local Docker, keeps the agents working when the VM is down or unreachable, and is what someone without a VM wants anyway.

## What Changes

- MCPJungle and its servers (`mcpjungle-install`, `mcpjungle`) run on a Mac: MCPJungle 0.4.6 (the release Linux pins, checksummed) in `~/.local/bin`, run by a launchd agent (`dev.yardo.mcpjungle`) as the user, on this machine only (127.0.0.1, development mode, no tokens), its log in `~/Library/Logs/yardo-mcpjungle.log`.
- No service user on a Mac: `~/.mcp` (0700) is the user's; the agents' deny rules keep Claude Code and Codex out of it.
- `mcp-sync` and the server catalog in the home (`~/.local/bin/mcp-sync`, `~/.local/share/mcp-catalog`); the gateway's settings and approved specs in `~/.config/yardo/mcpjungle`. `mcp-sync` calls yardo's `mcpjungle` by its path, says `yardo` (not `sudo yardo`) in its messages, and won't mount the Mac's system folders (`/Users`, `/System`, `/Library`, `/Applications`, `/private`, `/Volumes`).
- The AWS login watch is a launchd agent (`dev.yardo.aws-login`, WatchPaths on the SSO cache) running `yardo aws relogin` as the user.
- Linux only still: the service user, tokens and access beyond this machine (VPN, public), the firewall and Caddy, Docker's DNS.

## Capabilities

### New Capabilities
- `yardo-macos-mcp`: the MCP gateway and its servers on a Mac.

### Modified Capabilities

## Impact

- `internal/steps`: new `launchd.go`; `mcp.go` (gateway, files, AWS watch per OS).
- `internal/paths`: `MCPEtc`. `internal/addon` (approved specs' place).
- `internal/assets/mcp-sync`; `internal/catalog/data/80-ai.toml`; the pin check takes `shasum -a 256 -c`.
- `cmd/yardo`: mcp-sync's path, `aws relogin` as the user on a Mac.
