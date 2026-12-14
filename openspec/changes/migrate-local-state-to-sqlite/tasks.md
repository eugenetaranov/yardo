# Tasks

## 1. Private database

- [x] 1.1 Add `modernc.org/sqlite` and `internal/store` with private open, read-only mode and writer locking. Test mode, ownership, unsafe links, lock contention and CGO-disabled builds.
- [x] 1.2 Add transactional schema migrations for settings, accounts, resources, runs, steps, applied baselines and observations. Test fresh open, reopen, failed upgrade, corrupt data and newer schema refusal.

## 2. Import and cutover

- [x] 2.1 Extract read-only decoders from `internal/answers` for split, combined and shell formats. Test precedence, mappings, no-follow checks, size and owner limits, invalid inputs and filtering of system picks in layers and hand choices.
- [x] 2.2 Decode managed resources, applied markers, status snapshots and `.lastrun`. Test deduplication, unknown metadata, optional corruption warnings and rejection of invalid authoritative records.
- [x] 2.3 Commit all accounts and the cutover marker together. Inject failure mid-import, retry and compare two users' settings and ports; verify unchanged originals and no reimport after edits.
- [x] 2.4 Route `answers.Store`, port allocation and CLI consumers through scoped transactions. Remove combined writes in `runUser` and update active helpers. Test `--yes`, `--user`, profiles, export, `export --lock` and removal across sessions.
- [x] 2.5 Wire read-only legacy views and database opens. Verify dry-run, verify, history, diff and version upgrade leave fixture trees unchanged and fresh `--yes` retains the no-choices error.
- [x] 2.6 Document paths, cutover, profile portability and downgrade limitations in README. Rehearse rollback with a copied fixture and compare pre-cutover exports.

## 3. Resource tracking and cleanup

- [x] 3.1 Replace creation tracking in answers and steps with scoped SQL operations. Test immediate durability after a later step fails, deduplication and error propagation.
- [x] 3.2 Replace shell `forget` dispatch with Go cleanup and guard obsolete legacy writes. With fake commands verify confirmation, ordered actions, imported and new entries, partial failures, revocation links and untouched unrecorded resources.

## 4. Run history

- [x] 4.1 Instrument setup and removal with stable item IDs, grouped steps, timing and durable outcomes. Test mixed results, cancellation, interrupted writer recovery and a concurrent reader.
- [x] 4.2 Sanitize imported and new summaries before persistence. Inject sentinel secrets in prompts, notes and output; verify absence in database, journals and history and enforce tail limits.
- [x] 4.3 Back Last run with the latest setup and implement paged per-user history queries. Test ordering, removal visibility, imported details, item filtering and isolation.
- [x] 4.4 Add `history [item]`, help and Go to → History with details and filtering. Verify CLI and TUI fixtures agree for failure and empty states; add working README examples.

## 5. Live comparisons

- [x] 5.1 Move applied markers and current observations to SQLite and regenerate derived status files. Compare `status --json` with existing fixtures and test non-root cached status.
- [x] 5.2 Capture verified installed versions per provider and tool on success. Test mixed outcomes, refresh, failed reapply and successful removal against baseline and historical records.
- [x] 5.3 Share live comparison logic between `diff` and History. Test manual upgrades, missing and partial items, absent baselines, unknown versions and probe failures; verify no writes and document output and exit behavior in help and README.

## 6. Release checks

- [x] 6.1 Run `task test` and `task lint`; cross-build Linux and Darwin on amd64 and arm64 with `CGO_ENABLED=0` and report stripped size changes.
- [x] 6.2 Smoke-test fresh and migrated state in isolated Linux and macOS environments. Compare exports, latest setup, status and history after restart; confirm a manual version change appears in both comparisons.

## Verification

- The staged snapshot passed `task test` (race detector) and `task lint`. Restart checks used temporary SQLite files on macOS and an isolated Linux arm64 container, with a controlled version probe changing from 1 to 2 in the comparison used by the CLI and the History screen.
- Stripped builds compared with the pre-change checkout (MiB): Darwin amd64 15.94 → 19.90, Darwin arm64 14.65 → 18.53, Linux amd64 15.64 → 19.74, Linux arm64 14.31 → 18.31.
