# Tasks

## 1. `~/.aws` in Go

- [x] 1.1 `internal/awsconf`: read `~/.aws/config` and `credentials` into sections keeping raw lines; profiles with kind (sso, role, keys, other), account, region, SSO login (session name or legacy start URL, following `source_profile`). Verify: table tests over sample files, a legacy shape included.
- [x] 1.2 `awsconf` writes: add section, set key, remove section, rename (and `source_profile` references), atomic write 0600, `.bak-<time>` copy before edit/delete. Verify: tests that comments and other sections are byte-identical after each operation.
- [x] 1.3 `awsconf` SSO cache, read only: find a login's cache file (sha1 of session name or start URL, else a scan for its `startUrl`), read `expiresAt` and `accessToken`. Verify: tests with fixtures shaped like the files the CLI wrote on a test VM.
- [x] 1.4 Move `awsProfiles`, `execAWSProfile`'s profile lookup and `adminRole` in `cmd/yardo` onto `awsconf`. Verify: existing `awsmcp_test.go`, `kubemcp_test.go`, `eks_test.go` pass unchanged.

## 2. Profiles from the shell

- [x] 2.1 `yardo aws` dispatch in `cmd/yardo/main.go` (user-level, no sudo, `--help` per subcommand); a helper that asks for each missing argument with `internal/ui` (`Choose`, `ChooseMany`, `Input`, masked input) and fails naming it without a TTY. Verify: tests for the no-TTY error; `yardo aws profile rm` with no TTY exits non-zero naming the profile.
- [x] 2.2 `yardo aws profile list` screen (Bubble Tea): rows with kind, account, region, SSO state; keys enter switch, n new, e edit, d delete, l log in, w who-am-I. `use NAME` prints the name on stdout only. Verify: model tests for rows and key actions.
- [x] 2.3 `yardo aws profile add` for keys and role (MFA serial, external ID optional), names never overwritten (`-2` offered), then who it signs in as. Verify: tests writing to a temp HOME; `aws --profile` reads the result.
- [x] 2.4 `yardo aws profile edit` (region, output, rename) and `rm` (both files, unused SSO login offered), with backups and warnings naming kubeconfigs under `~/.kube` and MCP servers that use the profile. Verify: tests for edits, backups and the warning list.
- [x] 2.5 `yardo aws whoami [NAME]`: account, account name when readable, ARN, admin warning; run-out SSO offered. Verify: test with a fake `sts` response.
- [x] 2.6 `aws.sh`: `aws-profile`, `aws-sso`, `aws-whoami` functions (zsh and bash) calling `yardo aws`, exporting `AWS_PROFILE`/`AWS_DEFAULT_PROFILE`, through `asp` when present; hidden `aws_profile` alias; zsh completion for subcommands and profile/login names in `completions.zsh`. Verify: `zsh_test.go` cases for the functions, the alias and completion.
- [x] 2.7 Catalog and docs: `50-cloud.toml` label, `remove_say`, `source` with the new names; `20-shell.toml` text; README (Cloud tab) describing `aws-profile`, `aws-whoami`. Verify: `catalog_test.go` passes; `grep aws_profile` finds only the alias.

## 3. SSO logins

- [ ] 3.1 `yardo aws sso login [LOGIN|PROFILE]` (list when several): runs `aws sso login --use-device-code` with `--sso-session` or `--profile`, attached to the terminal, then says until when. Verify: test with a fake `aws` that the arguments are right and `--use-device-code` is always there; on a test VM over SSH the printed link opens in the laptop's browser with the code filled in.
- [x] 3.2 `yardo aws sso status` (logins, their profiles, expiry, legacy start URLs). Verify: tests with cache fixtures (valid, run out, never logged in, legacy).
- [x] 3.3 Account and role listing: `aws sso list-accounts` / `list-account-roles --access-token` with the cached token, parsed from JSON. Verify: tests with a fake `aws` printing recorded output.
- [ ] 3.4 `yardo aws profile add` for SSO: pick or make a login (name, start URL, region), log in, list accounts and roles, `ChooseMany`, names `<account-name>-<role>` (sanitised, editable), region asked once, written with `sso_session`. Verify: test with a fake `aws` producing the expected `~/.aws/config`; on devbox2, the new profiles sign in and the existing profile is unchanged.
- [x] 3.5 Expiry warnings: `yardo aws sso warn` (one line, within an hour or run out), run once per interactive shell from `aws.sh`; the prompt marker (starship `aws` module or `custom.aws_sso` in `starship.toml`). Verify: tests for the message windows; `time yardo aws sso warn` under 20 ms on a test VM.
- [x] 3.6 README: SSO section (adding, logging in over SSH, status, warnings). Verify: section present and matches the commands' `--help`.

## 4. MCP servers and logins

- [x] 4.1 `mcp-sync`: with `MOUNT_AWS=1` also mount `~/.aws/sso/cache` read-write (made 0700 as the user when missing). Verify: `mcpsync_test.go` case for the run args; `TestMCPSpecsMountsRunAsOwner` passes.
- [x] 4.2 Login of each server: map AWS servers' `AWS_PROFILE` and Kubernetes servers' exec profiles to their SSO login; show profile, account and login state on the AWS server screen and the dashboard. Verify: tests for the mapping and the screen text.
- [x] 4.3 `awsHint`: for spec `aws`, "Unknown tool" counts as the login when the cache says it ran out; message names `aws-sso login <login>`. Verify: tests with both cache states.
- [x] 4.4 `sudo yardo mcp aws [PROFILE…]`: add `aws-<profile>` instances (list when none named, read-only recommended, admin warned, taken names skipped); `askAWS` uses the same labelled list; `aws-profile add` (SSO) ends by saying this command. Verify: tests that two instances are written to the instances file; `mcpservers_test.go` passes.
- [x] 4.5 `yardo --user U aws relogin` (root): after 2 s, for logins now valid, `mcp-sync restart` the servers using them that fail or started before a passed previous `expiresAt`; keep previous expiries in `/var/lib/yardo/aws-logins/<user>.json`. Verify: tests that a refresh (container younger than the old expiry) restarts nothing and an expiry-then-login restarts only that login's servers.
- [x] 4.6 `yardo-aws-login@.path` / `.service` units installed by the MCP servers step for users whose servers mount `~/.aws`, removed with the MCP gateway item. Verify: steps tests for Check/Apply/PlanUndo.
- [x] 4.7 README: AWS servers (one per account, `sudo yardo mcp aws`, recovering after a login, the writable SSO cache). Verify: section present.

## 5. On the machines

- [ ] 5.1 devbox: on a run-out login, check whether a running proxy recovers after `aws-sso login` without a restart, and record it in design.md's open questions. Verify: note written.
- [ ] 5.2 devbox: recreate SSO profiles with `aws-profile add`, point `aws-prod`/`aws-shared`/`aws-nonprod` at them, let the login run out, log in, and see `aws-prod` and `k8s-prod` work within a minute with nothing else run. Verify: `mcpjungle invoke` of `sts GetCallerIdentity` succeeds after login.
- [ ] 5.3 devbox2: `aws-profile add` (SSO) next to the existing profile, `sudo yardo mcp aws` for the new accounts. Verify: existing profile unchanged, new servers answer.

## Workflow follow-up

- Archive the change (`/opsx:archive`) once released, which creates the three new main specs.
