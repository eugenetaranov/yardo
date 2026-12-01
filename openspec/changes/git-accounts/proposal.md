## Why

Setting up git hosts is spread out and hard to change. GitHub, GitLab and Bitbucket are items on the Git & SSH tab, each asked for its key only while it's being added; another host takes a key only from `sudo yardo gitkey` on stdin, all such hosts sharing one key; nothing shows whether a key actually works; and every host commits with the one global name and email, so work and personal commits can't be told apart. Changing a key or adding a self-hosted server means a rerun with the right item picked.

## What Changes

- A **Git** tab on the home, beside MCP servers and Skills: one row per git account (GitHub, GitLab, Bitbucket, and Custom hosts), each with its host, its key (file, type, fingerprint), the name and email its commits use, and whether the key signs in (as whom, refused, or not checked).
- On the tab: add (`n`), edit (`e`), delete (`d`), replace the key (`k`), test (enter or `t`).
- Adding: the provider (GitHub, GitLab on gitlab.com or a host of yours, Bitbucket, Custom: host, port, user); the key: make one (`~/.ssh/identities/<account>`), pick one of yours under `~/.ssh` (a list with fingerprints, type to narrow), paste one, or none (a forwarded agent); the public key shown with a clickable link to the provider's page for adding SSH keys; the commit name and email, offering a copy of an account already set up or the global ones; then a test.
- Each account's commit name and email apply to repositories whose remote is on its host (git's `includeIf "hasconfig:remote.*.url:…"`), over the global ones.
- Deleting takes the account's SSH entry and commit identity away; its key stays unless the user asks, and then it's moved aside, never deleted.
- `sudo yardo git [list|add|edit|rm|key|test] [ACCOUNT]` does the same from the shell, asking with lists when something isn't given.
- Custom hosts get a key of their own each; hosts given a key with `yardo gitkey` before keep working as they are.

## Capabilities

### New Capabilities
- `yardo-git-accounts`: the Git tab and `sudo yardo git` commands: the accounts, their keys, tests and per-host commit identity.

### Modified Capabilities

## Impact

- `internal/answers`: per-account name and email on each git host; custom hosts as accounts of their own.
- `internal/steps/gitkey.go`: custom accounts' entries and keys; a new step writing the per-host commit identities (`~/.config/git/yardo-<account>`, included from `~/.gitconfig`).
- `internal/ui`: the Git tab; `cmd/yardo`: the tab's actions, `yardo git`, help, README.
- No change for machines set up before: their hosts, keys and modes stay as they are; the tab shows them.
