# Proposal

## Why

Yardo splits settings across several files and replaces the last run on each setup. A single transactional store lets it preserve every user's choices while showing what changed between runs.

## What Changes

- **BREAKING**: Move all machine and per-user saved answers, user registrations, gateway ports, managed resources, applied markers, last results and status observations to SQLite in one release. Import existing files once; editing them afterward has no effect. Use profiles for portable configuration.
- Add `yardo history [item]` and a History screen with step outcomes. Keep Last run and the existing status interface.
- Add `yardo diff` and a TUI comparison of live health and tool versions against the last successful application. Keep secrets in tool configs and raw output in logs.

## Capabilities

### New Capabilities

- `yardo-local-store`: Private, transactional storage and one-time import.
- `yardo-history`: Run details, version observations and live comparisons.

### Modified Capabilities

- `yardo-setup-runtime`: Replace file-backed settings with scoped database records and validate legacy inputs.
- `yardo-credentials`: Track resources for forget and save non-secret choices in SQLite.

## Impact

Touches `internal/answers`, credentials, runner, UI, CLI, embedded helpers and release builds. Adds a pure-Go SQLite driver. Preserve profile export, cached non-root status, `status --json` and upgrades that only replace the binary. Retry and resume are separate work.
