## Context

Today each git provider is a catalog item on the Git & SSH tab (`github`, `gitlab`, `bitbucket`), whose key is asked only while the item is being added (`askGitKey`: make, one of yours, paste, none). Answers keep it as `GitHost{Mode, Key, Host}`. The `go:gitkey` step (item `gitkey`) writes `~/.ssh/config.d/yardo-git` from the picked providers, plus `GitKeyHosts`: other hosts sharing the one key sent with `sudo yardo gitkey`. A host the user's own `~/.ssh/config` sets is left to them. Commits use the single global `user.name`/`user.email` (item `gitid`). Nothing tests a key.

## Goals / Non-Goals

**Goals:**
- One place, the Git tab, to see and change every git account: add, edit, delete, replace the key, test.
- The same from the shell (`sudo yardo git …`), with lists when something isn't given.
- Custom hosts as accounts of their own, each with its own key.
- A commit name and email per account, applied by remote host.

**Non-Goals:**
- Several accounts of one provider (work and personal GitHub, host aliases).
- Uploading keys through `gh`/`glab`/APIs.
- Commit signing per account (it stays the "Sign commits with SSH" item).
- HTTPS tokens.

## Decisions

### `sudo yardo git`, not a user-run command
The accounts stay in the answers (root's, `/var/lib/yardo`) and are applied by the existing steps, so the tab and the shell share one store and one writer, nothing is migrated, and `askGitKey`/`useIdentity` are reused. The shell commands run with sudo, like `sudo yardo mcp`. *Alternative:* a user-owned accounts file and a user-run `yardo git`: no sudo, but two writers of `~/.ssh/config.d/yardo-git` and a migration of every machine's answers.

### Accounts are providers plus custom hosts
GitHub, GitLab and Bitbucket stay items: adding one picks the item (its tools installed as today) and asks for its key; deleting one drops it from the picks and clears its `GitHost`, without the item's uninstall (gh, glab, act stay). Custom hosts are a new answers list, `GitCustom{Host, Port, User, Key, Name, Email}`, keyed by host (one each), written by `go:gitkey` with their key at `~/.ssh/identities/<host>`. `GitKeyHosts` (the shared sent key) stays as it is, shown as rows that can be replaced by a custom account of the same host.

### The tab is a list screen run between menu loops
The home's Git tab is a screen in the app like the others (←→ pass through it): the accounts, a line each, with their last test. Enter on it (or `n`, straight to adding) quits the menu with a Git result; yardo runs the accounts list (`ui.ListActions`: up/down, `/` to filter, action keys), does the action's prompts (huh, as `aws-profile` does), applies, and comes back to the list; esc returns to the menu, on the Git tab. The same functions back `sudo yardo git`. This keeps prompts and editors outside Bubble Tea's screen.

### Applying a change
After a change the answers are saved and the steps that depend on them are applied at once: `go:gitkey` (SSH config, keys, known hosts) and a new `go:git_identity` (below), and for a newly added provider, its item, as a run does. No full run.

### Per-host commit identity with `includeIf "hasconfig:remote.*.url:…"`
Each account with a name or email gets `~/.config/git/yardo-<account>` (`[user] name, email`), included from the global config by `includeIf "hasconfig:remote.*.url:<pattern>".path` for each of its URL shapes: `git@<host>:*` and `git@<host>:*/**` (the account's user for Custom; `**` spans folders only after a slash), `ssh://<user>@<host>/**`, `ssh://<user>@<host>:<port>/**`, `https://<host>/**`. Bitbucket adds `ssh.bitbucket.org`. `go:git_identity` writes them as the user, and removes `includeIf` entries pointing at `~/.config/git/yardo-*` that no account has. git older than 2.36 doesn't know `hasconfig`: yardo writes nothing and says so. *Alternative:* `includeIf "gitdir:~/work/"`: by folder, not host; needs the user to keep folders per host.

### Testing
`ssh -T -o BatchMode=yes -o ConnectTimeout=10 [-p PORT] <user>@<host>`, run as the user so their `~/.ssh/config` (and yardo's include) picks the key. Exit 255 with "Permission denied" is refused; other 255s couldn't reach (the first line of why); anything else signed in, with the name parsed from GitHub's "Hi NAME!", GitLab's "Welcome to GitLab, @NAME!", Bitbucket's "logged in as NAME" or Gitea/Forgejo's "Hi there, NAME!". The last result per account is kept in `/var/lib/yardo/git-tests/<user>.json` for the list.

### Public key and links
After a key is made, picked or pasted: its `.pub` line in full, and the provider's page: `https://github.com/settings/ssh/new`, `https://<gitlab host>/-/user_settings/ssh_keys`, `https://bitbucket.org/account/settings/ssh-keys/`; Custom: "add it as a deploy key, or on your account there".

### Copying an identity
Asking for name and email offers, first, each other account's distinct pair ("Same as GitHub (Ada <ada@x>)"), then the global pair, then "Type them", then "None: the global ones".

## Risks / Trade-offs

- [`hasconfig` needs git ≥ 2.36; Ubuntu 22.04 ships 2.34] → the identity step checks the version and says the identities need a newer git, writing nothing.
- [Deleting a provider leaves its tools (act, glab) installed but unpicked] → said on delete; `sudo yardo remove <item>` removes them.
- [A test as the user may trust a new host key on first use] → it follows the user's SSH settings (yardo's defaults accept new keys; GitHub's and Bitbucket's are pinned).
- [Custom hosts named like a provider's host] → refused: that's the provider's account.

## Migration Plan

Nothing moves: providers keep their answers; `GitCustom` starts empty; the tab shows what's there. Rollback: an older yardo ignores `GitCustom` (its entries go from `yardo-git` on its next run) and the `includeIf` lines stay harmless until removed.
