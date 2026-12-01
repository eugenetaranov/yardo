// Package answers reads and writes yardo's saved answers,
// /var/lib/yardo/answers.json: everything ever picked, and the plain
// settings that go with it. Never a secret. The file is data: it is only
// parsed, never run.
package answers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Version is the answers.json format this package reads and writes.
const Version = 1

// File and Legacy are the answer files' names in the state directory.
// Legacy is the shell-format file yardo wrote before v0.39; it is
// converted to File once and kept as Legacy+".old".
const (
	File   = "answers.json"
	Legacy = "answers"
)

// Answers is answers.json. The JSON shape is shared with the bash
// installer (picker.py), so both can read what the other wrote.
type Answers struct {
	Version   int      `json:"version"`
	User      string   `json:"user"`
	Picks     []string `json:"picks"`
	MiseExtra []string `json:"mise_extra"`
	MCPListen string   `json:"mcp_listen"`
	// MCPDomain is the gateway's domain name when MCPListen is "public"
	// (HTTPS by Caddy).
	MCPDomain string `json:"mcp_domain,omitempty"`
	// Accent is the user's accent colour (steps.Accents), in yardo and
	// their shell: "" is coral.
	Accent string `json:"accent,omitempty"`
	// Theme is the look of yardo's screens (tui.Looks; "" is Classic).
	Theme      string   `json:"theme,omitempty"`
	MCPServers []string `json:"mcp_servers"`
	// WireAgents: nil means never asked.
	WireAgents *bool  `json:"wire_agents"`
	Git        Git    `json:"git"`
	TZ         string `json:"tz"`
	// DockerPorts is where containers' published ports can be reached
	// from: "" (everywhere), "vpn" or "local". Machine-wide.
	DockerPorts string   `json:"docker_ports,omitempty"`
	GitHub      GitHost  `json:"github"`
	GitLab      GitHost  `json:"gitlab,omitzero"`
	Bitbucket   GitHost  `json:"bitbucket,omitzero"`
	NPM         NPM      `json:"npm"`
	Registries  []string `json:"registries"`
	// Prompt is the zsh prompt: "p10k" (also "") or "starship".
	Prompt string `json:"prompt,omitempty"`
	// Session is the session an ssh login gets, as yardo last set it
	// (Settings, a profile): "tmux", "zellij" or "off"; "" leaves
	// ~/.config/yardo/session to the login's question.
	Session string `json:"session,omitempty"`
	// EditorTheme is Vim's and Neovim's colour scheme, as Settings last
	// set it (a key of steps.EditorThemes); "" leaves Neovim's Tokyo
	// Night and Vim's own colours.
	EditorTheme string `json:"editor_theme,omitempty"`
	// Dotfiles is the user's dotfiles repo (cloned to ~/.dotfiles).
	Dotfiles string `json:"dotfiles,omitempty"`
	// SSHAcceptNew is "on" when ssh trusts a host it hasn't seen before
	// without asking (still refusing a changed key); "" asks.
	SSHAcceptNew string `json:"ssh_accept_new,omitempty"`
	// GitKeyHosts are other git hosts the sent SSH key (yardo gitkey) is
	// used for, besides GitHub, GitLab and Bitbucket in the "sent" mode.
	GitKeyHosts []string `json:"gitkey_hosts,omitempty"`
	// GitCustom are the user's own git hosts, one account each.
	GitCustom []GitCustom `json:"git_custom,omitempty"`
	// Layers are the picks each named profile set, by its name. Applying
	// a profile with that name again replaces its layer (SetLayer).
	Layers map[string][]string `json:"layers,omitempty"`
	// Hand are picks made by hand, or by an unnamed profile, that a named
	// layer also lists: no layer drops them. A pick in no layer is a hand
	// pick too, so this stays short.
	Hand []string `json:"hand,omitempty"`
	// Declined are items the user uninstalled that a named profile lists:
	// applying it again skips them, until they're added by hand.
	Declined []string `json:"declined,omitempty"`
	// Base is the catalog's base (catalog.BaseRev) these picks have had
	// added: a newer one adds what it brings, once.
	Base int `json:"base,omitempty"`
	// MCPPort is the user's MCPJungle port (kept in system.json).
	MCPPort int `json:"-"`
}

// Git is the git identity.
type Git struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// GitHost holds how the VM reaches a git host. Key is the key chosen for
// it: a path (~/.ssh/identities/<host item>, made or given here, or one of
// the user's under ~/.ssh) or "none" (no key here: a forwarded agent, or
// HTTPS). Without one, Mode is what an earlier yardo set up, kept as it
// was: "" (~/.ssh/id_ed25519), agent, key (~/.ssh/<host item>), sent
// (~/.ssh/yardo_git_key, sent with yardo gitkey) or token (HTTPS).
type GitHost struct {
	Mode string `json:"mode"`
	Key  string `json:"key,omitempty"`
	// Host is a self-managed GitLab ("" = gitlab.com).
	Host string `json:"host,omitempty"`
	// Name and Email are the commit name and email for repositories whose
	// remote is on this host ("": the global ones).
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
}

// GitCustom is a git host of the user's (Custom on the Git tab): its
// address, and its key and identity as a provider's. Its id is its host.
type GitCustom struct {
	// Host is its name; Port its SSH port (0: 22); User the SSH user
	// ("": git).
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
	User string `json:"user,omitempty"`
	GitHost
}

// SSHUser is c's SSH user.
func (c GitCustom) SSHUser() string {
	if c.User == "" {
		return "git"
	}
	return c.User
}

// Addr is c's host, with ":port" when it isn't 22.
func (c GitCustom) Addr() string {
	if c.Port == 0 || c.Port == 22 {
		return c.Host
	}
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

// NoKey is GitHost.Key for a host reached without a key here.
const NoKey = "none"

// GitProviders are the git host items, in order.
var GitProviders = []string{"github", "gitlab", "bitbucket"}

// IdentityKey is where yardo makes, or puts a given, key for the git host
// item id.
func IdentityKey(id string) string { return "~/.ssh/identities/" + id }

// GitHostOf is the git host item id's settings.
func (a *Answers) GitHostOf(id string) *GitHost {
	switch id {
	case "github":
		return &a.GitHub
	case "gitlab":
		return &a.GitLab
	case "bitbucket":
		return &a.Bitbucket
	}
	if c := a.CustomOf(id); c != nil {
		return &c.GitHost
	}
	return nil
}

// CustomOf is the custom git host id (its host name), nil when none.
func (a *Answers) CustomOf(id string) *GitCustom {
	for i := range a.GitCustom {
		if a.GitCustom[i].Host == id {
			return &a.GitCustom[i]
		}
	}
	return nil
}

// ProviderOf is the git host item reached at host ("" for another host).
func (a *Answers) ProviderOf(host string) string {
	switch host {
	case "github.com":
		return "github"
	case "bitbucket.org", "ssh.bitbucket.org":
		return "bitbucket"
	case a.GitLabHost():
		return "gitlab"
	}
	return ""
}

// NewGitHosts gives the git host items among ids that have no key chosen
// and were never set up (no Mode) their own key, ~/.ssh/identities/<id>:
// what a run that asks nothing (a profile, --yes) uses.
func (a *Answers) NewGitHosts(ids []string) {
	for _, id := range ids {
		if g := a.GitHostOf(id); g != nil && g.Key == "" && g.Mode == "" && !slices.Contains(a.Picks, id) {
			g.Key = IdentityKey(id)
		}
	}
}

// GitLabHost is the GitLab host name.
func (a *Answers) GitLabHost() string {
	if a.GitLab.Host != "" {
		return a.GitLab.Host
	}
	return "gitlab.com"
}

// SendKeyTo sets up the sent SSH key for hosts (none: github.com):
// GitHub, GitLab and Bitbucket switch to the "sent" mode, other hosts go
// in GitKeyHosts. It returns the items to pick: the host items, and the
// hidden gitkey item when other hosts need it.
func (a *Answers) SendKeyTo(hosts []string) (picks []string) {
	if len(hosts) == 0 {
		hosts = []string{"github.com"}
	}
	for _, h := range hosts {
		switch h {
		case "github.com":
			a.GitHub.Mode, picks = "sent", Merge(picks, []string{"github"})
		case "bitbucket.org":
			a.Bitbucket.Mode, picks = "sent", Merge(picks, []string{"bitbucket"})
		case a.GitLabHost():
			a.GitLab.Mode, picks = "sent", Merge(picks, []string{"gitlab"})
		default:
			a.GitKeyHosts, picks = Merge(a.GitKeyHosts, []string{h}), Merge(picks, []string{"gitkey"})
		}
	}
	return picks
}

// GiveKeyTo sets up a key given to yardo (yardo gitkey, a profile's
// gitkey hosts) for hosts (none: github.com): GitHub, GitLab and Bitbucket
// use ~/.ssh/identities/<item>, where it goes; other hosts go in
// GitKeyHosts (~/.ssh/yardo_git_key). It returns the items to pick, as
// SendKeyTo.
func (a *Answers) GiveKeyTo(hosts []string) (picks []string) {
	if len(hosts) == 0 {
		hosts = []string{"github.com"}
	}
	for _, h := range hosts {
		if id := a.ProviderOf(h); id != "" {
			a.GitHostOf(id).Key, picks = IdentityKey(id), Merge(picks, []string{id})
			continue
		}
		a.GitKeyHosts, picks = Merge(a.GitKeyHosts, []string{h}), Merge(picks, []string{"gitkey"})
	}
	return picks
}

// SentKeyHosts are the hosts the sent SSH key is for: the picked host
// items in the "sent" mode, then GitKeyHosts.
func (a *Answers) SentKeyHosts() []string {
	var out []string
	for _, h := range []struct {
		id, host string
		m        GitHost
	}{{"github", "github.com", a.GitHub}, {"gitlab", a.GitLabHost(), a.GitLab}, {"bitbucket", "bitbucket.org", a.Bitbucket}} {
		if h.m.Mode == "sent" && h.m.Key == "" && slices.Contains(a.Picks, h.id) {
			out = append(out, h.host)
		}
	}
	return Merge(out, a.GitKeyHosts)
}

// migrateGitKey turns a pick of the old gitkey item (one SSH key for the
// hosts in GitKeyHosts, github.com when none) into the host items.
func (a *Answers) migrateGitKey() (notes []string) {
	if !slices.Contains(a.Picks, "gitkey") && !slices.Contains(a.Hand, "gitkey") {
		return nil
	}
	if len(a.GitCustom) > 0 && len(a.GitKeyHosts) == 0 {
		return nil // picked for custom hosts (the Git tab), not the old item
	}
	hosts := a.GitKeyHosts
	a.GitKeyHosts = nil
	picks := a.SendKeyTo(hosts)
	if slices.Equal(picks, []string{"gitkey"}) {
		return nil // other hosts only: still the gitkey item
	}
	swap := func(l []string) []string {
		if i := slices.Index(l, "gitkey"); i >= 0 {
			l = Merge(slices.Delete(slices.Clone(l), i, i+1), picks)
		}
		return l
	}
	a.Picks, a.Hand = swap(a.Picks), swap(a.Hand)
	for n, l := range a.Layers {
		a.Layers[n] = swap(l)
	}
	return []string{fmt.Sprintf("The git SSH key is now part of the GitHub, GitLab and Bitbucket items (each asks how to reach it): picked %s with the key you send.", strings.Join(slices.DeleteFunc(slices.Clone(picks), func(p string) bool { return p == "gitkey" }), ", "))}
}

// NPM is the private npm registry's settings (its token is never saved).
type NPM struct {
	Scope    string `json:"scope"`
	Registry string `json:"registry"`
}

// PickMap maps catalog ids renamed, merged or removed since v0.29 to what
// replaced them.
var PickMap = map[string][]string{
	"kubectl": {"k8s"}, "kubectx": {"k8s"}, "helm": {"k8s"}, "k9s": {"k8s"},
	"shell":      {"zsh"}, // split into three in v0.38, one again in v0.2
	"typescript": {"node"},
	"kotlin":     {"java"},
	"editors":    {"neovim"}, // Vim gave way to Neovim, the one editor
	"chrony":     {},         // no longer an item: clock sync is the launcher's job
	"glab":       {"gitlab"}, // the GitLab item: glab and the SSH key
	"sshkey":     {},         // the GitHub, GitLab and Bitbucket items make the key
	// v0.2: one zsh item with its parts, tools folded into their bundles,
	// hardening always on.
	"p10k": {"zsh"}, "zshcfg": {"zsh"}, "fzftab": {"zsh"}, "shellcfg": {"zsh"}, "cli": {"zsh"}, "docs": {"zsh"},
	"tmuxcfg": {"tmux"}, "vimcfg": {"neovim"},
	"k8sextra": {"k8s"}, "krew": {"k8stools"}, "helmfile": {"k8stools"},
	"runners": {"devcli"}, "task": {"devcli"}, "yq": {"devcli"}, "http": {"devcli"},
	"pgcli": {"dbclients"}, "iaclint": {"terraform"},
	"agekey": {}, "sops": {}, "sops-install": {}, // sops and its age key are no longer items
	"needrestart": {}, // with security updates, which every machine gets
	"ufw":         {}, // no longer an item
	"act":         {}, // comes with the GitHub item
	"ctools":      {"docker"},
	"lint":        {"devcli"},
	"gitcfg":      {"gitid"},
	"lazygit":     {"gitid"}, // comes with the Git item
	"gitlab-cli":  {},        // comes with the GitLab item
	"agentsafe":   {"agentcfg"},
	"k3d":         {"k8s"},
	"kind":        {"k8s", "k8stools"},
	"gitops":      {"k8stools"},
	"devloop":     {"k8stools"},
	"talos":       {"k8stools"},
	"corpca":      {}, // no longer an item
	"registries":  {}, // no longer an item
	"iacscan":     {}, // checkov comes with Terraform; trivy is gone
	// no longer items: the less common languages, profiling
	"bun": {}, "deno": {}, "ruby": {}, "php": {}, "cpp": {}, "zig": {}, "dotnet": {}, "profiling": {},
	"npmrc":      {}, // no longer an item
	"monitoring": {}, // no longer an item
	"sudopw":     {}, // no longer an item
	// always applied now
	"autoupdate-tools": {},
	// servers, no longer items: a dev VM's choices are the tools on it
	"openvpn-server": {}, "wireguard-server": {}, "docker-api": {}, "k3s": {},
}

// pickNotes explain a migration to the user.
var pickNotes = map[string]string{
	"chrony":           "chrony is no longer an item (clock sync is set up when the machine is launched); this machine keeps the chrony it has.",
	"sshkey":           "The SSH key item is gone: ~/.ssh/id_ed25519 stays, and the GitHub, GitLab and Bitbucket items make it when they use it.",
	"ufw":              "The firewall (ufw) is no longer an item: yardo leaves this machine's ufw as it is (turn it off with 'sudo ufw disable').",
	"act":              "act is no longer an item of its own: it comes with the GitHub item; the one installed stays.",
	"sudopw":           "\"sudo asks for your password\" is no longer an item: yardo leaves this machine's sudo rules as they are.",
	"gitlab-cli":       "glab is no longer an item of its own: it comes with the GitLab item; the one installed stays.",
	"corpca":           "The internal CA bundle is no longer an item: certificates it installed stay trusted (remove them from /usr/local/share/ca-certificates and run 'sudo update-ca-certificates').",
	"monitoring":       "node_exporter + glances is no longer an item: what it installed stays (remove with 'sudo apt remove prometheus-node-exporter').",
	"editors":          "Vim is no longer an item: Neovim, set up the same way, replaces it. Vim and ~/.vimrc stay as they are.",
	"registries":       "Container registry logins are no longer an item: logins already made stay (sudo yardo forget still logs out of them); log in with 'docker login <registry>'.",
	"bun":              "Bun is no longer an item: the one installed stays, and the weekly tool updates still update it.",
	"deno":             "Deno is no longer an item: the one installed stays, and the weekly tool updates still update it.",
	"ruby":             "Ruby is no longer an item: the one installed stays, and the weekly tool updates still update it.",
	"php":              "PHP is no longer an item: what it installed stays (remove with 'sudo apt remove php-cli composer').",
	"cpp":              "C/C++ is no longer an item: gcc and make still come with the essentials; clang, cmake and gdb stay installed.",
	"zig":              "Zig is no longer an item: the one installed stays, and the weekly tool updates still update it.",
	"dotnet":           ".NET is no longer an item: the one installed stays, and the weekly tool updates still update it.",
	"profiling":        "Profiling (perf, valgrind, bpftrace) is no longer an item: what it installed stays.",
	"iacscan":          "The IaC scanners item is gone: checkov comes with the Terraform item, and trivy is no longer installed (the ones installed stay).",
	"openvpn-server":   "The OpenVPN server is no longer an item: it keeps running, without yardo (stop it: sudo systemctl disable --now openvpn-server@server yardo-vpn-nat; its profiles are in /srv/openvpn).",
	"wireguard-server": "The WireGuard server is no longer an item: it keeps running, without yardo (stop it: sudo systemctl disable --now wg-quick@yardo-wg; its configs are in /srv/wireguard).",
	"docker-api":       "The Docker API over TLS is no longer an item: if it was on, it stays on (turn it off: sudo rm /etc/systemd/system/docker.service.d/yardo-api.conf && sudo systemctl daemon-reload && sudo systemctl restart docker). Docker over SSH needs none of it.",
	"sops-install":     "sops + age is no longer an item: the ones installed stay, and the weekly tool updates still update them (or: mise unuse -g sops age).",
	"k3s":              "k3s is no longer an item: the cluster keeps running, without yardo (remove it: sudo /usr/local/bin/k3s-uninstall.sh).",
	"npmrc":            "The private npm registry is no longer an item: yardo's block in ~/.npmrc stays (sudo yardo forget still removes it); edit ~/.npmrc yourself.",
}

// MigratePicks applies PickMap, keeping order and dropping duplicates. It
// returns the notes for picks that went away.
func MigratePicks(picks []string) (out, notes []string) {
	seen := map[string]bool{}
	noted := map[string]bool{}
	for _, p := range picks {
		repl, ok := PickMap[p]
		if !ok {
			repl = []string{p}
		}
		for _, q := range repl {
			if !seen[q] {
				seen[q] = true
				out = append(out, q)
			}
		}
		if n, ok := pickNotes[p]; ok && !noted[n] {
			noted[n] = true
			notes = append(notes, n)
		}
	}
	return out, notes
}

// MCPRenamed are catalog MCP servers renamed, to their new names.
var MCPRenamed = map[string]string{"kubernetes": "k8s"}

// MigrateMCP is an MCP server entry under its spec's new name, when the
// spec was renamed; a label that led with the new name drops it
// (kubernetes:k8s-dev1 is k8s:dev1, named k8s-dev1 as before).
func MigrateMCP(entry string) string {
	spec, label, ok := strings.Cut(entry, ":")
	to, renamed := MCPRenamed[spec]
	if !renamed {
		return entry
	}
	if label = strings.TrimPrefix(label, to+"-"); !ok || label == to {
		return to
	}
	return fmt.Sprintf("%s:%s", to, label)
}

// MigrateMCPServers applies MigrateMCP, keeping order and dropping
// duplicates.
func MigrateMCPServers(entries []string) []string {
	var out []string
	for _, e := range entries {
		if e = MigrateMCP(e); !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// Read loads the saved answers from state, migrated. A missing file is
// empty answers. A legacy shell-format file is decoded (never run),
// converted to answers.json and kept as answers.old when state is
// writable. Warnings (skipped lines, migration notes) come back in notes.
func Read(state string) (a *Answers, notes []string, err error) {
	path := filepath.Join(state, File)
	legacy := filepath.Join(state, Legacy)
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		a = &Answers{}
		if err := json.Unmarshal(b, a); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", path, err)
		}
		if a.Version != Version {
			return nil, nil, fmt.Errorf("%s: version %d; this yardo reads %d", path, a.Version, Version)
		}
	case errors.Is(err, fs.ErrNotExist):
		lb, lerr := os.ReadFile(legacy)
		if errors.Is(lerr, fs.ErrNotExist) {
			return &Answers{Version: Version}, nil, nil
		}
		if lerr != nil {
			return nil, nil, lerr
		}
		a, notes = decodeLegacy(legacy, string(lb))
		if writable(state) {
			if err := Write(state, a); err != nil {
				return nil, nil, err
			}
			if err := os.Rename(legacy, legacy+".old"); err != nil {
				return nil, nil, err
			}
		}
	default:
		return nil, nil, err
	}
	a.clean()
	a.MCPServers = MigrateMCPServers(a.MCPServers)
	more := a.migrateGitKey()
	var mp []string
	a.Picks, mp = MigratePicks(a.Picks)
	more = append(more, mp...)
	a.Hand, _ = MigratePicks(a.Hand)
	for n, l := range a.Layers {
		a.Layers[n], _ = MigratePicks(l)
	}
	return a, append(notes, more...), nil
}

// clean drops list entries that aren't single words (the bash side splits
// them on spaces).
func (a *Answers) clean() {
	for _, l := range []*[]string{&a.Picks, &a.MiseExtra, &a.MCPServers, &a.Registries} {
		out := (*l)[:0]
		for _, s := range *l {
			if s != "" && !strings.ContainsAny(s, " \t\n") {
				out = append(out, s)
			}
		}
		*l = out
	}
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".w")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// Write saves a to state/answers.json (0600, atomically), creating state
// (0700) if needed.
func Write(state string, a *Answers) error {
	if err := os.MkdirAll(state, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(state, 0o700); err != nil {
		return err
	}
	a.Version = Version
	for _, l := range []*[]string{&a.Picks, &a.MiseExtra, &a.MCPServers, &a.Registries} {
		if *l == nil {
			*l = []string{}
		}
	}
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(state, File), append(b, '\n'), 0o600)
}

// writeAtomic writes b to path through a temp file, with mode.
func writeAtomic(path string, b []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Merge returns a's items followed by b's new ones (choices accumulate
// across runs).
func Merge(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, l := range [][]string{a, b} {
		for _, s := range l {
			if s != "" && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// Pick adds picks made by hand (or by an unnamed profile): no named
// profile drops them later.
func (a *Answers) Pick(ids []string) {
	for _, id := range ids {
		if a.inLayer(id, "") {
			a.Hand = Merge(a.Hand, []string{id})
		}
	}
	a.Picks = Merge(a.Picks, ids)
	a.Declined = slices.DeleteFunc(a.Declined, func(id string) bool { return slices.Contains(ids, id) })
}

// Uninstalled drops id from the picks, as Unpick, after it was
// uninstalled; when a named profile lists it, it's declined.
func (a *Answers) Uninstalled(id string) {
	a.Unpick([]string{id})
	if a.inLayer(id, "") {
		a.Declined = Merge(a.Declined, []string{id})
	}
}

// Unpick drops ids from the picks, so they stop being re-applied; what
// they installed stays. A named profile that lists one adds it back when
// applied again.
func (a *Answers) Unpick(ids []string) {
	drop := func(id string) bool { return slices.Contains(ids, id) }
	a.Picks = slices.DeleteFunc(a.Picks, drop)
	a.Hand = slices.DeleteFunc(a.Hand, drop)
}

// SetLayer makes ids the named profile's picks, replacing what it set
// before. It returns the picks the profile no longer lists that nothing
// else keeps (hand picks and other layers' picks stay); they leave Picks,
// so they stop being re-applied, but stay installed.
func (a *Answers) SetLayer(name string, ids []string) (dropped []string) {
	for _, id := range ids {
		// Picked before any layer claimed it: it's the user's own.
		if slices.Contains(a.Picks, id) && !a.inLayer(id, "") {
			a.Hand = Merge(a.Hand, []string{id})
		}
	}
	old := a.Layers[name]
	if a.Layers == nil {
		a.Layers = map[string][]string{}
	}
	a.Layers[name] = Merge(nil, ids)
	for _, id := range old {
		if !slices.Contains(ids, id) && !slices.Contains(a.Hand, id) && !a.inLayer(id, name) {
			dropped = append(dropped, id)
		}
	}
	a.Picks = slices.DeleteFunc(Merge(a.Picks, ids), func(id string) bool { return slices.Contains(dropped, id) })
	return dropped
}

// inLayer reports whether a named layer other than except lists id.
func (a *Answers) inLayer(id, except string) bool {
	for n, l := range a.Layers {
		if n != except && slices.Contains(l, id) {
			return true
		}
	}
	return false
}

var repoRe = regexp.MustCompile(`^(https://[^\s'"\\$` + "`" + `;]+|ssh://[^\s'"\\$` + "`" + `;]+|[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[A-Za-z0-9._/~-]+)$`)

// CheckRepo checks a git repo URL: https://, ssh:// or user@host:path.
func CheckRepo(u string) error {
	if !repoRe.MatchString(u) || strings.HasPrefix(u, "-") {
		return errors.New("want an https://, ssh:// or git@host:path repo URL")
	}
	return nil
}

var hostRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$`)

// ValidHost reports whether h is a host name (with an optional :port) for
// ~/.ssh/config.
func ValidHost(h string) bool { return hostRe.MatchString(h) }
