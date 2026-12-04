# Cloudflare — the whole Cloudflare API: DNS, Workers, R2, D1, KV, WAF,
# Zero Trust and the rest, through search and execute tools (Cloudflare's
# hosted server; remote HTTP).
# https://developers.cloudflare.com/agents/model-context-protocol/mcp-servers-for-cloudflare
DESCRIPTION="Cloudflare: the whole Cloudflare API (DNS, Workers, R2, D1, KV, WAF, Zero Trust)"
KIND=http
URL=https://mcp.cloudflare.com/mcp
AUTH=bearer
AUTH_TOKEN_VAR=CLOUDFLARE_API_TOKEN
REQUIRED="CLOUDFLARE_API_TOKEN"
skeleton() {
  cat <<'SKEL'
# Cloudflare — an API token: https://dash.cloudflare.com/profile/api-tokens
# (or an account token: Manage Account › Account API Tokens). The agents
# can do what the token can: give it only the permissions they need, with
# Read ones for a look-only server (e.g. Zone: DNS Read, Account: Workers
# Scripts Read), scoped to the zones and accounts they work on.
CLOUDFLARE_API_TOKEN=
SKEL
}
