# Design

## Context

`answers.Store` splits system and home data. `runUser` also writes a combined compatibility file. Go steps record creations via `answers.AddCreated`, but `forget` dispatches to the embedded shell. `status.go` tracks application time and Yardo version, writes dashboard and unprivileged snapshots, and already checks drift. `.lastrun` stores presentation lines rather than reliable item IDs. See proposal.md for scope.

## Goals / Non-Goals

One release, one authoritative store per state directory, one migration transaction across accounts. Preserve profile and `export --lock` behavior, status consumers, Last run and Linux account isolation. Do not move credentials, tool-owned configs, profile files, raw logs, independent service databases or disposable Git/AWS/update caches. No automatic remediation, retry or resume.

## Decisions

1. **Private store.** Use `database/sql` with a Go-version-compatible `modernc.org/sqlite` release for all four CGO-disabled targets. Avoid a system CLI or C library. Resolve `<state>/yardo.db` through existing paths and test overrides. Verify directory ownership, reject unsafe links and pre-existing files, create privately (0700 directory, 0600 file). Root owns Linux state; the Mac account owns its state. One database avoids cross-file commits and privileged opens of user-controlled SQLite databases. Linux history/diff require the same privilege as setup; leave user-only commands on their existing tool data or minimal derived caches.

2. **Lifecycle.** Inject a shared store from the CLI; keep domain mapping in `internal/answers` and SQL in `internal/store`. Use one connection per handle, foreign keys, bounded busy timeout, default rollback journal and short transactions. No WAL sidecars for read-only queries. Serialize mutations with a state-directory advisory lock, acquired before migration and held through provisioning; never hold a SQL transaction over prompts, probes or commands. Only the exclusive owner can mark abandoned runs interrupted. Use read-only opens for previews and a pure legacy decoder before cutover. Version/help bypass state entirely.

3. **Schema.** Number embedded migrations with `user_version`. Store a singleton machine record, accounts keyed by username with unique nullable port, and one settings record per account. Encode nested non-secret settings as versioned, typed JSON within rows to retain ordered picks, layer provenance, hand choices, Git accounts and absent-vs-false options. Save scopes together and enforce catalog ownership for picks, layers and hand choices. Use relational tables for queries:

   - `resources(scope,kind,value)` unique with creation sequence; preserve machine-level records without guessing an owner.
   - `runs(id,user,action,start,end,outcome,yardo_version,notes,hints)`, `steps(run_id,ordinal,item_id,label,result,duration,tail)` and item links for grouped operations. Index user/time and item/run.
   - `applied(user,item,at,yardo_version,run_id)` plus per-tool baseline versions keyed by user/item/provider/tool. Keep successful run observations and a replaceable latest status snapshot per user. Never use cached status to decide a live action.

4. **Integrations.** Remove compatibility writes and route active helper reads through Go-provided scoped inputs. Port `forget` orchestration to Go using the existing command execution seams; retire the JSON-backed legacy dispatch for migrated state. Persist resource changes immediately, retaining failed cleanup entries. Reject legacy write paths after cutover. Keep dashboard JSON and `~/.cache/yardo/status.json` as derived outputs only; write the latter as the target user. A failed cache refresh warns without undoing committed data.

5. **History.** Start a run per target before setup/removal effects. Record stable IDs at execution boundaries, including grouped steps, then finalize on success, cancellation or failure. Store safe structured fields only; redact before binding SQL, cap failure tails to the last 10 lines and 4 KiB, omit unsafe free text including legacy content. Never store raw command strings or environment. Project latest setup into Last run. Page history by descending start and ID. Reuse target selection and `--user`; require a selection when ambiguous. CLI history prints matching summaries and step details; TUI opens details from History.

6. **Diff.** Reuse live checks and installed-version probes from status and profile locking where available. Compare installed versions by stable provider/tool identity, not available upgrades. Advance each item's baseline only on verified application success, even in mixed runs; clear on successful removal, retain history. Keep unknown values explicit. Render the same comparison model in CLI and History; return zero for completed comparisons including differences, nonzero for execution errors. No writes on diff.

## Risks / Trade-offs

- Larger binaries → measure stripped release sizes and cross-build all targets.
- SQL cannot undo external changes → on persistence failure stop further effects and report the affected item and log path; never claim rollback of machine changes.
- Legacy state may be incomplete → preserve unknown times, IDs and versions as unknown. Never infer ownership from a display label. Report invalid optional snapshots without echoing contents.
- Older binaries read stale files → keep originals for recovery, document the cutover and prohibit alternating versions.

## Migration Plan

1. On first writable open under lock, check schema and import marker. Read split `system.json` and all registered home files using existing no-follow, owner and size checks; otherwise decode combined v1 or legacy shell data without executing it. Do not invoke old migration writers. Reject malformed authoritative records, duplicate ports and unresolved registered accounts with actionable errors.
2. Read state-level and account-scoped `created.json` where present, `status/<user>.applied.json`, status snapshots and `<state>/<user>/.lastrun`. Validate and deduplicate; import legacy runs without invented step IDs. Treat resource records and applied markers as authoritative, status and last-run snapshots as optional.
3. Commit schema, records and completion marker together, including fresh installations. Leave source files untouched. Reopening after failure retries from originals; after commit never merge them again. Verify equivalent exports, account ports, forget listings and Last run before normal use.
4. For rollback stop all writers, save the closed database and export current profiles. Restore the previous binary with original files. Rollback returns to pre-cutover state; reconcile newer resources and settings before using the old version. Keep the database for forward recovery.
