## 1. Accounts model

- [x] 1.1 `internal/answers`: `Name`, `Email` on `GitHost`; `GitCustom []GitCustom{Host, Port, User, Key, Name, Email}` with lookups. Verify: answers round-trip tests.
- [x] 1.2 `cmd/yardo`: the accounts view (providers picked, custom hosts, `GitKeyHosts` rows), each with key file, type and fingerprint, identity and whether the user's SSH config sets its host. Verify: tests over answers and a fake `~/.ssh`.

## 2. SSH and identity steps

- [x] 2.1 `go:gitkey`: custom accounts' entries (`Host`, `HostName`, `Port`, `User`, `IdentityFile`), keys made or pasted at `~/.ssh/identities/<host>`. Verify: steps tests for the config written and Check.
- [x] 2.2 `go:git_identity` in item `gitkey`: `~/.config/git/yardo-<account>` and its `includeIf "hasconfig:remote.*.url:…"` lines, stale ones removed, nothing on git < 2.36 (a note). Verify: steps tests for the files, patterns, removal and Check; a real git run that a commit in a matching clone gets the account's email.

## 3. Actions

- [x] 3.1 Add: provider (taken ones offer edit), GitLab host, Custom host/port/user, key (existing `askGitKey` choices, `~/.ssh` keys listed with type and fingerprint, filterable), identity (copy of another account, global, typed, none), save, apply, show the public key and the provider's link, test. Verify: tests with a scripted asker.
- [x] 3.2 Edit (identity; GitLab host; Custom host, port, user), replace key (a made key moved aside), delete (confirm; SSH entry and identity gone; key kept, or moved aside when asked; provider unpicked without its uninstall). Verify: tests.
- [x] 3.3 Test: `ssh -T` as the user, parsing signed in / as whom / refused / unreachable; results kept per user. Verify: parser tests over GitHub, GitLab, Bitbucket, Gitea outputs.

## 4. Screens and commands

- [x] 4.1 Home: a Git tab beside MCP servers and Skills; its note says how many accounts and which need you (refused). Verify: menu tests.
- [x] 4.2 The Git list screen (`ui.ListActions`: enter/t test, n add, e edit, k key, d delete), returning to the menu on esc. Verify: run on a test VM.
- [x] 4.3 `sudo yardo git [list|add|edit|rm|key|test] [ACCOUNT]`, lists for what's missing, errors without a terminal; help and README. Verify: tests; help text.

## 5. Check and release

- [x] 5.1 Full tests and lint; on a test VM: accounts listed and tested (signed in, refused, unreachable; exit 1 when one doesn't sign in); a Custom host added in a terminal, its SSH entry and identity applied in a clone; deleted, everything gone; the Git tab opened from the menu. (Adding a new key on GitHub's site wasn't part of the check: yardo uploads nothing.)
