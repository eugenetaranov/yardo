## ADDED Requirements

### Requirement: Gateway on a Mac
On a Mac, the MCPJungle gateway SHALL run as the user under a launchd agent (`dev.yardo.mcpjungle`), started at login and kept running, listening on 127.0.0.1 at the user's port in development mode. Its binary SHALL be the version Linux pins, checksummed, in `~/.local/bin`; mcp-sync SHALL call that binary by its path.

#### Scenario: First run
- **WHEN** Docker and the MCP gateway are picked on a Mac
- **THEN** `~/Library/LaunchAgents/dev.yardo.mcpjungle.plist` is written and loaded, and the run waits until `http://127.0.0.1:<port>` answers

#### Scenario: Stopped
- **WHEN** the agent is loaded but not running
- **THEN** the item checks as not done, and a run starts it (kickstart) without loading it again

#### Scenario: Another mcpjungle on the PATH
- **WHEN** a Homebrew mcpjungle of another version is on the PATH
- **THEN** mcp-sync and the agent still use `~/.local/bin/mcpjungle`

### Requirement: Servers in local Docker
The servers SHALL run in whichever Docker the Mac has (Docker Desktop, OrbStack, Colima): the agent's PATH SHALL reach their `docker`. `~/.mcp` SHALL be the user's, 0700. mcp-sync SHALL refuse a mount of the Mac's system folders or another home.

#### Scenario: A server
- **WHEN** context7 is picked
- **THEN** `~/.mcp/context7/env` is written 0600, mcp-sync registers it, and the agents reach it through the gateway

### Requirement: AWS login watch on a Mac
When an AWS or Kubernetes server needs the SSO cache, a launchd agent (`dev.yardo.aws-login`) SHALL watch it and run `yardo aws relogin` as the user.

#### Scenario: Login
- **WHEN** the user runs `aws sso login`
- **THEN** the servers whose login is valid again restart

### Requirement: Removed
Removing the gateway on a Mac SHALL unload and delete yardo's launchd agents and `~/.local/bin/mcpjungle`; `~/.mcp` stays.

#### Scenario: Remove
- **WHEN** `yardo remove mcpjungle-install` runs on a Mac
- **THEN** `launchctl print gui/<uid>/dev.yardo.mcpjungle` finds nothing, and the servers' settings in `~/.mcp` are still there
