# Rundeck — your Rundeck or Runbook Automation (6.1.0 or later): jobs,
# executions, nodes, projects, ACLs and the docs (Rundeck's official server,
# rundeck/mcp; Docker).
# https://docs.rundeck.com/docs/mcp/
DESCRIPTION="Rundeck: your Rundeck's jobs, executions, nodes and projects (runs jobs)"
KIND=docker
IMAGE=rundeck/mcp:latest
REQUIRED="RUNDECK_URL RUNDECK_TOKEN"
# An update to a newer image that doesn't work with your Rundeck (at the
# API version picked) isn't taken: it lists your projects first, and keeps
# the image it has unless that answers 200.
UPDATE_CHECK='{"name":"api_call","arguments":{"endpoint":"projects"}}'
UPDATE_WANT='"status": 200'
skeleton() {
  cat <<'SKEL'
# Rundeck — its address as this machine reaches it, with https://
# (Rundeck or self-hosted Runbook Automation 6.1.0 or later).
RUNDECK_URL=

# An API token: User Profile › Generate API Token. Agents can do what its
# user can, running jobs included (deletes and ACL changes are confirmed
# first), so make it for a user whose ACL allows only what they need.
RUNDECK_TOKEN=

# The API version it calls, set by the Rundeck version picked (sudo yardo
# mcp edit <server> picks again): 59 for 6.1 or newer, 58 for 6.0, 46
# for 5.x, 41 for 4.x. An older Rundeck answers a newer one with 400.
RUNDECK_API_VERSION=59

# Optional
#RUNDECK_API_TIMEOUT_MS=30000
SKEL
}
