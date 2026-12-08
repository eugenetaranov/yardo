// Package paths is where yardo keeps things on each system: on Linux,
// machine-wide (yardo runs as root); on a Mac, in the user's home (yardo
// runs as the user).
package paths

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

// Paths are where yardo keeps things on one system.
type Paths struct {
	// State holds the answers, created.json and the addons held for
	// review; Log gets every command and its output.
	State, Log string
	// Share is where yardo extracts its files for the bash part and
	// mcp-sync; MCPCatalog the MCP server specs mcp-sync reads. Both are
	// read by shell scripts, so neither has a space in it.
	Share, MCPCatalog string
	// LocalCatalog holds local catalog additions (*.toml).
	LocalCatalog string
	// MCPEtc holds the MCP gateways' settings (<user>.env) and the specs
	// approved (<user>.approved), where mcp-sync reads them.
	MCPEtc string
}

// For is where yardo keeps things on the system goos, for the user whose
// home is home (on a Mac; Linux's paths are the machine's).
func For(goos, home string) Paths {
	if goos == "darwin" {
		data := filepath.Join(home, ".local", "share")
		return Paths{
			State:        filepath.Join(home, "Library", "Application Support", "yardo"),
			Log:          filepath.Join(home, "Library", "Logs", "yardo.log"),
			Share:        filepath.Join(data, "yardo"),
			MCPCatalog:   filepath.Join(data, "mcp-catalog"),
			LocalCatalog: filepath.Join(home, ".config", "yardo", "catalog.d"),
			MCPEtc:       filepath.Join(home, ".config", "yardo", "mcpjungle"),
		}
	}
	return Paths{
		State:        "/var/lib/yardo",
		Log:          "/var/log/yardo.log",
		Share:        "/usr/local/share/yardo",
		MCPCatalog:   "/usr/local/share/mcp-catalog",
		LocalCatalog: "/etc/yardo/catalog.d",
		MCPEtc:       "/etc/mcpjungle",
	}
}

// Here is where yardo keeps things on this system.
var Here = For(runtime.GOOS, home())

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

// HomeOf is the home of the user name: the account's, else where a new
// one's would be on the system goos.
func HomeOf(goos, name string) string {
	if u, err := user.Lookup(name); err == nil {
		return u.HomeDir
	}
	if goos == "darwin" {
		return "/Users/" + name
	}
	return "/home/" + name
}
