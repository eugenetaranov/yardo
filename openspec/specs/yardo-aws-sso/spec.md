# yardo-aws-sso Specification

## Purpose
AWS IAM Identity Center (SSO) logins on machines with no desktop: adding SSO profiles from what a login can see, logging in over SSH, and knowing when a login runs out before something fails.

## Requirements

### Requirement: Adding SSO profiles
For SSO, `aws-profile add` SHALL let the user pick an SSO login in `~/.aws/config` or make one (a name, the start URL, its region), log in if needed, list the accounts and roles the login can see, and let the user pick several. It SHALL write one profile for each pick, using that SSO login, with a region asked once (the login's region offered).

#### Scenario: Two accounts
- **WHEN** the user adds SSO with a new login `acme`, and picks `prod` / `ReadOnlyAccess` and `dev` / `AdministratorAccess`
- **THEN** `~/.aws/config` has `[sso-session acme]` and profiles `prod-ReadOnlyAccess` and `dev-AdministratorAccess` with `sso_session = acme`, their account IDs and role names

#### Scenario: Next to an existing profile
- **WHEN** `~/.aws` has a key profile `default` and the user adds SSO profiles
- **THEN** `default` is unchanged, and the new profiles sign in

### Requirement: Profile names from SSO
Each SSO profile's name SHALL default to `<account-name>-<role>`: the account's name in lower case, characters other than letters, digits, `-` and `_` replaced by `-`. The user SHALL be able to change a name before anything is written.

#### Scenario: Default name
- **WHEN** the user picks account `Payzoff Prod` with role `ViewOnlyAccess`
- **THEN** the profile offered is `payzoff-prod-ViewOnlyAccess`

### Requirement: One login for many profiles
Profiles added for the same start URL SHALL share one SSO login, so one `aws-sso login` signs in all of them.

#### Scenario: Shared login
- **WHEN** `prod-ReadOnlyAccess` and `dev-AdministratorAccess` use login `acme` and the user runs `aws-sso login acme`
- **THEN** both profiles sign in without logging in again

### Requirement: Logging in without a desktop
`aws-sso login [LOGIN|PROFILE]` SHALL use the device-code login, never one that needs a browser on the machine. It SHALL print one link, with the code already in it, that opens in the browser of the computer the user is connected from, and the code, to check against the page. With no argument and several SSO logins, it SHALL ask which (a list).

#### Scenario: Over SSH
- **WHEN** the user runs `aws-sso login acme` in an SSH session
- **THEN** it prints a link and a code, and once the user approves on another device it says it's logged in and until when

#### Scenario: Which login
- **WHEN** two SSO logins exist and the user runs `aws-sso login`
- **THEN** a list of the two opens

### Requirement: Login state
`aws-sso status` SHALL list each SSO login with the profiles that use it and when it runs out (or that it has, or that it never logged in), read from the SSO cache, without a network call.

#### Scenario: Ran out
- **WHEN** login `acme`'s cached token ran out an hour ago
- **THEN** `aws-sso status` says `acme` ran out and to run `aws-sso login acme`

#### Scenario: Legacy profiles
- **WHEN** profiles have `sso_start_url` themselves (no SSO login section)
- **THEN** `aws-sso status` lists them by start URL, with when their login runs out

### Requirement: Warnings before a login runs out
A new interactive shell and `aws-profile` SHALL say when an SSO login runs out within an hour, or has, naming the command to log in; the prompt SHALL show it for the current profile. These SHALL read only the SSO cache and take no noticeable time.

#### Scenario: Soon
- **WHEN** login `acme` runs out in 40 minutes and the user opens a shell
- **THEN** it prints one line: `acme` runs out in 40m, `aws-sso login acme`

#### Scenario: Nothing to say
- **WHEN** no SSO login runs out within an hour
- **THEN** a new shell prints nothing about AWS
