## MODIFIED Requirements

### Requirement: Ask-or-skip for every credential
Every catalog item that needs a credential SHALL ask for each value once, during the prompt step, and SHALL accept an empty answer meaning "later". Secret-looking keys SHALL be read without echo. An empty answer SHALL keep the value already in the file. Typed values SHALL be written straight to the item's config file, owned by the target user, with mode 0600. They SHALL NOT appear in SQLite, the log, argv or the dry-run output.

Whether or not a value was typed, the config file SHALL exist after the run, built from the item's skeleton, with every key present and a comment saying where to get it.

#### Scenario: Value typed
- **WHEN** the user picks `npmrc`, enters scope `@acme` and a token
- **THEN** `~/.npmrc` holds a yardo block mapping `@acme` to its registry and the token, with mode 0600 and owned by the user
- **AND** SQLite contains `@acme` but not the token

#### Scenario: Value skipped
- **WHEN** the user picks `agentkeys` and leaves every key empty
- **THEN** `~/.config/yardo/agent.env` exists with mode 0600 and holds `ANTHROPIC_API_KEY=`, `OPENAI_API_KEY=` and `GEMINI_API_KEY=`, each under a comment with its key page

#### Scenario: Re-run keeps values
- **WHEN** yardo runs again and the user presses Enter at a secret prompt whose key is already set
- **THEN** the file keeps the existing value

### Requirement: Record of what yardo created
Yardo SHALL record what it creates in private SQLite state as each creation happens:
- uploaded GitHub keys (id, title, kind auth or signing)
- whether it logged gh in
- registries it logged in to
- credential files it created, or managed blocks it added to existing files
- whether it logged Tailscale in

It SHALL NOT record secret values.

#### Scenario: Key upload recorded
- **WHEN** yardo uploads `~/.ssh/id_ed25519.pub` to GitHub
- **THEN** the database holds that key's id and title, and nothing secret

### Requirement: yardo forget
`yardo forget` SHALL list the recorded resources from SQLite, including imported entries, and ask for confirmation unless `--yes` is given. It SHALL then, in this order:
1. delete the recorded GitHub keys while gh is still logged in
2. log out of the recorded registries
3. empty every value in the recorded credential files and remove recorded managed blocks, leaving the skeletons
4. log gh out, if yardo logged it in
5. log Tailscale out, if yardo logged it in

It SHALL then print the pages where tokens it cannot revoke itself are revoked at the source. It SHALL NOT delete files, keys or logins it did not record. It SHALL continue past a failed step, report it, and exit non-zero.

#### Scenario: Forget after a normal setup
- **WHEN** yardo had uploaded a GitHub key, logged gh in and created `agent.env`, and the user runs `sudo yardo forget --yes`
- **THEN** the key is gone from the GitHub account, gh is logged out and `agent.env` holds only empty values
- **AND** the output lists the Anthropic and OpenAI key pages for revoking at the source

#### Scenario: Key uploaded before the record existed
- **WHEN** the database has no GitHub entries
- **THEN** forget deletes no GitHub key, and prints the github.com/settings/keys link for checking by hand

#### Scenario: User's own files untouched
- **WHEN** `~/.npmrc` existed before yardo added its block
- **THEN** forget removes only the block and keeps the file

#### Scenario: Legacy ownership
- **WHEN** imported account resources lack an owner
- **THEN** forget SHALL use the sole registered account or require an explicit registered `--user` before cleanup, even with `--yes`
