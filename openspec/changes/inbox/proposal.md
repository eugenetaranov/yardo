## Why

Agents on this machine make pages the user opens on their laptop (`~/pages`, served by Caddy), but nothing goes the other way: a screenshot on the laptop has to be copied over with scp before an agent can look at it. Pasting a screenshot into a remote terminal doesn't carry the image.

## What Changes

- A new item, **Inbox** (Agents tab, needs Web pages): a small page at `/inbox/` on the pages server (same port, same access: an SSH tunnel, the VPNs, or the internet under `/pages/` with the pages login) where the user drops files, chooses them, or pastes (⌘V) a screenshot.
- Files are saved in `~/inbox`, as the user; the page shows each upload's absolute path and copies it, to paste into the agent.
- The pages server runs from a Caddyfile yardo writes (`/etc/yardo/pages/<user>.caddy`), so other things can be served next to `~/pages`; the inbox is a snippet in `/etc/yardo/pages/<user>.d/`.
- The upload server is yardo itself: `yardo inbox serve` (`yardo-inbox@<user>`, on loopback only).
- Claude Code's `CLAUDE.md` and Codex's `AGENTS.md` get a short section: the user's screenshots are in `~/inbox`, the newest one is "my screenshot".
- The inbox's link is on the home's Connection panel, in Local settings and in `yardo connect`.

## Capabilities

### New Capabilities
- `yardo-inbox`: the inbox item, its page, upload server, agents' notes and link.

### Modified Capabilities

## Impact

- `internal/inbox` (new): the HTTP handler and its embedded page; `cmd/yardo`: `inbox serve`, the Inbox setup row and `yardo connect`.
- `internal/steps/pages.go`: the pages unit runs `caddy run` with a Caddyfile; machines set up before move to it on their next run (the unit restarts).
- `internal/steps/inbox.go` (new): `go:inbox_unit`, `go:inbox_notes`; catalog item `inbox`.
- README, help.
