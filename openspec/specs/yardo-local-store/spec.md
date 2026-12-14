# yardo-local-store Specification

## Purpose

Keep Yardo's local state private and consistent across upgrades and interrupted writes.

## Requirements

### Requirement: Private local state
Yardo SHALL keep authoritative local state in `yardo.db` in its platform state directory, accessible only to root on Linux or the running account on macOS. It SHALL reject unsafe paths, corrupt databases and newer unsupported schemas without resetting state or falling back to legacy files.

#### Scenario: Unsupported database
- **WHEN** an older build encounters a newer schema alongside old JSON
- **THEN** it reports the incompatibility and changes neither source

#### Scenario: Private files
- **WHEN** a setup writes the database
- **THEN** other accounts cannot read it or its journals

### Requirement: Atomic cutover
The first state-writing operation SHALL import all registered users' answers, machine settings, resource records, applied markers, last runs and available status snapshots as one transaction. It SHALL preserve original inputs for rollback and never reimport after success. Invalid authoritative data SHALL abort before provisioning. A damaged optional snapshot SHALL be reported and omitted.

#### Scenario: Interrupted import
- **WHEN** import stops after reading one of two users but before commit
- **THEN** retry imports both users once with no partial settings or duplicated resources

#### Scenario: Legacy edits
- **WHEN** an old answers file changes after successful import
- **THEN** reapply and profile export use only the database choices

### Requirement: Non-mutating commands
Dry-run, verify, history, diff and binary upgrade SHALL NOT create or migrate persistent state. Queries requiring pre-migration data SHALL use a read-only view of legacy inputs.

#### Scenario: Preview before cutover
- **WHEN** a user previews legacy choices with `--dry-run`
- **THEN** the plan reflects the saved choices and no database or migration marker is written
