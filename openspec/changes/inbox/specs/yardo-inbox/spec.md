## ADDED Requirements

### Requirement: The inbox page
With the Inbox item, the pages server SHALL serve a page at `/inbox/` (at `/pages/inbox/` when pages are on the internet, behind the pages login) where the user can drop files anywhere on the window, choose them, or paste them (⌘V / Ctrl+V: an image, files, or text, kept as a `.txt`). The page SHALL list recent uploads, newest first, each with a preview for images, its name, its size, a button copying its absolute path, and a button deleting it.

#### Scenario: Paste a screenshot
- **WHEN** the user presses ⌘V on the page with a screenshot on the clipboard
- **THEN** it is saved as `~/inbox/paste-<date>_<time>.png` and its absolute path is shown and copied

#### Scenario: Drop files
- **WHEN** the user drops two files on the page
- **THEN** both are saved in `~/inbox` under their names, and "Copy all" copies both paths, separated by a space

#### Scenario: Plain HTTP
- **WHEN** the page is reached over plain HTTP at a VPN address (no clipboard API)
- **THEN** copying still works, or the path is shown selected to copy by hand

### Requirement: Saving uploads
Uploads SHALL be saved in `~/inbox`, owned by the user, under their base name reduced to safe characters, never over an existing file (a `-1`, `-2` … suffix instead), and never outside `~/inbox`. An upload over 50 MB SHALL be refused.

#### Scenario: Same name twice
- **WHEN** `shot.png` is uploaded and `~/inbox/shot.png` exists
- **THEN** it is saved as `~/inbox/shot-1.png`

#### Scenario: Path in the name
- **WHEN** a file named `../../.ssh/authorized_keys` is uploaded
- **THEN** it is saved as `~/inbox/authorized_keys`

### Requirement: Served next to pages
The pages server SHALL run from a Caddyfile yardo writes, serving `~/pages` as before (a list at `/`) and importing snippets from `/etc/yardo/pages/<user>.d/`. The inbox SHALL be one of them, passing `/inbox/` to `yardo inbox serve`, which listens on loopback only. Machines whose pages server ran before SHALL move to it on their next run.

#### Scenario: Pages unchanged
- **WHEN** the Inbox item is not picked
- **THEN** `~/pages` is served as before and `/inbox/` is not found

### Requirement: Agents know where to look
With the Inbox item, `~/.claude/CLAUDE.md` (when Claude Code is set up) and `~/.codex/AGENTS.md` (when Codex is) SHALL have a section, kept between yardo's markers, saying the user's screenshots and files are in `~/inbox` and that "my screenshot" means the newest one. Removing the item SHALL take the section away; the files in `~/inbox` SHALL stay.

#### Scenario: Notes
- **WHEN** Inbox is set up with Claude Code
- **THEN** `~/.claude/CLAUDE.md` has the inbox section and the user's own text in it is kept

### Requirement: The link is easy to find
The inbox's link SHALL be on the home's Connection panel, in Local settings and in `yardo connect`, as the laptop reaches it (with the SSH tunnel to open first when pages are on this machine only), and said at the end of the run that sets it up.

#### Scenario: VPN
- **WHEN** pages are reached over the VPNs at `100.1.2.3:9080`
- **THEN** the Connection panel shows `http://100.1.2.3:9080/inbox/`
