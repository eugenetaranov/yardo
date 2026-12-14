## MODIFIED Requirements

### Requirement: Saved-answer migration
Saved answers SHALL come from SQLite after migration. Before migration, split files SHALL take precedence over a combined v1 `answers.json`, then legacy `answers`. Yardo SHALL never execute or source them. It SHALL decode known `A_*=<%q value>` lines, warn and skip other lines, and map renamed or split values for `--yes`:
- `editors` becomes `editors neovim`
- `shell` becomes `zsh zshcfg p10k`
- `kubectl`, `kubectx`, `helm` and `k9s` become `k8s`
- `yardo` becomes `essentials cli editors tmux zellij`
- `typescript` becomes `node`, and `kotlin` becomes `java`
- `chrony` is dropped, with a note that the clock is the image's (systemd-timesyncd)
- `A_WIRE_CLAUDE=yes` becomes `wire_agents: true`

#### Scenario: Old answers file
- **WHEN** an answers file has `A_PICKS="editors"` and `A_WIRE_CLAUDE=yes`, and `yardo --yes` runs
- **THEN** the plan includes `editors` and `neovim`, mcpjungle is wired into the picked agents, and the choices persist in SQLite

#### Scenario: Tampered legacy file
- **WHEN** the legacy file contains `A_PICKS=cli; touch /tmp/pwned` or a line `touch /tmp/pwned`
- **THEN** `/tmp/pwned` is not created, the unknown line is reported, and no command from the file runs

#### Scenario: Round trip
- **WHEN** a legacy file written by the previous `save_answers` (values with spaces, quotes and non-ASCII names) is converted
- **THEN** every supported non-secret value survives decoding and reload

### Requirement: Per-user state
Yardo SHALL keep machine settings, registered users, MCPJungle ports and each account's picks and settings in separate scopes in one private SQLite database. Combined answers SHALL be split on import. Linux SHALL run `mcpjungle@<user>` per user and wire agents to that user's assigned port. `--yes` without `--user` or a profile SHALL re-apply for every user set up.

#### Scenario: Second user
- **WHEN** yardo runs for `ada` and then for `bob` on the same VM, both with `mcpjungle`
- **THEN** two gateways run on different ports, and re-running for `ada` with `--yes --user ada` doesn't change bob's answers or gateway

### Requirement: The home answers file is untrusted
Yardo SHALL import `~/.config/yardo/answers.json` without following symlinks, refuse it unless it is a regular file owned by that user or root and at most 1 MiB, and ignore system items picked in it with a warning. Ports and the user list SHALL NOT be read from it. Yardo SHALL stop reading and writing this file after import.

#### Scenario: System item in a user file
- **WHEN** a user adds `ufw` to the picks in their home answers before import and root runs `yardo --yes`
- **THEN** ufw is not installed from that pick, and the output warns that the user file can't pick system items

#### Scenario: Symlinked file
- **WHEN** `~/.config/yardo/answers.json` is a symlink to `/etc/shadow` during import
- **THEN** yardo refuses to read it and says why, without showing its contents
