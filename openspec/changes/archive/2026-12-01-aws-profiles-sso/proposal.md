## Why

Adding an AWS account today means editing `~/.aws/config` by hand or running `aws configure sso` once per account and role, and an SSO login that runs out is only noticed when an agent's AWS server starts failing. On a test VM (legacy SSO profiles, one login for four accounts, about 8 hours) a running AWS MCP server then answers "Unknown tool: aws___run_script", which says nothing about the login, and nothing brings it back after `aws sso login`. Machines are reached over SSH with no desktop, so every login has to work without a browser on the machine.

## What Changes

- **`aws-profile`**, one command for the user's AWS profiles: a list with each profile's kind (SSO, role, keys), account, region and SSO expiry, to switch this shell to one; `aws-profile add` (SSO, keys, or a role assumed from another profile), `aws-profile edit`, `aws-profile rm`. SSO profiles are added only here: pick or make an SSO login (start URL, region), log in, pick accounts and roles from what the login can see, and get one profile each, named `<account-name>-<role>`. Existing profiles are never overwritten; edits and deletes keep a backup.
- **Selectors for anything missing**: a command given too few arguments asks with an up/down list (or a prompt for free text) instead of failing.
- **`aws-sso login`** and **`aws-sso status`**: a device-code login that works over SSH (one link, the code already in it, opened in the laptop's browser), and each SSO login with when it runs out.
- **`aws-whoami`**: who the current profile signs in as, with a warning for an admin role.
- **Expiry warnings**: a new shell, `aws-profile` and the prompt say when an SSO login runs out soon or has, read from the SSO cache (no network).
- **BREAKING (shell):** `aws_profile` is renamed `aws-profile`; `aws_profile` stays as a hidden alias for one release. `aws-ec2-list`, `aws-list-rds`, `ec2ctl` and `aws-ssm-connect` keep their names.
- **AWS MCP servers**: still one server per account. Several profiles can be made servers at once (`aws-<profile>`); read-only roles are recommended and admin roles warned about, never refused. A server's screen and the dashboard show its profile, account and SSO expiry. An AWS server failing because its login ran out (including "Unknown tool") is said as a login problem. After a login, the AWS and Kubernetes (EKS) servers that use it are restarted by themselves. `~/.aws` stays read-only in the container except its SSO cache, so a login that can refresh itself does.
- The logic lives in yardo (`yardo aws …`, run as the user, no sudo); the shell commands are thin wrappers.
- No command migrates legacy SSO profiles: the user recreates them with `aws-profile add`.

## Capabilities

### New Capabilities
- `yardo-aws-profiles`: managing the user's AWS CLI profiles from the shell: listing, switching, adding (SSO, keys, role), editing, deleting, who a profile is, selectors for missing arguments, the command names.
- `yardo-aws-sso`: SSO logins on machines without a desktop: SSO logins shared by profiles, device-code login, status and expiry warnings.
- `yardo-aws-mcp`: the AWS MCP servers' accounts: making servers from profiles, role warnings, what a server's screen shows of its login, telling a login that ran out from other failures, and recovering after a login.

### Modified Capabilities
<!-- None: removing AWS tools, the Docker mount rules (MOUNT_AWS stays yardo's own mount) and the zsh plugins keep their requirements. -->

## Impact

- `cmd/yardo`: new `aws` subcommands (profiles, sso, whoami, add-servers); `awsmcp.go`, `kubemcp.go` and `eks.go` move their `~/.aws` parsing into a shared package; the dashboard and the AWS server's screen show login state.
- New `internal/awsconf` (read and write `~/.aws/config` and `credentials`, read the SSO cache).
- `internal/assets/conf/aws.sh` (wrappers, rename, prompt warning), `completions.zsh`, `internal/catalog/data/50-cloud.toml` (labels), `20-shell.toml` text.
- `internal/assets/mcp-sync` (the writable SSO cache mount; restarting servers that use a login); a systemd path unit per user that watches `~/.aws/sso/cache`, with the MCP gateway's steps in `internal/steps/mcp.go`.
- `awsHint` in `cmd/yardo/awsmcp.go` (Unknown tool, expiry), README.
- No new Go dependency: logins and account/role listing run the user's AWS CLI (`aws sso login --use-device-code`, `aws sso list-accounts`, `list-account-roles`).
