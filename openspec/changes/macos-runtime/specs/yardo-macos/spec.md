## ADDED Requirements

### Requirement: Runs on macOS as the user
On macOS 13 or later yardo SHALL run as the user who started it and SHALL NOT re-run itself through sudo. It SHALL refuse to run as root and SHALL refuse `--user`. It SHALL stop before changing anything when Homebrew isn't installed, printing how to install it.

#### Scenario: Started as root
- **WHEN** `sudo yardo` runs on a Mac
- **THEN** yardo says to run it without sudo and changes nothing

#### Scenario: No Homebrew
- **WHEN** `yardo` runs on a Mac without `brew` on PATH
- **THEN** it prints Homebrew's install line and changes nothing

#### Scenario: A step needs root
- **WHEN** the plan has a step that runs as root
- **THEN** yardo asks for the sudo password once before the run, and the step runs through sudo

### Requirement: Items per OS
A catalog item or step SHALL say the systems it runs on with `os` (`linux`, `darwin`). An item without `os` SHALL be Linux only. A step's `os` SHALL narrow its item's. On a system an item isn't for, it SHALL NOT be offered, planned as a baseline or `needs`, or applied from a profile; a profile's pick of it SHALL be listed as skipped.

#### Scenario: Linux-only item on a Mac
- **WHEN** a profile picks `fail2ban` and is applied on a Mac
- **THEN** the run lists `fail2ban` as not available on macOS and applies the rest

#### Scenario: Step per OS
- **WHEN** an item has an apt step with `os = ["linux"]` and a brew step with `os = ["darwin"]`
- **THEN** only the step for the running system is planned

### Requirement: Homebrew step
A `brew` step SHALL install its formulae and casks (after its taps) and be done when all are installed. Every brew step in a run SHALL be installed in one `brew install`, retried per item when it fails. Removing the item SHALL uninstall them.

#### Scenario: Already installed
- **WHEN** every formula of a brew step is installed
- **THEN** its check passes and nothing runs

### Requirement: Paths per OS
On macOS yardo's state SHALL live in `~/Library/Application Support/yardo` and its log in `~/Library/Logs/yardo.log`; on Linux they stay `/var/lib/yardo` and `/var/log/yardo.log`.

#### Scenario: Log on a Mac
- **WHEN** a run finishes on a Mac
- **THEN** its commands and output are in `~/Library/Logs/yardo.log`

### Requirement: Mac settings
On a Mac, yardo SHALL offer the Mac's own settings as items of their own (none picked unless ticked): the trackpad, the keyboard, switching layouts, typing, the Dock, Finder, screenshots, and iTerm2 with yardo's profile. A `defaults` step SHALL set its keys in its domain as the user, be done when each key reads as set, and restart the app named in `restart`. Removing the item SHALL delete each key that still has yardo's value; a key changed since SHALL stay, and be said. On Linux neither the items nor their tab or choice SHALL be offered.

#### Scenario: Already set
- **WHEN** every key of a defaults step already has its value
- **THEN** its check passes and nothing is written or restarted

#### Scenario: Changed by hand
- **WHEN** the Dock item is removed after the user turned recent apps back on
- **THEN** autohide is deleted (macOS's default again), show-recents stays and is listed as changed since

#### Scenario: iTerm2 profile
- **WHEN** iTerm2 is picked
- **THEN** yardo's Dynamic Profile (⌥←/⌥→ by word, ⌘←/⌘→ to the line's ends, ⌘⌫ deletes the line, left ⌥ as Meta) is written and made the default for new windows; iTerm2 is installed with Homebrew only when `/Applications/iTerm.app` isn't there
