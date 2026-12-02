## 1. Upload server

- [x] 1.1 `internal/inbox`: handler (page, upload, list, file, delete), naming, limits. Verify: httptest tests.
- [x] 1.2 The page: drop, choose, paste, list with previews, copy path (with the plain-HTTP fallback), copy all, delete; light and dark. Verify: served at `/`, tried in a browser on a test VM.
- [x] 1.3 `yardo inbox serve`, help. Verify: run locally.

## 2. Steps and catalog

- [x] 2.1 Pages unit from a Caddyfile importing `/etc/yardo/pages/<user>.d/*.caddy`. Verify: steps tests (text, a changed unit restarts).
- [x] 2.2 `go:inbox_unit`: `~/inbox`, `yardo-inbox@.service`, env, the snippet; pages restarted; undo. Verify: steps tests.
- [x] 2.3 `go:inbox_notes`: the section in CLAUDE.md and AGENTS.md; undo. Verify: steps tests.
- [x] 2.4 Catalog item `inbox` (Agents, needs pages). Verify: catalog tests.

## 3. Link

- [x] 3.1 `inboxSetup` in Local settings, the home's Connection panel, `yardo connect`, the run's note, the dashboard's services. Verify: tests.
- [x] 3.2 README. Verify: read.

## 4. Check on a test VM

- [ ] 4.1 Pages and inbox served over the tunnel and the VPN; paste and drop; the agent reads the newest screenshot; removing the item. Verify: on the VM.
