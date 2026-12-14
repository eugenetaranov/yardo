# yardo-history Specification

## Purpose

Show what Yardo did for an account and what has changed on the machine since then.

## Requirements

### Requirement: Per-user run history
`yardo history [item]` and Go to → History SHALL list the selected user's setup and removal runs newest first, filterable by item ID. Each run SHALL expose time, action, duration, outcome and ordered step results when known. Last run SHALL still show the latest setup details across sessions. Only sanitized summaries, bounded failure tails, notes and hints SHALL persist, never credentials or raw logs.

#### Scenario: Filter after a failed setup
- **WHEN** two users have applied Docker and the selected user filters by its ID
- **THEN** both interfaces show only that user's matching runs, including failed steps and their safe output tails

#### Scenario: No history
- **WHEN** no run matches
- **THEN** the user sees an empty result rather than another user's runs

#### Scenario: Interrupted setup
- **WHEN** the next writer finds an unfinished run whose owner exited
- **THEN** history marks it interrupted, preserving committed steps without rerunning them

### Requirement: Live comparison
`yardo diff` and the History screen's comparison SHALL check selected items live against each item's latest successful application for that account. They SHALL distinguish missing or partial items, changed known tool versions, missing baselines and inconclusive checks. Failed attempts and refreshes SHALL NOT replace the baseline. Existing `status --json` and unprivileged cached status SHALL remain compatible.

#### Scenario: Manual upgrade
- **WHEN** a tool applied at version 1 now reports version 2 and a later setup of that tool failed
- **THEN** both comparisons show 1 → 2 even after a status refresh

#### Scenario: Unknown version
- **WHEN** an imported applied marker has only a timestamp and Yardo release
- **THEN** the comparison reports missing software if confirmed but infers no tool version from the Yardo release

#### Scenario: Inconclusive check
- **WHEN** the live check cannot run
- **THEN** the comparison identifies the check as inconclusive rather than claiming removal or a clean result
