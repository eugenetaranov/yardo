# yardo-aws-mcp Specification

## Purpose
Giving agents AWS accounts through the AWS MCP servers, one server per account, and keeping them working across SSO logins that run out: what a server signs in as, what it says when its login ran out, and coming back after a login without the user restarting anything.

## Requirements

### Requirement: One server per account
Each AWS MCP server SHALL sign in with one profile, fixed in its settings; switching the shell's profile SHALL NOT change what any server signs in as.

#### Scenario: Shell switch
- **WHEN** server `aws-prod` uses profile `prod` and the user runs `aws-profile dev`
- **THEN** `aws-prod` still signs in as `prod`

### Requirement: Servers from several profiles at once
Adding an AWS server SHALL let the user pick several profiles (a list) and SHALL add one server for each, named `aws-<profile>` (the profile's name in lower case, other characters `-`, at most 24 after `aws-`), skipping a name taken. After adding SSO profiles, `aws-profile add` SHALL offer to give agents those accounts, saying the command that does it (`sudo yardo mcp aws <profile>…`; with no profile named, it asks with a list).

#### Scenario: Two at once
- **WHEN** the user adds AWS servers and picks `prod-ReadOnlyAccess` and `dev-ReadOnlyAccess`
- **THEN** servers `aws-prod-readonlyaccess` and `aws-dev-readonlyaccess` register, each signing in with its profile

### Requirement: Role warnings, never refusals
Picking profiles for servers SHALL mark read-only roles as recommended and SHALL warn, for an admin role, that the agent can change or delete anything the role can; it SHALL NOT refuse one.

#### Scenario: Admin
- **WHEN** the user picks a profile on `AdministratorAccess` for a server
- **THEN** a warning says so, and the server is added when the user goes on

### Requirement: A server's login on its screen
An AWS server's screen and the dashboard SHALL show its profile, its account, and for an SSO profile when its login runs out or that it has, with the command to log in.

#### Scenario: Ran out
- **WHEN** `aws-prod`'s SSO login ran out
- **THEN** its screen and the dashboard say the login ran out and `aws-sso login <login>`

### Requirement: A login that ran out is said as one
When an AWS server fails while its SSO login has run out, yardo SHALL say the login ran out and how to log in, whatever the error says, including "Unknown tool" from a server that was running when the login ran out.

#### Scenario: Running server
- **WHEN** `aws-prod` started while its login was valid, the login ran out, and a call fails with "Unknown tool: aws___run_script"
- **THEN** `yardo mcp status` and its screen say its login ran out, not that a tool is missing

### Requirement: Servers come back after a login
After the user logs in again (`aws-sso login` or `aws sso login`), the AWS servers and the Kubernetes servers whose EKS clusters sign in with that login SHALL work again within a minute, without the user running anything else; servers that don't use it SHALL NOT restart.

#### Scenario: After a login
- **WHEN** `aws-prod`'s login ran out, then the user runs `aws-sso login`
- **THEN** within a minute a call through `aws-prod` works, and `github` wasn't restarted

#### Scenario: EKS
- **WHEN** `k8s-prod`'s kubeconfig signs in with profile `prod`, whose login ran out, and the user logs in again
- **THEN** `k8s-prod` lists pods again within a minute

### Requirement: A login refreshes inside the server
The AWS and Kubernetes servers SHALL read `~/.aws` read-only, except `~/.aws/sso/cache`, which they SHALL be able to write, so an SSO login that refreshes itself keeps working for as long as its session lasts.

#### Scenario: Refresh
- **WHEN** a server's profile uses an SSO login with a refresh token and the access token runs out while the session hasn't
- **THEN** the server's calls keep working, and `~/.aws/config` is unchanged
