# Jira REST calls

`J=<the skill's folder>/scripts/jira`; pipe through `jq` to keep it short.

## Finding things out

- Me: `$J GET /rest/api/3/myself` (`.accountId`).
- A project's boards: `$J GET "/rest/agile/1.0/board?projectKeyOrId=<PROJECT>"`
  (more than one: the scrum board, else ask).
- Story points field: `$J GET /rest/api/3/field`, the custom field named
  Story Points or Story point estimate; on a team-managed project, the one
  `$J GET /rest/api/3/issue/<KEY>/editmeta` lists.
- What an issue type takes: `$J GET "/rest/api/3/issue/createmeta/<PROJECT>/issuetypes"`,
  then `/issuetypes/<id>` for its fields.
- An issue's transitions: `$J GET /rest/api/3/issue/<KEY>/transitions`
  (`.transitions[] | {id, name, to: .to.name}`).
- The title prefixes in use:
  ```sh
  $J GET "/rest/api/3/search/jql?jql=$(jq -rn --arg q 'project = <PROJECT> AND created >= -90d ORDER BY created DESC' '$q|@uri')&fields=summary&maxResults=100" \
    | jq -r '.issues[].fields.summary' | grep -oE '^(\[[^]]+\] ?)+' | sort | uniq -c | sort -rn
  ```
- The issue types and epics the user's recent issues use: the same search
  with `assignee = currentUser()` and `fields=issuetype,parent`.

## Changing things

- Read: `$J GET "/rest/api/3/issue/<KEY>?fields=summary,status,assignee,issuetype,project,<points>"`;
  its sprint: `$J GET "/rest/agile/1.0/issue/<KEY>?fields=sprint,closedSprints"`.
- Active sprint: `$J GET "/rest/agile/1.0/board/<board>/sprint?state=active"`.
- Into a sprint: `$J POST /rest/agile/1.0/sprint/<sprint>/issue '{"issues":["<KEY>"]}'`.
- Assign: `$J PUT /rest/api/3/issue/<KEY>/assignee '{"accountId":"<id>"}'`.
- Story points: `$J PUT /rest/api/3/issue/<KEY> '{"fields":{"<points>":3}}'`.
- Transition: `$J POST /rest/api/3/issue/<KEY>/transitions '{"transition":{"id":"<id>"}}'`.
- Create (the epic is `parent` on most sites; the description in Atlassian
  Document Format, a paragraph per line, a bulletList for the criteria):
  ```sh
  $J POST /rest/api/3/issue "$(jq -n --arg s "<title>" '{fields:{project:{key:"<PROJECT>"},issuetype:{name:"<type>"},summary:$s,parent:{key:"<EPIC>"},
    description:{type:"doc",version:1,content:[{type:"paragraph",content:[{type:"text",text:"<line>"}]}]}}}')" | jq -r .key
  ```

## Pull requests

- Jira's development panel: the issue's numeric `id`, then
  `$J GET "/rest/dev-status/latest/issue/details?issueId=<id>&applicationType=GitHub&dataType=pullrequest"`.
- GitHub: `gh search prs "<KEY>" --json url,state,repository,title`.
