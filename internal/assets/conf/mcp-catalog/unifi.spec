# UniFi — your UniFi Network controller (a UDM, Cloud Gateway, Cloud Key or
# a standalone one): devices, clients, networks, Wi-Fi, firewall, stats
# (sirkirby's unifi-network-mcp, MIT; Docker).
# https://github.com/sirkirby/unifi-mcp/tree/main/apps/network
DESCRIPTION="UniFi: your UniFi Network's devices, clients, networks, Wi-Fi and firewall (read-only)"
KIND=docker
IMAGE=ghcr.io/sirkirby/unifi-network-mcp:latest
REQUIRED="UNIFI_NETWORK_HOST"
skeleton() {
  cat <<'SKEL'
# UniFi — the controller's address as this machine reaches it (on your LAN,
# or over a VPN to it): its IP or hostname, no https://.
UNIFI_NETWORK_HOST=
#UNIFI_NETWORK_PORT=443
#UNIFI_NETWORK_SITE=default

# A local admin made for this, without MFA (not a Ubiquiti cloud/SSO
# account): UniFi OS › Admins & Users › Create New, "Restrict to local
# access only". Most tools need it.
UNIFI_NETWORK_USERNAME=
UNIFI_NETWORK_PASSWORD=
# ... or, for inventory reads only, a local API key: Network › Settings ›
# Control Plane › Integrations › Create API Key
#UNIFI_NETWORK_API_KEY=

# Agents only read: nothing on the controller changes. false lets them
# create, change and delete (devices, networks, firewall rules, blocked
# clients), each change shown first and confirmed; then
# UNIFI_POLICY_DELETE=false (or UNIFI_POLICY_NETWORK_<CATEGORY>_<ACTION>)
# still holds some back.
UNIFI_NETWORK_READ_ONLY=true

# The controller's own certificate is self-signed, so it isn't checked by
# default; pin it instead (its SHA-256 fingerprint) or check a real one:
#UNIFI_NETWORK_SSL_FINGERPRINT=
#UNIFI_NETWORK_VERIFY_SSL=true

# Optional: auto, proxy (UniFi OS: UDM, Cloud Gateway) or direct (standalone)
#UNIFI_NETWORK_CONTROLLER_TYPE=auto
SKEL
}
