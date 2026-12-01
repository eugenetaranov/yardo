## ADDED Requirements

### Requirement: The Git tab
The home SHALL have a Git tab beside MCP servers and Skills, listing one row per git account: GitHub, GitLab, Bitbucket and each Custom host set up. Each row SHALL show the account's host, its key (path, type and fingerprint, or "none: a forwarded agent"), the name and email its commits use, and its last test: signed in (as whom, when the host says), refused, or not checked. Hosts set up before this tab existed SHALL be listed as they are.

#### Scenario: Accounts shown
- **WHEN** GitHub uses `~/.ssh/identities/github` and GitLab uses no key
- **THEN** the Git tab lists GitHub with that key's type and fingerprint, and GitLab with "none: a forwarded agent"

#### Scenario: No accounts
- **WHEN** no git host is set up
- **THEN** the tab says so and offers `n` to add one

### Requirement: Adding an account
Adding SHALL ask for the provider (GitHub, GitLab with its host, Bitbucket, or Custom with host, port and user), the key (make one, pick one of the user's under `~/.ssh` from a filterable list with fingerprints, paste one, or none), and the commit name and email; then it SHALL write the account's SSH settings and test it. A provider or Custom host already set up SHALL NOT be added twice: editing it is offered instead.

#### Scenario: New GitHub account
- **WHEN** the user adds GitHub and picks "make a new key"
- **THEN** `~/.ssh/identities/github` and its `.pub` exist, `~/.ssh/config.d/yardo-git` has `Host github.com` with that key, and the public key and GitHub's page for adding SSH keys are shown

#### Scenario: Custom host
- **WHEN** the user adds Custom with host `git.example.com`, port `2222`, user `git`, and a new key
- **THEN** the SSH settings reach `git.example.com` on port 2222 as `git` with `~/.ssh/identities/git.example.com`

#### Scenario: Taken
- **WHEN** GitHub is set up and the user adds GitHub
- **THEN** it says GitHub is set up and offers to edit it

### Requirement: The public key and where it goes
After a key is made, picked or pasted, yardo SHALL show its public key in full and a clickable link to the provider's page for adding SSH keys (GitHub, GitLab's on its host, Bitbucket's); for Custom, it SHALL say to add it as a deploy key or on the user's account there. yardo SHALL NOT upload the key anywhere.

#### Scenario: Link
- **WHEN** a key is made for Bitbucket
- **THEN** its `.pub` line and `https://bitbucket.org/account/settings/ssh-keys/` are shown

### Requirement: Testing an account
Testing SHALL connect to the host over SSH as the user, with the account's key, without asking anything (no password prompts, the host's key accepted on first use as SSH is set up to), and SHALL say: signed in, as whom when the host says (GitHub, GitLab, Bitbucket); refused (the key isn't on the host); or couldn't reach it, with why. It SHALL run after an add or a key change, and on demand.

#### Scenario: Signed in
- **WHEN** GitHub's key is on the user's account `ada`
- **THEN** the test says "signs in as ada"

#### Scenario: Refused
- **WHEN** the key isn't added on GitHub yet
- **THEN** the test says the key was refused and shows the public key and the page to add it again

### Requirement: Commit name and email per account
Each account MAY have a commit name and email. They SHALL apply to repositories whose remote is on the account's host (SSH or HTTPS URLs), over the global ones, and SHALL NOT apply elsewhere. When asking for them, yardo SHALL offer to copy those of an account already set up or the global ones, or to type new ones. Where the installed git can't apply them (older than 2.36), yardo SHALL say so.

#### Scenario: Work identity
- **WHEN** GitLab on `gitlab.work.example` has `Ada <ada@work.example>` and the global email is `ada@home.example`
- **THEN** a commit in a clone of `git@gitlab.work.example:team/app.git` is by `ada@work.example`, and a commit in a GitHub clone by `ada@home.example`

#### Scenario: Copy
- **WHEN** GitHub has `Ada <ada@home.example>` and the user adds Bitbucket
- **THEN** "Same as GitHub (Ada <ada@home.example>)" is offered first

### Requirement: Editing and replacing the key
Editing SHALL change an account's commit name and email, and for GitLab its host or for Custom its host, port and user. Replacing the key SHALL offer the same choices as adding; a key yardo made that is replaced SHALL be moved aside, never deleted. Both SHALL test the account again.

#### Scenario: Replace
- **WHEN** GitHub uses `~/.ssh/identities/github` and the user replaces it with a new one
- **THEN** the old key is kept beside it under another name, the new one is used, and the test runs

### Requirement: Deleting an account
Deleting SHALL ask first, then remove the account's SSH settings and commit identity. It SHALL leave its key unless the user also asks to remove it, and then SHALL move a key yardo made aside rather than delete it, and never touch a key of the user's elsewhere under `~/.ssh`. Tools installed with a provider (gh, glab) SHALL stay.

#### Scenario: Delete, key kept
- **WHEN** the user deletes Bitbucket and keeps its key
- **THEN** `~/.ssh/config.d/yardo-git` has no Bitbucket entry and `~/.ssh/identities/bitbucket` is still there

### Requirement: From the shell
`sudo yardo git` SHALL list the accounts as the tab does; `sudo yardo git add|edit|rm|key|test [ACCOUNT]` SHALL do the same as the tab, asking with a list (typing filters it) for what isn't given; without a terminal, a missing answer SHALL be an error naming it. `test` SHALL work for scripts (exit status 0 only when the account signs in).

#### Scenario: Test from a script
- **WHEN** a script runs `sudo yardo git test github` and the key is refused
- **THEN** it exits non-zero, saying the key was refused

### Requirement: What earlier setups keep
Hosts set up by an earlier yardo SHALL keep their keys and modes until the user changes them, and a host the user's own `~/.ssh/config` sets SHALL be left to them (the row says so). Hosts given a key with `yardo gitkey` SHALL go on working.

#### Scenario: User's own Host entry
- **WHEN** `~/.ssh/config` has its own `Host github.com` block
- **THEN** the GitHub row says the user's SSH config sets it, and yardo writes nothing for it
