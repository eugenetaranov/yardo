# yardo-mcp-settings Specification

## Purpose
How a catalog MCP server's settings are asked for, without an editor.

## Requirements

### Requirement: Settings form
Adding a catalog server, its **Edit its settings** action and `sudo yardo mcp edit <server>` SHALL ask for its settings in a form, unless the spec has a picker (AWS profile, Kubernetes context), which SHALL go first. The fields SHALL be the spec skeleton's `KEY=` lines, labelled in words without the spec's prefix, each with the comment above it (at most six lines). Its `#KEY=` options SHALL be behind an **Advanced settings** question. Secret keys SHALL be typed without echo; a secret already set SHALL be kept unless typed over, and its value never shown. Values of `*_URL` keys SHALL start with `http://` or `https://`. Only the values that changed SHALL be written. Esc SHALL leave the file as it was. **Open its settings file** and `--file` SHALL open the editor instead.

#### Scenario: Adding Jira
- **WHEN** the user adds Jira and fills in its URL, email and API token
- **THEN** `~/.mcp/jira/env` has the three values, the options stay commented out, and the server registers

#### Scenario: Required value left empty
- **WHEN** the API token is left empty
- **THEN** yardo asks whether to go back, with the URL and email still filled in, or save and finish later, saying the server won't register until it's filled in

#### Scenario: Editing keeps the token
- **WHEN** the user edits a Jira server and changes only its URL
- **THEN** the token in its env is unchanged

### Requirement: Registered is not signed in
A server that registered SHALL be reported as registered, saying its token or login is checked on its first call.

#### Scenario: Registered with a wrong token
- **WHEN** a GitHub server registers with a revoked token
- **THEN** yardo says it registered and that its token is checked on its first call, not that it works
