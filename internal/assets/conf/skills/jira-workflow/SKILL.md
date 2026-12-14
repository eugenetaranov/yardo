---
name: jira-workflow
description: Creates Jira issues the way the project does (its title prefix such as [Devops], [AWS] or [Alice/AWS], its issue type and epic) and moves the user's issues through their workflow. Use when the user asks to create, file or open a Jira issue or ticket; when they start working on one ("let's work on ABC-123", "pick up ABC-123") to put it in the active sprint, assign it to them, get a story point estimate and take it In Progress; and when they finish one or ask to move it on ("done with ABC-123", "move it to review", "close it") to check its pull requests are merged and move it to the next stage.
license: MIT
metadata:
  source: yardo
---

# Jira workflow

Three procedures: **Create** a new issue, **Start** work on one, **Finish**
it. Do each step without being asked, and end with one short report. How a
ticket is worded is the jira-tickets skill's: follow it.

**Talking to Jira.** With Jira MCP tools at hand (jira_get_issue,
jira_transition_issue, jira_search…), use them. Otherwise use
`scripts/jira METHOD PATH [JSON]` (next to this file), Jira's REST API; the
calls each step needs are in `reference.md`. It takes `JIRA_URL`,
`JIRA_USERNAME` (the account's email) and `JIRA_API_TOKEN` from the
environment, else `~/.config/jira-workflow/env`, else the Jira MCP server's
`~/.mcp/jira/env`, and never prints the token. Missing or rejected: stop and
pass on what it said; never ask for the token in the chat.

**Notes.** Each Jira is set up its own way. Read
`~/.config/jira-workflow/notes.md` first, and keep what you learn there
(make it when it isn't there): the default project, each project's board,
story points field, issue type and epic for new issues, title prefixes,
and the transitions taken (e.g. Backlog → Skip refinement → Proceed → In
Progress). Look up only what's missing or turns out wrong, then fix the
notes. Transition ids differ by project and issue type: always match
transitions by name. Never put credentials in the notes.

## Create

1. **Learn the title prefixes** from the project's recent issues
   (`reference.md`). The most used, and how they're written (case, `/`
   between an area and its part: `[Alice/AWS]`), are the guideline. None in
   use: add none.
2. **Pick the prefix** from what the issue is about. Sure: use it and say
   so. Two could fit, or none clearly does: ask, offering the likely ones. A
   title with one already: keep it, matching only the project's spelling
   (`[DevOps]` → `[Devops]`); never stack a second.
3. **Write it** as jira-tickets says. Issue type and epic: what the user
   said, else the notes, else what the user's recent issues in the project
   use (ask when they differ). Story points only when the user gave them.
4. **Confirm first**: show the title, type, epic and description; create
   once the user agrees (several: show all, confirm once).
5. **Create it**, then give the key and its link (`<JIRA_URL>/browse/<KEY>`),
   and offer **Start** when the user is about to work on it. A field it
   refuses: check what the issue type takes, and ask.

## Start

1. **Read it**: status, assignee, story points, sprint.
2. **Into the active sprint** of the project's board, unless it's in it. A
   kanban board has none: skip. No active sprint, or several: ask.
3. **Assign it to the user**, unless it's theirs. Someone else's: ask
   before taking it over.
4. **Story points**: empty: propose an estimate (from the summary and
   description, on 1, 2, 3, 5, 8) and set it once the user confirms or gives
   theirs. Set: keep it, and say it.
5. **In Progress**: follow the transitions by name until the status is In
   Progress (or what the workflow calls it). Already there or past it:
   leave it. Read the status again to confirm.

## Finish

When the user says it's done, or asks to move it on.

1. **Its pull requests must be merged**: look in Jira's development panel
   and on GitHub. One still open: list it, and don't move the issue until
   the user says so.
2. **One stage on**: the transition to the stage after In Progress,
   usually Code Review, In Review, Testing or QA; more than one could fit:
   ask. Done or Closed only when the user asked to close it.
3. Read the status again, and report it with the pull requests found.

## Report

One short list: what changed (sprint, assignee, story points, status from →
to), what was so already, and what's left for the user (an open PR, an
estimate to give).
