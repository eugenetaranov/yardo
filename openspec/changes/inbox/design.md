## Context

`yardo-pages@<user>` runs `caddy file-server --browse` on the user's pages port (gateway port + 1000), bound as the gateway is (127.0.0.1, 0.0.0.0 behind a VPN-only firewall table, or 127.0.0.1 behind the gateway's public Caddy site, which passes `/pages/*` with `handle_path` and basic auth).

## Decisions

- **Caddyfile for pages.** `caddy file-server` takes no routes, so the unit runs `caddy run --adapter caddyfile --config /etc/yardo/pages/<user>.caddy`. Global options `admin off` (each user's Caddy would otherwise want :2019) and `auto_https off`; a site `http://HOST:PORT` importing `/etc/yardo/pages/<user>.d/*.caddy`, then `root` + `file_server browse`. A glob with no match imports nothing. Changing the snippets restarts the unit (no admin API).
- **Upload server in Go, in yardo.** `yardo inbox serve --dir ~/inbox --listen 127.0.0.1:<pages port + 1000>`, a unit `yardo-inbox@.service` (`User=%i`). Loopback only: no firewall table; Caddy reaches it.
- **Relative URLs.** The page and its calls use relative paths, so it works under `/inbox/` and `/pages/inbox/` (both strip their prefix with `handle_path`).
- **API.** `GET /` page; `POST upload` multipart (`file` parts) → `[{name,path,size}]`; `GET list` → 30 newest; `GET f/<name>`, `DELETE f/<name>`, name a base name of a regular file in the folder.
- **Naming.** Base name, characters outside `[A-Za-z0-9._-]` → `-`, leading dots dropped; empty or a browser's generic `image.png` from a paste → `paste-YYYY-MM-DD_HH-MM-SS.<ext>`; `O_EXCL` with `-N` suffixes.
- **Copy.** `navigator.clipboard.writeText` when available (HTTPS, localhost), else a hidden textarea + `execCommand('copy')`; failing both, the path is selected in the row.
- **Notes.** The inbox section uses its own markers (`<!-- yardo: inbox -->`); the replace-between-markers logic of agentsafe is shared.
- **Link.** `inboxSetup` mirrors `pagesSetup` (`<pages url>inbox/`).

## Risks

- Anyone who reaches pages can upload (the VPNs, or everyone with access "everywhere"). Same trust as reading pages; the 50 MB limit caps one upload.
- Restarting the pages unit on migration drops open connections once.
