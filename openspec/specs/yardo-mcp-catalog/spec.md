# yardo-mcp-catalog Specification

## Purpose
How the MCP servers screen's catalog finds a server to add and names it.

## Requirements

### Requirement: Searchable catalog
The catalog that **Add a server** (or `n`) opens SHALL show a search line and take every printable key as the query. With no query it SHALL list the popular servers (GitHub, AWS, Kubernetes, Jira, Grafana, Linear, Slack, those in the catalog) under **Popular**, then the rest under **More integrations**. With a query it SHALL list the servers whose name, title or description contain it: name or title first, then those whose start, a word or the middle matches, then description matches. **+ Custom server** SHALL always be last. Each server SHALL show how many of it there are. Esc SHALL clear a query, and go back with none.

#### Scenario: Typing aws
- **WHEN** the user types `aws` in the catalog
- **THEN** AWS is listed first and chosen, and `q`, `j` and `k` type into the query

#### Scenario: No match
- **WHEN** nothing matches the query
- **THEN** the screen says so and Custom stays to choose

### Requirement: Adding by kind
Choosing a server with none of its kind yet and its name free SHALL add it named after its kind, without asking for a name. Choosing one with servers of its kind SHALL show them, each with its state, and **+ Add another**; enter on one SHALL open it, and Esc there SHALL come back. Adding another SHALL ask for its name, put in from the first AWS profile (an AWS server) or Kubernetes context (a Kubernetes server) no server of that kind is named after, which the user may keep or type over. The AWS profile or Kubernetes context picker SHALL then have the one the server is named after chosen.

#### Scenario: A second AWS account
- **WHEN** there's `aws` and `aws-development`, the profiles are `development` and `production`, and the user chooses AWS, then Add another
- **THEN** the name reads `production`, Enter adds `aws-production`, and the profile picker has `production` chosen
