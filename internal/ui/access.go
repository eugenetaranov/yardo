package ui

// Reach is who can reach something, said the same on every screen: an
// access value ("" is Docker's everywhere) to its words.
var Reach = map[string]string{
	"": "everywhere", "all": "everywhere", "0.0.0.0": "everywhere, plain HTTP",
	"vpn": "this machine + VPNs", "tailscale": "this machine + VPNs",
	"local": "this machine only", "127.0.0.1": "this machine only",
	"public": "the internet, at a domain (HTTPS)",
}

// what each access choice means, in a sentence.
var accessSay = map[string]map[string]string{
	"mcp": {
		"127.0.0.1": "Only programs on this machine. Covers the gateway and ~/pages, not Docker's ports.",
		"vpn":       "Your computer too, over Tailscale, NetBird, WireGuard or OpenVPN, with a token.",
		"public":    "Anyone with a token, over HTTPS at your domain name.",
		"0.0.0.0":   "Anyone who can reach this machine, with a token, over plain HTTP.",
	},
	"ports": {
		"all":   "docker run -p 8080:80: :8080 is open to every network (Docker's default).",
		"vpn":   "docker run -p 8080:80: :8080 only from this machine and your VPNs.",
		"local": "docker run -p 8080:80: :8080 only from this machine.",
	},
}
