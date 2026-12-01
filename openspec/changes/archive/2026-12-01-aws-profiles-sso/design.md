## Context

- Shell: `internal/assets/conf/aws.sh` defines `aws_profile` (fzf, oh-my-zsh's `asp` when present), installed by the `aws` item (`50-cloud.toml`). `aws-ec2-list` and `aws-list-rds` live in `helpers.sh`.
- `cmd/yardo/awsmcp.go` parses `~/.aws` (`awsProfiles`: kind, region), checks a profile with `aws sts get-caller-identity` as the user, and offers `aws sso login --use-device-code`. `kubemcp.go` and `eks.go` reuse it for EKS kubeconfigs (`execAWSProfile`).
- `mcp-sync` runs Docker servers for `mcp-<user>`; `MOUNT_AWS=1` mounts `~/.aws` at `/aws/.aws:ro`, `HOME=/aws`, as the user's uid. The gateway runs servers `stateful`: one container lives across calls. `mcp-sync restart NAME…` already deregisters, removes the container and registers again. `~/.mcp` belongs to `mcp-<user>`, so nothing the user runs can restart a server.
- Seen on a test VM (2026-11-30): legacy SSO profiles (`sso_start_url` in each profile, no `sso_session`, no refresh token) share one cache file valid about 8h. After it ran out, the running `aws-prod` proxy answered `Unknown tool: aws___run_script`; a proxy started afterwards failed `initialize` with `UnauthorizedSSOTokenError`. Whether a running proxy recovers after a new login is not yet known.
- yardo's prompts (`internal/ui/prompts.go`: `Choose`, `ChooseMany`, `Input`, `Confirm`, on huh) are up/down lists with filtering.

## Goals / Non-Goals

**Goals:**
- One Go implementation of `~/.aws` reading and writing, shared by the shell commands, the AWS and Kubernetes MCP flows and the dashboard.
- Every login works over SSH with no browser on the machine.
- MCP servers recover from a run-out login with no command beyond logging in.

**Non-Goals:**
- Migrating legacy SSO profiles (the user recreates them).
- `credential_process`, web identity and `aws-vault`-style setups: listed as "other", not added or edited.
- One MCP server switching between accounts per call.
- Gating admin roles (warnings only).

## Decisions

### `yardo aws` subcommands as the user; shell functions as wrappers
`yardo aws profile [list|add|edit|rm|use]`, `yardo aws sso [login|status|warn]`, `yardo aws whoami`, run without sudo (yardo already has user-level commands: `connect`). `aws-profile`, `aws-sso`, `aws-whoami` in `aws.sh` call them. Switching needs the current shell's environment, so `yardo aws profile use` prints the profile name on stdout (everything else on stderr/tty) and the `aws-profile` function exports `AWS_PROFILE`/`AWS_DEFAULT_PROFILE` from it; when oh-my-zsh's `asp` exists, the function calls `asp` with it so the prompt follows as today.
*Alternative:* keep it all in shell (awk over INI): no tests, no shared parsing with the MCP flows, and SSO account listing needs the OIDC/portal APIs anyway.

### yardo's prompts, not fzf
The selectors for missing arguments and the profile list use `internal/ui` (huh): up/down, type to filter, multi-select for accounts and roles, a masked input for secrets. The list screen is a small Bubble Tea model with key hints for new / edit / delete / log in / who-am-I. fzf stays installed (other helpers use it) but `aws-profile` no longer needs it. Without a TTY on stdin and stderr, prompts are not shown and the command fails naming the missing argument.
*Alternative:* fzf with `--bind`: preview is nice, but secrets, multi-step wizards and multi-select with per-item names fit huh better, and it's the look of the rest of yardo.

### `internal/awsconf`: an INI editor that keeps the file
A line-based model of `~/.aws/config` and `credentials` (sections with their raw lines, comments and blank lines kept) with operations add section, set key, remove section, rename section (and `source_profile` references). Writes go to a temp file in `~/.aws`, mode 0600, then rename; before any edit or delete, a copy `config.bak-<YYYYMMDD-HHMMSS>`. Kinds: `sso` (`sso_session` or `sso_start_url`), `role` (`role_arn`), `keys` (in credentials), `other` (`credential_process`, `web_identity_token_file`, none).
*Alternative:* `aws configure set`: slow (a Python start each), can't delete or rename sections, can't write `sso-session` sections.

### SSO through the user's AWS CLI
Logging in runs `aws sso login --use-device-code` (`--sso-session NAME`, or `--profile NAME` for a legacy profile) as the user, attached to the terminal: it prints the link with the code in it, which the user clicks in their local terminal, and writes the cache the CLI, boto3 in the containers and `aws eks get-token` all read. `--use-device-code` is always passed: the CLI's default login waits for a browser on the machine itself. Adding SSO profiles then reads the access token from that cache and runs `aws sso list-accounts` and `aws sso list-account-roles --access-token …` to offer accounts and roles. yardo writes no tokens, and needs no AWS SDK.
*Alternative:* the AWS SDK for Go v2 `ssooidc`/`sso` clients, writing the cache itself: only worth it for output the CLI can't give (a QR code, a clipboard copy), which isn't wanted; it would also mean keeping the CLI's cache format in step.

### Expiry warnings from the cache only
`yardo aws sso warn` reads `~/.aws/config` and the cache files' `expiresAt` and prints at most one line; `aws.sh` runs it once per interactive shell. The prompt shows it through starship's `aws` module `expiration_symbol` where possible, else a `custom.aws_sso` module running `yardo aws sso warn --prompt --profile "$AWS_PROFILE"`, which prints a short marker. Both are file reads only; measured target under 20 ms.

### MCP: which servers a login touches
For a user, the AWS servers' `AWS_PROFILE` (in `~/.mcp/<name>/env`, `default` when unset) and the Kubernetes servers' kubeconfig exec profiles (`execAWSProfile`) map to the profile's SSO login (session name or start URL; a role profile follows `source_profile`). `yardo aws servers-for --user U --login L` (root) returns the names; the dashboard and the server screen use the same mapping to show each server's login state.

### What the user's commands know of the servers
`~/.mcp` is `mcp-<user>`'s (0700), so `aws-profile rm` can't read the servers' env. yardo, as root, writes `~/.cache/yardo/aws-servers.json` (the user's, 0600: each AWS or Kubernetes server's name and the AWS profiles it signs in with, no secrets) whenever it syncs the servers or `relogin` runs, beside the status copy it already keeps there. The user's commands read it; without it the warning says to check `sudo yardo mcp status`.

### MCP: recovery by a path unit, restarting only what lived through an expiry
A root systemd unit pair per user, `yardo-aws-login@<user>.path` (`PathChanged=/home/<user>/.aws/sso/cache`) and `.service` running `yardo --user <user> aws relogin`, installed by the MCP servers step when a server mounts `~/.aws`. `relogin` waits 2 s (the cache is written in bursts), then for each login whose cached token is now valid, restarts (`mcp-sync restart`) the servers using it that either fail (`mcp-sync status`) or whose container started before the login's previous `expiresAt` that has passed. A refresh written from inside a working container (new `expiresAt`, container younger than the old one) restarts nothing, so hourly refreshes don't bounce servers. The previous `expiresAt` per login is kept in `/var/lib/yardo/aws-logins/<user>.json`.
*Alternative:* restart at every cache change: bounces working servers each refresh. *Alternative:* a wrapper inside the container that retries: needs changing AWS's image and doesn't help EKS.

### MCP: the cache writable, the rest read-only
`MOUNT_AWS=1` mounts `~/.aws` read-only and `~/.aws/sso/cache` over it read-write (`-v ~/.aws/sso/cache:/aws/.aws/sso/cache`), created 0700 by the user if missing. Refresh writes then land in the user's cache, which the path unit sees (and ignores, by the rule above).

### MCP: "Unknown tool" read as the login
`awsHint`'s check widens: for a server of spec `aws`, an error matching `Unknown tool` counts as a login failure when the server's login is run out by the cache; then the screen and `mcp status` say so. Other "Unknown tool" errors are left as they are.

### Account switching stays per server
`sudo yardo mcp aws [PROFILE…]` adds `aws-<profile>` instances (the existing instance mechanism, `instances` file), with `ChooseMany` when none is named; read-only roles (`ReadOnlyAccess`, `ViewOnlyAccess`, `SecurityAudit`, names containing `ReadOnly`) labelled recommended, admin ones warned (existing `adminRole`). The existing single-profile picker in `askAWS` uses the same list.

## Risks / Trade-offs

- [The CLI's SSO cache format changes] → yardo only reads it, for `expiresAt` and `accessToken`, finding the file by the CLI's naming (sha1 of the session name or start URL) and falling back to scanning the folder for a matching `startUrl`; tests use files the current CLI wrote on a test VM.
- [A running proxy recovers on its own after a login] → Then the restart is merely redundant for those; the rule restarts only servers that lived through an expiry, so the cost is one restart per login.
- [A running proxy stays broken while the cache still looks valid (e.g. revoked session)] → `mcp status` shows failing servers; "Try again" restarts; `relogin` also restarts failing servers on any later login.
- [Writable cache inside the container lets a server's process alter the user's SSO tokens] → It could already read them (the mount is the user's own tokens); the write is limited to that folder. Noted on the server's screen text.
- [Rename/delete breaking kubeconfigs or servers] → Warnings list them; nothing is rewritten outside `~/.aws`.
- [Path units for several users] → One instance per user, named by user; removed with the MCP gateway item.

## Migration Plan

1. Ship with `aws_profile` as a hidden alias; the README says the new names.
2. Existing AWS servers keep their env; the next sync adds the writable cache mount (config changes, so they re-register once).
3. The path unit is installed on the next run for users whose servers mount `~/.aws`.
4. devbox: the user recreates SSO profiles with `aws-profile add` and points servers at them; devbox2: `aws-profile add` (SSO) beside the existing profile, then `sudo yardo mcp aws`.
Rollback: the previous release's `mcp-sync` drops the writable mount on its next sync; `~/.aws` changes are the user's and stay, with backups.

## Open Questions

- Whether a running proxy recovers after a new login without a restart (test on a test VM during phase 3; the design works either way).
- Whether starship's `aws` module can show SSO expiry, or the custom module is needed (checked when wiring the prompt).
