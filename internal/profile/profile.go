// Package profile reads and writes yardo profiles: a TOML file of
// picks and plain settings that one machine exports and another applies.
// A profile is data only (no commands) and holds no secrets.
package profile

import (
	"bytes"
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/mcp"
)

// Profile is one profile file.
type Profile struct {
	// Name makes the profile a layer: applying a profile with the same
	// name again replaces the picks it set before.
	Name string `toml:"name,omitempty"`
	// User is the account to set up (created if missing).
	User      string   `toml:"user,omitempty"`
	Picks     []string `toml:"picks"`
	MiseExtra []string `toml:"mise_extra"`
	Git       *Git     `toml:"git"`
	System    *System  `toml:"system"`
	MCP       *MCP     `toml:"mcp"`
	// Dotfiles is the dotfiles item's repo (a personal profile's).
	Dotfiles *Dotfiles `toml:"dotfiles,omitempty"`
	// GitKey is the git hosts the key sent with yardo gitkey is for (the
	// key itself never is here).
	GitKey *GitKey `toml:"gitkey,omitempty"`
	// SSHAcceptNew: ssh trusts hosts it hasn't seen before without asking
	// (Settings › Accept new hosts' SSH keys).
	SSHAcceptNew *bool `toml:"ssh_accept_new,omitempty"`
	// Sessions is the session an ssh login gets: "tmux", "zellij" or
	// "off" (Settings › Session on login).
	Sessions string `toml:"sessions,omitempty"`
	// Lock pins versions (export --lock).
	Lock *answers.Lock `toml:"lock,omitempty"`
}

// Git is the git identity.
type Git struct {
	Name  string `toml:"name"`
	Email string `toml:"email"`
}

// System holds machine settings.
type System struct {
	TZ string `toml:"tz"`
	// DevPorts was for the ufw item, which is gone: ignored with a warning.
	DevPorts []string `toml:"dev_ports,omitempty"`
}

// GitKey lists the git hosts the git SSH key is used for.
type GitKey struct {
	Hosts []string `toml:"hosts"`
}

// Dotfiles is a dotfiles repo.
type Dotfiles struct {
	Repo string `toml:"repo"`
}

// MCP holds the MCPJungle settings.
type MCP struct {
	Servers    []string `toml:"servers"`
	Listen     string   `toml:"listen"`
	WireAgents *bool    `toml:"wire_agents"`
}

// systemName is goos as people say it.
func systemName(goos string) string {
	if goos == "darwin" {
		return "macOS"
	}
	return "Linux"
}

// Parse reads a profile. An unknown key is an error naming it, so a typo
// doesn't quietly do nothing.
func Parse(name string, b []byte) (*Profile, error) {
	var p Profile
	md, err := toml.NewDecoder(bytes.NewReader(b)).Decode(&p)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		keys := make([]string, len(und))
		for i, k := range und {
			keys[i] = k.String()
			if secretKey(k[len(k)-1]) {
				return nil, fmt.Errorf("%s: %s looks like a secret: profiles never hold secrets (yardo asks for them, or leaves them for you to fill in)", name, k)
			}
		}
		return nil, fmt.Errorf("%s: unknown key %s", name, strings.Join(keys, ", "))
	}
	if p.Sessions != "" && p.Sessions != "tmux" && p.Sessions != "zellij" && p.Sessions != "off" {
		return nil, fmt.Errorf("%s: sessions %q: want tmux, zellij or off", name, p.Sessions)
	}
	if p.MCP != nil && p.MCP.Listen != "" && p.MCP.Listen != "127.0.0.1" && p.MCP.Listen != "0.0.0.0" && p.MCP.Listen != "tailscale" {
		return nil, fmt.Errorf("%s: mcp.listen %q: want 127.0.0.1, tailscale or 0.0.0.0", name, p.MCP.Listen)
	}
	if p.MCP != nil {
		for _, srv := range p.MCP.Servers {
			if _, _, err := mcp.Instance(srv); err != nil {
				return nil, fmt.Errorf("%s: mcp.servers: %w", name, err)
			}
		}
	}
	if p.GitKey != nil {
		for _, h := range p.GitKey.Hosts {
			if !answers.ValidHost(h) {
				return nil, fmt.Errorf("%s: gitkey.hosts: %q is not a host name", name, h)
			}
		}
	}
	if p.Dotfiles != nil && p.Dotfiles.Repo != "" {
		if err := answers.CheckRepo(p.Dotfiles.Repo); err != nil {
			return nil, fmt.Errorf("%s: dotfiles.repo: %w", name, err)
		}
	}
	if p.Lock != nil {
		if err := p.Lock.Check(); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if p.Name != "" && !layerName.MatchString(p.Name) {
		return nil, fmt.Errorf("%s: name %q: want letters, digits, '.', '_' or '-'", name, p.Name)
	}
	if p.User != "" && !ValidUser(p.User) {
		return nil, fmt.Errorf("%s: user %q is not a valid user name", name, p.User)
	}
	return &p, nil
}

var (
	layerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	userName  = regexp.MustCompile(`^[a-z][-a-z0-9_]{0,31}$`)
)

// ValidName reports whether name can name a profile (a layer).
func ValidName(name string) bool { return layerName.MatchString(name) }

// ValidUser reports whether name is a user name yardo will create
// (Debian's default NAME_REGEX, without the trailing '$').
func ValidUser(name string) bool { return userName.MatchString(name) }

// Apply adds the profile to the saved answers: picks and extra mise tools
// accumulate, settings replace. Picks are migrated (old ids) and the ones
// not in the catalog are skipped with a warning. A named profile replaces
// its earlier layer: dropped are the picks it no longer lists, which
// leave the answers (they stay installed).
func (p *Profile) Apply(a *answers.Answers, c *catalog.Catalog) (dropped, warnings []string) {
	picks, notes := answers.MigratePicks(p.Picks)
	warnings = append(warnings, notes...)
	// The hosts the sent key is for: GitHub, GitLab and Bitbucket with
	// their key in ~/.ssh/identities (their items picked), others with the
	// gitkey item. A gitkey pick without hosts is the old item's default,
	// GitHub.
	if p.GitKey != nil || slices.Contains(picks, "gitkey") {
		var hosts []string
		if p.GitKey != nil {
			hosts = p.GitKey.Hosts
		}
		picks = answers.Merge(slices.DeleteFunc(picks, func(id string) bool { return id == "gitkey" }), a.GiveKeyTo(hosts))
	}
	var keep []string
	for _, id := range picks {
		if id == "gitkey" { // other hosts than the host items'
			keep = append(keep, id)
			continue
		}
		if it := c.Elsewhere(id); it != nil && !it.Hidden() {
			warnings = append(warnings, fmt.Sprintf("profile: %s is not available on %s; skipped", id, systemName(runtime.GOOS)))
			continue
		}
		if it := c.Item(id); it == nil || it.Hidden() {
			warnings = append(warnings, fmt.Sprintf("profile: %q is not a yardo item; skipped", id))
			continue
		}
		if slices.Contains(a.Declined, id) {
			warnings = append(warnings, fmt.Sprintf("profile: %s skipped: you uninstalled it (add it on Tools to have it again)", id))
			continue
		}
		keep = append(keep, id)
	}
	// New git hosts get a key of their own: a profile asks nothing.
	a.NewGitHosts(keep)
	if p.Name != "" {
		dropped = a.SetLayer(p.Name, keep)
	} else {
		a.Pick(keep)
	}
	if p.User != "" {
		a.User = p.User
	}
	if p.Dotfiles != nil && p.Dotfiles.Repo != "" {
		a.Dotfiles = p.Dotfiles.Repo
	}
	if p.SSHAcceptNew != nil {
		a.SSHAcceptNew = map[bool]string{true: "on"}[*p.SSHAcceptNew]
	}
	if p.Sessions != "" {
		a.Session = p.Sessions
	}
	a.MiseExtra = answers.Merge(a.MiseExtra, p.MiseExtra)
	if p.Git != nil {
		if p.Git.Name != "" {
			a.Git.Name = p.Git.Name
		}
		if p.Git.Email != "" {
			a.Git.Email = p.Git.Email
		}
	}
	if p.System != nil && p.System.TZ != "" {
		a.TZ = p.System.TZ
	}
	if p.System != nil {
		if len(p.System.DevPorts) > 0 {
			warnings = append(warnings, "profile: system.dev_ports is ignored: yardo no longer sets up a firewall")
		}
	}
	if p.MCP != nil {
		a.MCPServers = answers.Merge(a.MCPServers, answers.MigrateMCPServers(p.MCP.Servers))
		if p.MCP.Listen != "" {
			a.MCPListen = p.MCP.Listen
		}
		if p.MCP.WireAgents != nil {
			v := *p.MCP.WireAgents
			a.WireAgents = &v
		}
	}
	return dropped, warnings
}

// Export writes the saved answers as a profile named name (a layer; ""
// for none), with lock's versions when it pins any.
func Export(a *answers.Answers, lock *answers.Lock, name string) []byte {
	p := Profile{Name: name, Picks: a.Picks, MiseExtra: a.MiseExtra}
	if !lock.Empty() {
		p.Lock = lock
	}
	if a.Git.Name != "" || a.Git.Email != "" {
		p.Git = &Git{Name: a.Git.Name, Email: a.Git.Email}
	}
	if a.TZ != "" {
		p.System = &System{TZ: a.TZ}
	}
	if a.Dotfiles != "" {
		p.Dotfiles = &Dotfiles{Repo: a.Dotfiles}
	}
	if a.SSHAcceptNew == "on" {
		on := true
		p.SSHAcceptNew = &on
	}
	p.Sessions = a.Session
	if hosts := a.SentKeyHosts(); len(hosts) > 0 {
		p.GitKey = &GitKey{Hosts: hosts}
	}
	if len(a.MCPServers) > 0 || a.MCPListen != "" || a.WireAgents != nil {
		p.MCP = &MCP{Servers: a.MCPServers, Listen: a.MCPListen, WireAgents: a.WireAgents}
	}
	var buf bytes.Buffer
	buf.WriteString("# yardo profile v1: apply with `sudo yardo --profile <file> --yes`.\n")
	buf.WriteString("# Data only: picks and settings, never secrets.\n")
	if name == "" {
		buf.WriteString("# Unnamed: applying it again only adds picks. Add `name = \"team\"` (or export\n")
		buf.WriteString("# with --name) so a changed profile also drops the picks it no longer lists.\n")
	}
	enc := toml.NewEncoder(&buf)
	enc.Indent = ""
	if p.Picks == nil {
		p.Picks = []string{}
	}
	_ = enc.Encode(p)
	return buf.Bytes()
}

// secretKey reports whether a key name looks like it holds a secret.
func secretKey(k string) bool {
	k = strings.ToUpper(k)
	for _, w := range []string{"TOKEN", "SECRET", "PASSWORD", "PASSWD", "APIKEY", "API_KEY", "AUTHKEY", "AUTH_KEY", "PRIVATE"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return strings.HasSuffix(k, "_KEY") || strings.HasSuffix(k, "_KEY_ID")
}

// Equal reports whether two answers pick and set the same (for tests and
// --verify against a profile).
func Equal(a, b *answers.Answers) bool {
	return slices.Equal(a.Picks, b.Picks) && slices.Equal(a.MiseExtra, b.MiseExtra) &&
		a.Git == b.Git && a.TZ == b.TZ && slices.Equal(a.MCPServers, b.MCPServers) && a.MCPListen == b.MCPListen
}
