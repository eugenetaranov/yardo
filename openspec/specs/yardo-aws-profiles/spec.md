# yardo-aws-profiles Specification

## Purpose
Managing the user's AWS CLI profiles from the shell, on a machine reached over SSH: listing and switching them, adding SSO, key and role profiles, editing and deleting them, and seeing who a profile signs in as, with a selector for anything a command wasn't given.

## Requirements

### Requirement: The command names
With AWS tools installed, the shell SHALL have `aws-profile`, `aws-sso` and `aws-whoami`, in zsh and bash, each with `--help`. `aws_profile` SHALL still work for one release, as `aws-profile`, without being listed or completed. `aws-ec2-list`, `aws-list-rds`, `ec2ctl` and `aws-ssm-connect` SHALL keep their names.

#### Scenario: New names
- **WHEN** AWS tools are installed and the user opens a new shell
- **THEN** `aws-profile`, `aws-sso` and `aws-whoami` run, and `aws-profile --help` lists its subcommands

#### Scenario: Old name
- **WHEN** the user runs `aws_profile prod`
- **THEN** the shell switches to `prod` as `aws-profile prod` does

#### Scenario: Completion
- **WHEN** the user types `aws-profile rm ` and presses Tab in zsh
- **THEN** the profile names are offered

### Requirement: Selectors for what's missing
A command given too few arguments SHALL ask for each missing one in the terminal, with an up/down list (typing filters it) when the answer is one of known choices, and a text prompt otherwise, then go on. Esc or Ctrl-C SHALL stop with nothing changed. Without a terminal, it SHALL fail, naming what's missing.

#### Scenario: Delete without a name
- **WHEN** the user runs `aws-profile rm`
- **THEN** a list of the profiles opens, the arrow keys move it, and enter deletes the one picked after asking

#### Scenario: Cancelled
- **WHEN** the user runs `aws-profile add`, picks SSO, then presses Esc at the start URL
- **THEN** nothing in `~/.aws` changed

#### Scenario: No terminal
- **WHEN** a script runs `aws-profile rm` with no name and no terminal
- **THEN** it exits non-zero saying a profile name is needed

### Requirement: Listing and switching
`aws-profile` with no argument SHALL list every profile in `~/.aws/config` and `~/.aws/credentials` with its kind (SSO, role, keys, or other), account, region, and for SSO when its login runs out or that it has. Picking one SHALL switch this shell to it (`AWS_PROFILE`). `aws-profile NAME` SHALL switch straight to `NAME`. The list SHALL also offer new, edit, delete, log in and who-am-I on the selected profile.

#### Scenario: Switch
- **WHEN** the user runs `aws-profile` and picks `prod`
- **THEN** `echo $AWS_PROFILE` prints `prod` in the same shell

#### Scenario: Unknown name
- **WHEN** the user runs `aws-profile nope` and there's no such profile
- **THEN** it says there's no profile `nope`, and `AWS_PROFILE` is as it was

#### Scenario: SSO state in the list
- **WHEN** `prod` uses an SSO login that ran out
- **THEN** its row says the login ran out and how to log in

#### Scenario: No region
- **WHEN** the user switches to a profile with no region and `AWS_REGION` isn't set
- **THEN** it says how to add one

### Requirement: Adding a key profile
`aws-profile add` SHALL offer SSO, keys and role. For keys it SHALL ask the profile's name, access key ID, secret (not shown as typed) and region, write the keys to `~/.aws/credentials` and the region to `~/.aws/config`, both readable only by the user, then say who the profile signs in as.

#### Scenario: Keys
- **WHEN** the user adds a key profile `ci` with valid keys and region `eu-west-1`
- **THEN** `aws --profile ci sts get-caller-identity` works, and `~/.aws/credentials` is mode 0600

### Requirement: Adding a role profile
For a role, `aws-profile add` SHALL ask the name, the profile it's assumed from (a list), the role's ARN, and optionally an MFA device and an external ID, write the profile, then say who it signs in as.

#### Scenario: Role from SSO
- **WHEN** the user adds `audit` assumed from `shared-ReadOnly` with a role ARN
- **THEN** `~/.aws/config` has `[profile audit]` with `role_arn` and `source_profile = shared-ReadOnly`

### Requirement: Names are never overwritten
Adding SHALL NOT replace or change a profile or SSO login that exists. A name taken SHALL be asked again, with the next free one (`-2`, `-3`) offered.

#### Scenario: Taken
- **WHEN** the user adds a profile named `prod` and `prod` exists
- **THEN** it asks for another name, offering `prod-2`, and `prod` is unchanged

### Requirement: Editing and deleting
`aws-profile edit NAME` SHALL change a profile's region, output format or name; `aws-profile rm NAME` SHALL delete it from both files after asking. Each SHALL first copy the files it changes to `~/.aws/config.bak-<time>` (and `credentials.bak-<time>`), say where, and keep comments and other sections as they were. An SSO login no profile uses any more SHALL be offered for deletion too.

#### Scenario: Delete
- **WHEN** the user deletes `old` and confirms
- **THEN** `[profile old]` is gone from `~/.aws/config`, `[old]` from `~/.aws/credentials`, a backup of each is beside it, and the other sections and comments are unchanged

#### Scenario: Rename
- **WHEN** the user renames `dev` to `dev-admin`
- **THEN** `[profile dev-admin]` has `dev`'s settings, and profiles whose `source_profile` was `dev` now name `dev-admin`

### Requirement: Warnings about what uses a profile
Before deleting or renaming a profile, yardo SHALL say which kubeconfigs under `~/.kube` and which of the user's MCP servers use it, and SHALL NOT change them.

#### Scenario: Used by EKS
- **WHEN** the user deletes `prod` and `~/.kube/config/prod-us-east-1` runs `aws eks get-token --profile prod`
- **THEN** it names that kubeconfig before asking

### Requirement: Who a profile is
`aws-whoami [NAME]` SHALL print the account, its name when the account can be read, and the role or user ARN of `NAME` or the shell's current profile, and SHALL warn when it's an admin role (root, `AdministratorAccess`, or a role named like admin). An SSO login that ran out SHALL be offered there and then.

#### Scenario: Admin
- **WHEN** the user runs `aws-whoami` with a profile on `AdministratorAccess`
- **THEN** it prints the ARN and says it can change or delete anything in the account
