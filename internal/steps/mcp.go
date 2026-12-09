package steps

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/paths"
)

// MCPJungle runs per user, as mcpjungle@<user> on the user's port (from
// system.json). Its server catalog and mcp-sync are shared (the same
// places as tack-roles' ai-tools role).
var mcpCatalog = paths.Here.MCPCatalog

const (
	mcpSync   = "/usr/local/bin/mcp-sync"
	mcpUnit   = "/etc/systemd/system/mcpjungle@.service"
	mcpEnvDir = "/etc/mcpjungle"
	// oldMCPUnit is Phase 1's single gateway, replaced by its user's instance.
	oldMCPUnit = "/etc/systemd/system/mcpjungle.service"
)

func init() {
	RegisterGo("mcp_files", func(catalog.Step) Step { return mcpFilesStep{} })
	RegisterGo("mcpjungle_unit", func(catalog.Step) Step { return mcpUnitStep{} })
	RegisterGo("mcp_wait", func(catalog.Step) Step { return mcpWaitStep{} })
	RegisterGo("mcp_auth", func(catalog.Step) Step { return mcpAuthStep{} })
	RegisterGo("mcp_firewall", func(catalog.Step) Step { return mcpFirewallStep{} })
	RegisterGo("docker_ports", func(catalog.Step) Step { return dockerPortsStep{} })
	RegisterGo("mcp_public", func(catalog.Step) Step { return mcpPublicStep{} })
	RegisterGo("mcp_servers", func(catalog.Step) Step { return mcpServersStep{} })
	RegisterGo("mcp_wire", func(catalog.Step) Step { return mcpWireStep{} })
	RegisterGo("mcp_sync", func(catalog.Step) Step { return mcpSyncStep{} })
	RegisterGo("mcp_user", func(catalog.Step) Step { return mcpUserStep{} })
}

// On a Mac the gateway is the user's own: launchd runs it as them (no
// service user, no root), its binary and mcp-sync in ~/.local/bin, its
// settings in ~/.config/yardo/mcpjungle. Linux's are the machine's.
func onMac(e *Env) bool { return e.OS == "darwin" }

// MCPSync is mcp-sync's path on the system goos, for the user whose home
// is home.
func MCPSync(goos, home string) string {
	if goos == "darwin" {
		return filepath.Join(home, ".local", "bin", "mcp-sync")
	}
	return mcpSync
}

func mcpSyncPath(e *Env) string { return MCPSync(e.OS, e.Home) }

// mcpjungleBin is the gateway's binary (and CLI): on a Mac yardo's pinned
// one by its path, not another on the PATH.
func mcpjungleBin(e *Env) string {
	if onMac(e) {
		return filepath.Join(e.Home, ".local", "bin", "mcpjungle")
	}
	return "mcpjungle"
}

// mcpEtc holds the gateway's settings (<user>.env), as mcp-sync reads them.
func mcpEtc(e *Env) string {
	if onMac(e) {
		return paths.For("darwin", e.Home).MCPEtc
	}
	return mcpEnvDir
}

// MCPUser is the system user the user's gateway runs as. It owns
// ~/.mcp, so the login user (and agents running as them) can't read the
// MCP tokens without sudo.
func MCPUser(e *Env) string {
	if onMac(e) {
		return e.User
	}
	return "mcp-" + e.User
}

// mcpAsService says whether ~/.mcp is reached as the service user (as
// root, on a VM) or directly (tests, run as a plain user).
var mcpAsService = func(e *Env) bool { return e.Chown }

// mcpRead reads ~/.mcp/rel as the service user; nil and no error when it
// doesn't exist. As that user, a symlink planted by the login user leads
// nowhere it couldn't already read.
func mcpRead(ctx context.Context, e *Env, rel string) ([]byte, error) {
	p := filepath.Join(e.Home, ".mcp", rel)
	if !mcpAsService(e) {
		b, err := os.ReadFile(e.Path(p))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return b, err
	}
	// "x" marks a file that is there (an empty one included).
	out, err := e.Exec.Run(ctx, Cmd{Name: "sh", Args: []string{"-c", `[ -e "$1" ] || exit 0; printf x; cat -- "$1"`, "_", p}, As: MCPUser(e)})
	if err != nil {
		return nil, fmt.Errorf("read %s as %s: %w", p, MCPUser(e), err)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out[1:], nil
}

// mcpWrite writes ~/.mcp/rel (0600, its directory 0700) as the service user.
func mcpWrite(ctx context.Context, e *Env, rel string, b []byte) error {
	p := filepath.Join(e.Home, ".mcp", rel)
	if !mcpAsService(e) {
		dir := filepath.Dir(e.Path(p))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		if err := errors.Join(os.Chmod(dir, 0o700), e.chown(dir, e.UID, e.GID)); err != nil {
			return err
		}
		if err := writeFile(e.Path(p), b, 0o600); err != nil {
			return err
		}
		return e.chown(e.Path(p), e.UID, e.GID)
	}
	_, err := e.run(ctx, Cmd{Name: "sh", Args: []string{"-c",
		`umask 077 && mkdir -p -- "$(dirname -- "$1")" && cat > "$1.tmp" && chmod 600 "$1.tmp" && mv -f -- "$1.tmp" "$1"`, "_", p},
		Stdin: b, As: MCPUser(e)})
	return err
}

// mcpRemove removes files in ~/.mcp (rels), as the service user; gone
// already is fine.
func mcpRemove(ctx context.Context, e *Env, rels ...string) error {
	var ps []string
	for _, rel := range rels {
		ps = append(ps, filepath.Join(e.Home, ".mcp", rel))
	}
	if !mcpAsService(e) {
		for _, p := range ps {
			if err := os.Remove(e.Path(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return nil
	}
	_, err := e.run(ctx, Cmd{Name: "rm", Args: append([]string{"-f", "--"}, ps...), As: MCPUser(e)})
	return err
}

// --- go:mcp_user: the gateway's service user, owning ~/.mcp -----------------

type mcpUserStep struct{}

func (mcpUserStep) Plan(e *Env) []Action {
	return []Action{{"run", fmt.Sprintf("system user %s (docker group) owns ~/.mcp; it may pass through %s (ACL)", MCPUser(e), e.Home)}}
}

func (mcpUserStep) Check(ctx context.Context, e *Env) (bool, error) {
	svc := MCPUser(e)
	groups, err := e.Exec.Run(ctx, Cmd{Name: "id", Args: []string{"-nG", svc}})
	if err != nil || !slices.Contains(strings.Fields(string(groups)), "docker") {
		return false, nil
	}
	owner, err := e.Exec.Run(ctx, Cmd{Name: "stat", Args: []string{"-c", "%U %a", filepath.Join(e.Home, ".mcp")}})
	if err != nil || strings.TrimSpace(string(owner)) != svc+" 700" {
		return false, nil
	}
	acl, err := e.Exec.Run(ctx, Cmd{Name: "getfacl", Args: []string{"-cp", e.Home}})
	return err == nil && hasLine(acl, fmt.Sprintf("user:%s:--x", svc)), nil
}

func (mcpUserStep) Apply(ctx context.Context, e *Env) error {
	svc := MCPUser(e)
	if len(svc) > 32 {
		return fmt.Errorf("%s: user names are at most 32 characters; the gateway needs a shorter login name", svc)
	}
	dir := filepath.Join(e.Home, ".mcp")
	if _, err := e.Exec.Run(ctx, Cmd{Name: "id", Args: []string{"-u", svc}}); err != nil {
		if _, err := e.run(ctx, Cmd{Name: "useradd", Args: []string{"--system", "--user-group", "--no-create-home",
			"--home-dir", "/nonexistent", "--shell", "/usr/sbin/nologin", "--comment", "MCPJungle gateway for " + e.User, svc}}); err != nil {
			return err
		}
	}
	for _, args := range [][]string{
		{"usermod", "-aG", "docker", svc},
		// The login user's own ~/.mcp from before: the service user's now
		// (chown -R doesn't follow symlinks).
		{"install", "-d", "-m", "0700", "-o", svc, "-g", svc, dir},
		{"chown", "-R", fmt.Sprintf("%s:%s", svc, svc), dir},
		{"setfacl", "-m", fmt.Sprintf("u:%s:x", svc), e.Home},
	} {
		if _, err := e.run(ctx, Cmd{Name: args[0], Args: args[1:]}); err != nil {
			return err
		}
	}
	return nil
}

// MCPPort is the user's gateway port.
func MCPPort(e *Env) int {
	if e.Answers != nil && e.Answers.MCPPort > 0 {
		return e.Answers.MCPPort
	}
	return answers.FirstMCPPort
}

// mcpURL is where this machine reaches the gateway: loopback, which every
// access setting lets in.
func mcpURL(e *Env) string {
	return fmt.Sprintf("http://127.0.0.1:%d", MCPPort(e))
}

// mcpInstance is the user's gateway unit.
func mcpInstance(e *Env) string { return "mcpjungle@" + e.User }

// --- go:mcp_files: the server catalog and mcp-sync -------------------------

type mcpFilesStep struct{}

// RetiredSpecs are catalog servers yardo no longer ships (their makers
// retired them, or they were renamed): their installed specs go. aws-api:
// AWS's managed AWS MCP Server (aws) replaces it; kubernetes is k8s.
var RetiredSpecs = []string{"aws-api", "kubernetes"}

// retired are the retired specs still installed (a team's stay).
func (mcpFilesStep) retired(e *Env) []string {
	team, _ := os.ReadFile(e.Path(filepath.Join(mcpCatalog, ".team-files")))
	var out []string
	for _, n := range RetiredSpecs {
		p := e.Path(filepath.Join(mcpCatalog, n+".spec"))
		if _, err := os.Lstat(p); err == nil && !hasLine(team, n+".spec") {
			out = append(out, p)
		}
	}
	return out
}

type wantFile struct {
	to   string
	b    []byte
	mode fs.FileMode
}

// files are the specs (yardo's own win over tack-roles' of the same name)
// and mcp-sync.
func (mcpFilesStep) files(e *Env) ([]wantFile, error) {
	specs := map[string][]byte{}
	for _, dir := range []string{filepath.Join(e.Share, "mcp-catalog"), filepath.Join(e.Share, "conf", "mcp-catalog")} {
		paths, _ := filepath.Glob(filepath.Join(dir, "*.spec"))
		for _, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, err
			}
			specs[filepath.Base(p)] = b
		}
	}
	// A team's specs (listed in .team-files by whoever shipped them) win
	// over ours of the same name.
	team, _ := os.ReadFile(e.Path(filepath.Join(mcpCatalog, ".team-files")))
	var out []wantFile
	for name, b := range specs {
		if !hasLine(team, name) {
			out = append(out, wantFile{filepath.Join(mcpCatalog, name), b, 0o644})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].to < out[j].to })
	b, err := os.ReadFile(filepath.Join(e.Share, "mcp-sync"))
	if err != nil {
		return nil, err
	}
	return append(out, wantFile{mcpSyncPath(e), b, 0o755}), nil
}

// MCPCatalogCurrent: the installed catalog and mcp-sync are share's (an
// unpacked yardo's), so its mcp-sync can run against the installed specs.
// One version's script with another's specs runs servers with limits
// their specs don't know of (or the reverse).
// root is where the system is ("" in a run; a folder in tests); goos and
// home say where mcp-sync goes.
func MCPCatalogCurrent(root, share, goos, home string) bool {
	ok, err := mcpFilesStep{}.Check(context.Background(), &Env{Root: root, Share: share, OS: goos, Home: home})
	return err == nil && ok
}

func (mcpFilesStep) Plan(e *Env) []Action {
	return []Action{{"file", mcpCatalog + "/*.spec"}, {"file", mcpSyncPath(e)}}
}

func same(p string, w wantFile) bool {
	cur, err := os.ReadFile(p)
	fi, serr := os.Stat(p)
	return err == nil && serr == nil && bytes.Equal(cur, w.b) && fi.Mode().Perm() == w.mode
}

func (m mcpFilesStep) Check(_ context.Context, e *Env) (bool, error) {
	files, err := m.files(e)
	if err != nil {
		return false, err
	}
	for _, f := range files {
		if !same(e.Path(f.to), f) {
			return false, nil
		}
	}
	return len(m.retired(e)) == 0, nil
}

func (m mcpFilesStep) Apply(_ context.Context, e *Env) error {
	files, err := m.files(e)
	if err != nil {
		return err
	}
	for _, f := range files {
		if p := e.Path(f.to); !same(p, f) {
			if err := writeFile(p, f.b, f.mode); err != nil {
				return err
			}
		}
	}
	for _, p := range m.retired(e) {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	return nil
}

// --- go:mcpjungle_unit -------------------------------------------------------

type mcpUnitStep struct{}

func (mcpUnitStep) Plan(e *Env) []Action {
	if onMac(e) {
		return []Action{{"unit", fmt.Sprintf("launchd agent %s on port %d (%s)", mcpLabel, MCPPort(e), launchAgentPath(e, mcpLabel))}}
	}
	return []Action{{"unit", fmt.Sprintf("enable-now %s on port %d (%s)", mcpInstance(e), MCPPort(e), mcpUnit)}}
}

// listen is the gateway's access: "127.0.0.1" (this machine only), "vpn"
// (this machine and the VPN interfaces: yardo's firewall keeps the rest
// out), "public" (at a domain name, HTTPS by Caddy) or "0.0.0.0"
// (everywhere, plain HTTP). "tailscale", from before, is "vpn".
func listen(e *Env) string {
	if e.Answers == nil {
		return "127.0.0.1"
	}
	switch e.Answers.MCPListen {
	case "vpn", "tailscale":
		return "vpn"
	case "public", "0.0.0.0":
		return e.Answers.MCPListen
	}
	return "127.0.0.1"
}

// bindHost is the address the gateway binds: loopback (this machine only,
// or behind Caddy), or every interface (for "vpn", the firewall decides who
// gets in: an interface that comes up later, or a VPN address that
// changes, needs nothing redone).
func bindHost(e *Env) string {
	if l := listen(e); l == "127.0.0.1" || l == "public" {
		return "127.0.0.1"
	}
	return "0.0.0.0"
}

// Enterprise reports whether the gateway requires tokens: whenever it
// listens beyond this machine. In development mode (this machine only)
// anyone who reaches the port may use every server and register new ones.
func Enterprise(e *Env) bool { return listen(e) != "127.0.0.1" }

// mcpMode is the gateway's mode, as MCPJungle's SERVER_MODE names it.
func mcpMode(e *Env) string {
	if Enterprise(e) {
		return "enterprise"
	}
	return "development"
}

// mcpDB is the gateway's database: one per mode, since MCPJungle won't
// start a database in the other mode (mcp-sync registers the servers again
// in a new one).
func mcpDB(e *Env) string {
	if Enterprise(e) {
		return filepath.Join(e.Home, ".mcp", "mcpjungle-enterprise.db")
	}
	return filepath.Join(e.Home, ".mcp", "mcpjungle.db")
}

// mcpTemplate is the gateway's template unit: one instance per user, each
// with its host, port, mode and database in /etc/mcpjungle/<user>.env.
const mcpTemplate = `[Unit]
Description=MCPJungle MCP gateway for %i
After=network.target docker.service
Wants=docker.service

[Service]
Type=simple
# The service user owns ~<user>/.mcp: the login user can't read the tokens.
User=mcp-%i
SupplementaryGroups=docker
EnvironmentFile=/etc/mcpjungle/%i.env
# Docker-based servers can take a while to start the first time.
Environment=MCP_SERVER_INIT_REQ_TIMEOUT_SEC=120
# Enterprise mode turns telemetry on unless told not to.
Environment=OTEL_ENABLED=false
# MCP_HOST is 127.0.0.1 (this machine; SERVER_MODE development) or 0.0.0.0
# (VPN only, kept so by yardo's firewall, or everywhere; enterprise: every
# client needs a token).
ExecStart=/usr/local/bin/mcpjungle start --host=${MCP_HOST} --port ${MCP_PORT} --sqlite-db-path ${MCP_DB}
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
`

func (mcpUnitStep) envFile(e *Env) wantFile {
	host := bindHost(e)
	return wantFile{filepath.Join(mcpEtc(e), e.User+".env"),
		[]byte(fmt.Sprintf("MCP_HOST=%s\nMCP_PORT=%d\nMCP_DIR=%s\nMCP_DB=%s\nSERVER_MODE=%s\n",
			host, MCPPort(e), filepath.Join(e.Home, ".mcp"), mcpDB(e), mcpMode(e))), 0o644}
}

// oldUnit reports whether Phase 1's single gateway runs as this user.
func oldUnit(e *Env) bool {
	b, err := os.ReadFile(e.Path(oldMCPUnit))
	return err == nil && hasLine(b, "User="+e.User)
}

// mcpLabel is the Mac's gateway's launchd agent.
const mcpLabel = "dev.yardo.mcpjungle"

// MCPLog is the Mac's gateway's log.
func MCPLog(home string) string { return filepath.Join(home, "Library", "Logs", "yardo-mcpjungle.log") }

// agentPath is a launchd agent's PATH: Homebrew's, Docker Desktop's and
// OrbStack's docker (the gateway runs its servers with it), and the system.
func agentPath(e *Env) string {
	return strings.Join([]string{"/opt/homebrew/bin", "/usr/local/bin", filepath.Join(e.Home, ".orbstack", "bin"),
		filepath.Join(e.Home, ".local", "bin"), "/usr/bin", "/bin", "/usr/sbin", "/sbin"}, ":")
}

// macAgent is the Mac's gateway: this machine only (development mode, no
// tokens), kept running.
func (mcpUnitStep) macAgent(e *Env) launchAgent {
	return launchAgent{label: mcpLabel,
		args: []string{mcpjungleBin(e), "start", "--host=127.0.0.1", "--port", fmt.Sprint(MCPPort(e)), "--sqlite-db-path", mcpDB(e)},
		env: map[string]string{"SERVER_MODE": "development", "MCP_SERVER_INIT_REQ_TIMEOUT_SEC": "120", "OTEL_ENABLED": "false",
			"PATH": agentPath(e), "HOME": e.Home},
		log: MCPLog(e.Home)}
}

func (u mcpUnitStep) Check(ctx context.Context, e *Env) (bool, error) {
	env := u.envFile(e)
	if onMac(e) {
		return same(e.Path(env.to), env) && launchdCurrent(ctx, e, u.macAgent(e)), nil
	}
	if !same(e.Path(mcpUnit), wantFile{b: []byte(mcpTemplate), mode: 0o644}) || !same(e.Path(env.to), env) || oldUnit(e) {
		return false, nil
	}
	return systemctlStep{catalog.Step{Unit: mcpInstance(e)}}.Check(ctx, e)
}

// Down: the user's gateway is enabled but not running.
func (u mcpUnitStep) Down(ctx context.Context, e *Env) (bool, string) {
	if onMac(e) {
		st := launchdState(ctx, e, mcpLabel)
		return st != "" && st != "running", mcpLabel
	}
	return unitDown(ctx, e, mcpInstance(e)), mcpInstance(e)
}

func (u mcpUnitStep) Apply(ctx context.Context, e *Env) error {
	if onMac(e) {
		// The settings mcp-sync reads (its port), then the agent.
		env := u.envFile(e)
		if p := e.Path(env.to); !same(p, env) {
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				return err
			}
			if err := writeFile(p, env.b, env.mode); err != nil {
				return err
			}
		}
		if err := os.MkdirAll(e.Path(filepath.Join(e.Home, ".mcp")), 0o700); err != nil {
			return err
		}
		return launchdEnsure(ctx, e, u.macAgent(e))
	}
	var cmds [][]string
	if oldUnit(e) {
		// Phase 1's gateway: same user, same database; the instance replaces it.
		if _, err := e.run(ctx, Cmd{Name: "systemctl", Args: []string{"disable", "--now", "mcpjungle"}}); err != nil {
			return err
		}
		if err := os.Remove(e.Path(oldMCPUnit)); err != nil {
			return err
		}
		cmds = append(cmds, []string{"daemon-reload"})
	}
	changed := false
	for _, w := range []wantFile{{mcpUnit, []byte(mcpTemplate), 0o644}, u.envFile(e)} {
		if p := e.Path(w.to); !same(p, w) {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := writeFile(p, w.b, w.mode); err != nil {
				return err
			}
			changed = true
		}
	}
	inst := mcpInstance(e)
	if changed {
		if len(cmds) == 0 {
			cmds = append(cmds, []string{"daemon-reload"})
		}
		cmds = append(cmds, []string{"enable", inst}, []string{"restart", inst})
	} else {
		cmds = append(cmds, []string{"enable", "--now", inst})
	}
	for _, args := range cmds {
		if _, err := e.run(ctx, Cmd{Name: "systemctl", Args: args}); err != nil {
			return err
		}
	}
	return nil
}

// --- go:mcp_wait: the gateway answers ----------------------------------------

type mcpWaitStep struct{}

// mcpUp reports whether the gateway at url answers (tests replace it).
var mcpUp = func(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

// mcpWaitTries is how many seconds to wait for the gateway.
var mcpWaitTries = 60

func (mcpWaitStep) Plan(e *Env) []Action { return []Action{{"wait", mcpURL(e)}} }

func (mcpWaitStep) Check(ctx context.Context, e *Env) (bool, error) {
	return mcpUp(ctx, mcpURL(e)), nil
}

func (mcpWaitStep) Apply(ctx context.Context, e *Env) error {
	for i := 0; i < mcpWaitTries; i++ {
		if mcpUp(ctx, mcpURL(e)) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	see := "journalctl -u " + mcpInstance(e)
	if onMac(e) {
		see = MCPLog(e.Home)
	}
	e.note(fmt.Sprintf("mcpjungle is not answering on port %d after %ds; see: %s", MCPPort(e), mcpWaitTries, see))
	return nil
}

// randomToken is a client token: 32 random bytes, hex.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// --- go:mcp_auth: the tokens, in enterprise mode -------------------------------

// mcpAuthStep initializes an enterprise-mode gateway (its admin token, in
// ~/.mcp/.mcpjungle.conf, for mcp-sync) and creates its clients, each
// allowed every server: the VM's own agents (token in ~/.mcp/agent-token,
// which reaches the agents' configs) and your laptop (token in
// ~/.mcp/clients/client.token, read with sudo: Connect points there). All
// stay with the service user.
type mcpAuthStep struct{}

const (
	mcpAdminConf  = ".mcpjungle.conf"
	mcpAgentToken = "agent-token"
	mcpAgentName  = "yardo-agents"
	// ClientToken is your laptop's token in ~/.mcp; mcp-sync client
	// makes more alongside it.
	ClientToken = "clients/client.token"
)

// hasMCPClient reports whether mcpjungle's list mcp-clients has name: its
// "1. name" line (the descriptions under it say laptop, client, …).
func hasMCPClient(list []byte, name string) bool {
	for _, l := range strings.Split(string(list), "\n") {
		n, rest, ok := strings.Cut(strings.TrimSpace(l), ". ")
		if ok && rest == name && strings.Trim(n, "0123456789") == "" && n != "" {
			return true
		}
	}
	return false
}

// mcpClients are the gateway's clients yardo makes: name, what it is, its
// token's file and its config's, in ~/.mcp.
var mcpClients = []struct{ name, about, token, conf string }{
	{mcpAgentName, "the coding agents on this machine (yardo)", mcpAgentToken, "agent-client.json"},
	{"client", "your laptop (yardo)", ClientToken, "clients/client.json"},
}

func (mcpAuthStep) Plan(e *Env) []Action {
	if !Enterprise(e) {
		return nil
	}
	return []Action{{"run", "mcpjungle init-server; create mcp-client " + mcpAgentName + " (token in ~/.mcp/" + mcpAgentToken +
		") and client (token in ~/.mcp/" + ClientToken + ")"}}
}

// mj runs the mcpjungle CLI against the user's gateway, as the service
// user, with ~/.mcp as its home (where the admin token is).
func mj(ctx context.Context, e *Env, args ...string) ([]byte, error) {
	a := append([]string{"HOME=" + filepath.Join(e.Home, ".mcp"), mcpjungleBin(e), "--registry", mcpURL(e)}, args...)
	c := Cmd{Name: "env", Args: a, As: MCPUser(e)}
	if !mcpAsService(e) {
		c = Cmd{Name: "env", Args: a, AsUser: true}
	}
	return e.Exec.Run(ctx, c)
}

func (mcpAuthStep) Check(ctx context.Context, e *Env) (bool, error) {
	if !Enterprise(e) {
		return true, nil
	}
	conf, err := mcpRead(ctx, e, mcpAdminConf)
	if err != nil || !bytes.Contains(conf, []byte("access_token:")) {
		return false, nil
	}
	out, err := mj(ctx, e, "list", "mcp-clients")
	if err != nil {
		return false, nil
	}
	for _, c := range mcpClients {
		tok, err := mcpRead(ctx, e, c.token)
		if err != nil || len(bytes.TrimSpace(tok)) == 0 || !hasMCPClient(out, c.name) {
			return false, nil
		}
	}
	return true, nil
}

func (mcpAuthStep) Apply(ctx context.Context, e *Env) error {
	if !Enterprise(e) {
		return nil
	}
	conf, err := mcpRead(ctx, e, mcpAdminConf)
	if err != nil {
		return err
	}
	if !bytes.Contains(conf, []byte("access_token:")) {
		if out, err := mj(ctx, e, "init-server"); err != nil {
			return fmt.Errorf("mcpjungle init-server: %w: %s", err, out)
		}
	}
	// yardo 0.17 named your laptop's client laptop: client replaces it.
	if old, _ := mcpRead(ctx, e, "clients/laptop.json"); bytes.Contains(old, []byte("your laptop (yardo)")) {
		if out, err := mj(ctx, e, "delete", "mcp-client", "laptop"); err != nil {
			return fmt.Errorf("mcpjungle delete mcp-client laptop: %w: %s", err, out)
		}
		if err := mcpRemove(ctx, e, "clients/laptop.json", "clients/laptop.token"); err != nil {
			return err
		}
	}
	list, _ := mj(ctx, e, "list", "mcp-clients")
	for _, c := range mcpClients {
		tok, err := mcpRead(ctx, e, c.token)
		if err != nil {
			return err
		}
		fresh := len(bytes.TrimSpace(tok)) == 0
		if fresh {
			t, err := randomToken()
			if err != nil {
				return err
			}
			if err := mcpWrite(ctx, e, c.token, []byte(t+"\n")); err != nil {
				return err
			}
		}
		listed := hasMCPClient(list, c.name)
		if listed && !fresh {
			continue
		}
		if listed {
			// Made before its token had a file (mcp-sync client once
			// printed it): the new token replaces it.
			if out, err := mj(ctx, e, "delete", "mcp-client", c.name); err != nil {
				return fmt.Errorf("mcpjungle delete mcp-client %s: %w: %s", c.name, err, out)
			}
		}
		// From a file the CLI reads: on the command line, ps would show it.
		client := fmt.Sprintf(`{"name": %q, "description": %q, "allowed_servers": ["*"], "access_token_ref": {"file": %q}}`+"\n",
			c.name, c.about, filepath.Join(e.Home, ".mcp", c.token))
		if err := mcpWrite(ctx, e, c.conf, []byte(client)); err != nil {
			return err
		}
		if out, err := mj(ctx, e, "create", "mcp-client", "--conf", filepath.Join(e.Home, ".mcp", c.conf)); err != nil {
			return fmt.Errorf("mcpjungle create mcp-client %s: %w: %s", c.name, err, out)
		}
	}
	return nil
}

// agentHeaders are the headers the agents send the gateway: its client
// token in enterprise mode, none in development mode.
func agentHeaders(ctx context.Context, e *Env) (map[string]string, error) {
	if !Enterprise(e) {
		return nil, nil
	}
	tok, err := mcpRead(ctx, e, mcpAgentToken)
	if err != nil {
		return nil, err
	}
	t := strings.TrimSpace(string(tok))
	if t == "" {
		return nil, errors.New("the gateway's agent token isn't there yet (~/.mcp/" + mcpAgentToken + ")")
	}
	return map[string]string{"Authorization": "Bearer " + t}, nil
}

// --- go:mcp_servers: each picked server's env file ---------------------------

type mcpServersStep struct{}

// mcpServer is a picked server: its spec, and its name (~/.mcp/<name>,
// the gateway's server name). Another instance of a spec (grafana:prod)
// has a name of its own (grafana-prod) and a spec link to the catalog's.
type mcpServer struct{ spec, name string }

func (s mcpServer) instance() bool { return s.name != s.spec }

// pickedServers are the answers' servers (an entry that isn't one is left
// out: profiles and answers are checked when read).
func pickedServers(e *Env) []mcpServer {
	if e.Answers == nil {
		return nil
	}
	var out []mcpServer
	for _, entry := range e.Answers.MCPServers {
		if spec, name, err := mcp.Instance(entry); err == nil {
			out = append(out, mcpServer{spec, name})
		}
	}
	return out
}

// servers are the picked servers' names, as mcp-sync takes them.
func servers(e *Env) []string {
	var out []string
	for _, s := range pickedServers(e) {
		out = append(out, s.name)
	}
	return out
}

// instancesFile lists the instances' directories yardo linked a spec in,
// so a dropped one's link goes (and mcp-sync deregisters it) while links
// made by hand stay.
const instancesFile = ".yardo-instances"

// specLink is an instance's spec: a link to the catalog's.
func specLink(s mcpServer) (rel, target string) {
	return s.name + "/spec", filepath.Join(mcpCatalog, s.spec+".spec")
}

// mcpReadLink reads the link ~/.mcp/rel as the service user ("" when it
// isn't one).
func mcpReadLink(ctx context.Context, e *Env, rel string) string {
	p := filepath.Join(e.Home, ".mcp", rel)
	if !mcpAsService(e) {
		t, _ := os.Readlink(e.Path(p))
		return t
	}
	out, _ := e.Exec.Run(ctx, Cmd{Name: "sh", Args: []string{"-c", `[ -L "$1" ] && readlink -- "$1" || true`, "_", p}, As: MCPUser(e)})
	return strings.TrimSpace(string(out))
}

// mcpLink makes ~/.mcp/rel a link to target (or removes it, target ""),
// as the service user.
func mcpLink(ctx context.Context, e *Env, rel, target string) error {
	p := filepath.Join(e.Home, ".mcp", rel)
	if !mcpAsService(e) {
		if err := os.Remove(e.Path(p)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if target == "" {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(e.Path(p)), 0o700); err != nil {
			return err
		}
		return os.Symlink(target, e.Path(p))
	}
	script := `rm -f -- "$1"`
	if target != "" {
		script = `umask 077 && mkdir -p -- "$(dirname -- "$1")" && ln -sfn -- "$2" "$1"`
	}
	_, err := e.run(ctx, Cmd{Name: "sh", Args: []string{"-c", script, "_", p, target}, As: MCPUser(e)})
	return err
}

// linked are the instances yardo linked a spec for (instancesFile).
func linked(ctx context.Context, e *Env) []string {
	b, _ := mcpRead(ctx, e, instancesFile)
	return strings.Fields(string(b))
}

func instanceNames(e *Env) []string {
	var out []string
	for _, s := range pickedServers(e) {
		if s.instance() {
			out = append(out, s.name)
		}
	}
	return out
}

func (mcpServersStep) Plan(e *Env) []Action {
	var out []Action
	for _, s := range pickedServers(e) {
		out = append(out, Action{"file", fmt.Sprintf("~/.mcp/%s/env (0600)", s.name)})
		if s.instance() {
			out = append(out, Action{"file", fmt.Sprintf("~/.mcp/%s/spec → %s.spec", s.name, s.spec)})
		}
	}
	return out
}

// typed are the keys typed for server n this run.
func typed(e *Env, n string) map[string]string {
	out := map[string]string{}
	if e.Secrets == nil {
		return out
	}
	for k, v := range e.Secrets.MCP {
		if srv, key, ok := strings.Cut(k, " "); ok && srv == n {
			out[key] = v
		}
	}
	return out
}

// oldAWSReadOnly is how an AWS server's env was made before v0.23.0:
// read-only, which hid its API tool. Still as it was made, it becomes
// the default now (one picked read-only since says it in other words).
const (
	oldAWSReadOnly = "# Only read operations: write tools are hidden (false shows them).\nREAD_OPERATIONS_ONLY=true\n"
	newAWSReadOnly = `# false: the agent calls AWS APIs as the profile's role, reads and writes
# alike: what the role allows is the limit (a read-only role,
# ReadOnlyAccess or ViewOnlyAccess, keeps it to reading).
# true: AWS's docs, guides and regions only, not your account: the tool
# that calls AWS APIs (run_script) is hidden, as it can write too.
READ_OPERATIONS_ONLY=false
`
)

// upgraded is server s's env b brought up to date: an AWS one's old
// read-only default, the new one.
func upgraded(s mcpServer, b []byte) []byte {
	if s.spec != "aws" || !bytes.Contains(b, []byte(oldAWSReadOnly)) {
		return b
	}
	return bytes.Replace(b, []byte(oldAWSReadOnly), []byte(newAWSReadOnly), 1)
}

func (mcpServersStep) Check(ctx context.Context, e *Env) (bool, error) {
	for _, s := range pickedServers(e) {
		if rel, target := specLink(s); s.instance() && mcpReadLink(ctx, e, rel) != target {
			return false, nil
		}
		if b, _ := mcpRead(ctx, e, s.name+"/env"); b != nil && !bytes.Equal(upgraded(s, b), b) {
			return false, nil
		}
	}
	if !slices.Equal(linked(ctx, e), instanceNames(e)) {
		return false, nil
	}
	if needsDesigns(ctx, e) && !designsThere(e) {
		return false, nil
	}
	if needsAWSCache(ctx, e) && (!awsCacheThere(e) || !awsLoginThere(ctx, e)) {
		return false, nil
	}
	for _, n := range servers(e) {
		b, err := mcpRead(ctx, e, n+"/env")
		if err != nil || b == nil {
			return false, nil
		}
		if !mcpAsService(e) {
			if fi, _ := os.Stat(e.Path(filepath.Join(e.Home, ".mcp", n, "env"))); fi.Mode().Perm() != 0o600 {
				return false, nil
			}
		}
		for k, v := range typed(e, n) {
			if EnvGet(b, k) != v {
				return false, nil
			}
		}
	}
	return true, nil
}

// MCPOff says whether server name is turned off (mcp-sync off): by
// itself, or with all of them.
func MCPOff(ctx context.Context, e *Env, name string) bool {
	for _, rel := range []string{"off", name + "/off"} {
		if b, _ := mcpRead(ctx, e, rel); b != nil {
			return true
		}
	}
	return false
}

// Missing: the required keys of the picked servers left empty (the server
// isn't registered until they're filled in); not a server turned off's.
func (mcpServersStep) Missing(ctx context.Context, e *Env) []string {
	var out []string
	for _, srv := range pickedServers(e) {
		n := srv.name
		if MCPOff(ctx, e, n) {
			continue
		}
		s, err := mcp.Load(ctx, mcp.Dirs(e.Share), srv.spec)
		if err != nil {
			continue
		}
		b, _ := mcpRead(ctx, e, n+"/env")
		for _, k := range s.Required {
			if EnvGet(b, k) == "" {
				out = append(out, fmt.Sprintf("~/.mcp/%s/env: %s", n, k))
			}
		}
	}
	return out
}

// renamedFrom are the names server s had before its spec was renamed
// (answers.MCPRenamed): kubernetes-k8s-dev1 or kubernetes-dev1 for
// k8s-dev1.
func renamedFrom(s mcpServer) []string {
	var out []string
	for old, to := range answers.MCPRenamed {
		if to != s.spec {
			continue
		}
		if label := strings.TrimPrefix(s.name, s.spec+"-"); s.instance() {
			out = append(out, fmt.Sprintf("%s-%s", old, label), fmt.Sprintf("%s-%s-%s", old, to, label))
		} else {
			out = append(out, old, fmt.Sprintf("%s-%s", old, to))
		}
	}
	return out
}

// mcpSyncRun runs mcp-sync args as ~/.mcp's owner.
func mcpSyncRun(ctx context.Context, e *Env, args ...string) error {
	args = append([]string{"MCP_DIR=" + filepath.Join(e.Home, ".mcp"), "MCP_CATALOG=" + mcpCatalog, "MCPJUNGLE_REGISTRY=" + mcpURL(e), mcpSyncPath(e)}, args...)
	c := Cmd{Name: "env", Args: args, As: MCPUser(e)}
	if !mcpAsService(e) {
		c = Cmd{Name: "env", Args: args, AsUser: true}
	}
	_, err := e.run(ctx, c)
	return err
}

func (mcpServersStep) Apply(ctx context.Context, e *Env) error {
	// A server whose spec was renamed: its settings move to its new name
	// (mcp-sync deregisters the old one).
	for _, srv := range pickedServers(e) {
		olds := renamedFrom(srv)
		if len(olds) == 0 {
			continue
		}
		if b, _ := mcpRead(ctx, e, srv.name+"/env"); b != nil {
			continue
		}
		for _, old := range olds {
			if b, _ := mcpRead(ctx, e, old+"/env"); b != nil {
				if err := mcpSyncRun(ctx, e, "rename", old, srv.name); err != nil {
					return err
				}
				break
			}
		}
	}
	// Instances dropped since: their spec link goes (mcp-sync then
	// deregisters them); their env, with what was typed, stays.
	want := instanceNames(e)
	for _, n := range linked(ctx, e) {
		if !slices.Contains(want, n) && mcp.ValidName(n) {
			if err := mcpLink(ctx, e, n+"/spec", ""); err != nil {
				return err
			}
		}
	}
	for _, srv := range pickedServers(e) {
		n := srv.name
		if rel, target := specLink(srv); srv.instance() && mcpReadLink(ctx, e, rel) != target {
			if err := mcpLink(ctx, e, rel, target); err != nil {
				return err
			}
		}
		b, err := mcpRead(ctx, e, n+"/env")
		if err != nil {
			return err
		}
		if b == nil {
			spec, err := mcp.Load(ctx, mcp.Dirs(e.Share), srv.spec)
			if err != nil {
				continue // gone from the catalog: nothing to make it from
			}
			b = []byte(spec.Skeleton)
			if err := e.record("file", filepath.Join(e.Home, ".mcp", n, "env")); err != nil {
				return err
			}
		}
		b = upgraded(srv, b)
		keys := typed(e, n)
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			b = EnvSet(b, k, keys[k])
		}
		if err := mcpWrite(ctx, e, n+"/env", b); err != nil {
			return err
		}
	}
	if needsDesigns(ctx, e) {
		if err := ensureDesigns(e); err != nil {
			return err
		}
	}
	if needsAWSCache(ctx, e) {
		if err := ensureAWSCache(e); err != nil {
			return err
		}
		if !awsLoginThere(ctx, e) {
			if err := ensureAWSLogin(ctx, e); err != nil {
				return err
			}
		}
	}
	if !slices.Equal(linked(ctx, e), want) {
		return mcpWrite(ctx, e, instancesFile, []byte(strings.Join(want, "\n")+"\n"))
	}
	return nil
}

// The AWS login watch: when the user's SSO cache changes (a login), yardo
// restarts their AWS and Kubernetes servers that need it (yardo aws
// relogin). The template is everyone's; each user's instance watches their
// cache, by a drop-in (their home needn't be /home/<user>).
const (
	awsLoginPath    = "/etc/systemd/system/yardo-aws-login@.path"
	awsLoginService = "/etc/systemd/system/yardo-aws-login@.service"
)

const awsLoginPathText = `# yardo: restarts %i's AWS and Kubernetes MCP servers after an SSO login.
[Unit]
Description=yardo: %i's AWS SSO logins

[Path]
Unit=yardo-aws-login@%i.service

[Install]
WantedBy=paths.target
`

const awsLoginServiceText = `# yardo: restarts %i's AWS and Kubernetes MCP servers whose SSO login is
# valid again (those that need it only).
[Unit]
Description=yardo: restart %i's MCP servers after an AWS login

[Service]
Type=oneshot
ExecStart=/usr/local/bin/yardo --user %i aws relogin
`

// awsLoginInstance is the user's watch.
func awsLoginInstance(e *Env) string { return "yardo-aws-login@" + e.User + ".path" }

// awsLoginFiles are the watch's units and the user's drop-in.
func awsLoginFiles(e *Env) []wantFile {
	return []wantFile{{awsLoginPath, []byte(awsLoginPathText), 0o644}, {awsLoginService, []byte(awsLoginServiceText), 0o644},
		{"/etc/systemd/system/" + awsLoginInstance(e) + ".d/cache.conf",
			[]byte("[Path]\nPathChanged=" + filepath.Join(e.Home, awsCacheDir[2:]) + "\n"), 0o644}}
}

// awsLoginLabel is the Mac's watch: launchd runs yardo aws relogin when
// the cache changes.
const awsLoginLabel = "dev.yardo.aws-login"

// yardoBin is yardo as the watch runs it: the installed one, else this.
var yardoBin = func() string {
	if p, err := exec.LookPath("yardo"); err == nil {
		return p
	}
	p, _ := os.Executable()
	return p
}

func awsLoginAgent(e *Env) launchAgent {
	return launchAgent{label: awsLoginLabel, args: []string{yardoBin(), "aws", "relogin"},
		env:   map[string]string{"PATH": agentPath(e), "HOME": e.Home},
		watch: []string{filepath.Join(e.Home, awsCacheDir[2:])}, log: MCPLog(e.Home)}
}

// awsLoginThere: the watch's files are as they should be, and it's on.
func awsLoginThere(ctx context.Context, e *Env) bool {
	if onMac(e) {
		return launchdCurrent(ctx, e, awsLoginAgent(e))
	}
	for _, w := range awsLoginFiles(e) {
		if !same(e.Path(w.to), w) {
			return false
		}
	}
	ok, _ := systemctlStep{catalog.Step{Unit: awsLoginInstance(e)}}.Check(ctx, e)
	return ok
}

// ensureAWSLogin writes the watch and turns it on.
func ensureAWSLogin(ctx context.Context, e *Env) error {
	if onMac(e) {
		return launchdEnsure(ctx, e, awsLoginAgent(e))
	}
	changed := false
	for _, w := range awsLoginFiles(e) {
		if p := e.Path(w.to); !same(p, w) {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := writeFile(p, w.b, w.mode); err != nil {
				return err
			}
			changed = true
		}
	}
	cmds := [][]string{{"enable", "--now", awsLoginInstance(e)}}
	if changed {
		cmds = [][]string{{"daemon-reload"}, {"enable", awsLoginInstance(e)}, {"restart", awsLoginInstance(e)}}
	}
	for _, args := range cmds {
		if _, err := e.run(ctx, Cmd{Name: "systemctl", Args: args}); err != nil {
			return err
		}
	}
	return nil
}

// needsDesigns: a picked server writes to ~/designs (SolidCraft's).
func needsDesigns(ctx context.Context, e *Env) bool {
	return pickedSpec(ctx, e, func(s *mcp.Spec) bool { return s.Designs })
}

// needsAWSCache: a picked server reads ~/.aws (AWS's, Kubernetes's).
func needsAWSCache(ctx context.Context, e *Env) bool {
	return pickedSpec(ctx, e, func(s *mcp.Spec) bool { return s.AWS })
}

// pickedSpec: is says yes to a picked server's spec.
func pickedSpec(ctx context.Context, e *Env, is func(*mcp.Spec) bool) bool {
	for _, srv := range pickedServers(e) {
		if s, err := mcp.Load(ctx, mcp.Dirs(e.Share), srv.spec); err == nil && is(s) {
			return true
		}
	}
	return false
}

// awsCacheDir is the AWS CLI's SSO cache, which servers that read ~/.aws
// may write (an SSO login refreshing itself).
const awsCacheDir = "~/.aws/sso/cache"

// awsCLICacheDir is where the AWS CLI caches the role credentials it gets
// (an SSO profile's, an assumed role's): aws eks get-token writes there
// once the cached ones run out.
const awsCLICacheDir = "~/.aws/cli/cache"

// awsCaches are the caches made for servers that read ~/.aws, each under
// its parent.
var awsCaches = [][2]string{{"~/.aws/sso", awsCacheDir}, {"~/.aws/cli", awsCLICacheDir}}

// awsCacheThere: there's no ~/.aws (nothing to mount), or something is at
// each cache's path (a link or a file the user's: left be).
func awsCacheThere(e *Env) bool {
	if fi, err := os.Lstat(e.Path("~/.aws")); err != nil || !fi.IsDir() {
		return true
	}
	for _, c := range awsCaches {
		if fi, err := os.Lstat(e.Path(c[0])); err == nil && !fi.IsDir() {
			continue // never made through a link
		}
		if _, err := os.Lstat(e.Path(c[1])); err != nil {
			return false
		}
	}
	return true
}

// ensureAWSCache makes ~/.aws/sso/cache and ~/.aws/cli/cache (0700, the
// user's) when ~/.aws is there and they aren't; a link or a file there is
// left as it is (mcp-sync then doesn't mount it).
func ensureAWSCache(e *Env) error {
	if awsCacheThere(e) {
		return nil
	}
	for _, c := range awsCaches {
		if fi, err := os.Lstat(e.Path(c[0])); err == nil && !fi.IsDir() {
			continue
		}
		for _, d := range c {
			p := e.Path(d)
			if _, err := os.Lstat(p); err == nil {
				continue
			}
			if err := os.Mkdir(p, 0o700); err != nil {
				return err
			}
			if err := e.chown(p, e.UID, e.GID); err != nil {
				return err
			}
		}
	}
	return nil
}

// EnvGet returns the value of the last KEY= line in an env file.
func EnvGet(b []byte, key string) string {
	v := ""
	for _, l := range strings.Split(string(b), "\n") {
		if x, ok := strings.CutPrefix(l, key+"="); ok {
			v = x
		}
	}
	return v
}

// EnvSet sets KEY in an env file: in place of its first KEY= line (the
// others go: the last would win), else of its first commented "#KEY="
// one when it has none (a comment that only reads like one stays, when
// there's a KEY= line), else appended. As the bash installer's envset.
func EnvSet(b []byte, key, value string) []byte {
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(b) == 0 {
		lines = nil
	}
	set := fmt.Sprintf("%s=%s", key, value)
	active := slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, key+"=") })
	done := false
	out := lines[:0]
	for _, l := range lines {
		commented := strings.HasPrefix(l, "#") && strings.HasPrefix(strings.TrimLeft(l[1:], " "), key+"=")
		switch {
		case strings.HasPrefix(l, key+"="):
			if done {
				continue
			}
			l, done = set, true
		case commented && !active && !done:
			l, done = set, true
		}
		out = append(out, l)
	}
	if !done {
		out = append(out, set)
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

// --- go:mcp_wire: the gateway in each installed agent ------------------------

type mcpWireStep struct{}

func wire(e *Env) bool {
	return e.Answers != nil && e.Answers.WireAgents != nil && *e.Answers.WireAgents
}

func agentURL(e *Env) string {
	return fmt.Sprintf("http://localhost:%d/mcp", MCPPort(e))
}

func (mcpWireStep) Plan(e *Env) []Action {
	if !wire(e) {
		return nil
	}
	return []Action{{"run", "add the mcpjungle MCP server to Claude Code, Codex, Gemini CLI, OpenCode and Goose (those installed)"}}
}

// has reports whether the user can run tool (mise tools are only on
// their PATH).
func has(ctx context.Context, e *Env, tool string) bool {
	_, err := e.Exec.Run(ctx, Cmd{Name: "sh", Args: []string{"-c", "command -v " + tool}, AsUser: true})
	return err == nil
}

const codexSection = "[mcp_servers.mcpjungle]"

// todo lists the agents not wired to the user's gateway yet: not at all
// ("claude"), or to another port or token ("claude!", Claude Code only,
// which needs a remove first; the others are rewritten in place).
func (mcpWireStep) todo(ctx context.Context, e *Env, hdr map[string]string) []string {
	var out []string
	url := agentURL(e)
	if has(ctx, e, "claude") {
		got, err := e.Exec.Run(ctx, Cmd{Name: "claude", Args: []string{"mcp", "get", "mcpjungle"}, AsUser: true})
		switch {
		case err != nil:
			out = append(out, "claude")
		case !strings.Contains(string(got), url) || (hdr != nil) != strings.Contains(string(got), "Authorization"):
			out = append(out, "claude!")
		}
	}
	if has(ctx, e, "codex") {
		b, _ := os.ReadFile(e.Path("~/.codex/config.toml"))
		if !bytes.Equal(codexWired(b, url, hdr), b) {
			out = append(out, "codex")
		}
	}
	if has(ctx, e, "gemini") {
		h, _ := json.Marshal(hdr)
		if _, err := e.Exec.Run(ctx, Cmd{Name: "jq", Args: []string{"-e", "--arg", "u", url, "--argjson", "h", string(h),
			".mcpServers.mcpjungle.httpUrl == $u and (.mcpServers.mcpjungle.headers // null) == $h", e.Path("~/.gemini/settings.json")}}); err != nil {
			out = append(out, "gemini")
		}
	}
	if has(ctx, e, "opencode") {
		b, _ := readOrEmpty(e, openCodeConfig)
		if _, changed, err := openCodeWired(b, url, hdr); err != nil || changed {
			out = append(out, "opencode")
		}
	}
	if has(ctx, e, "goose") {
		b, _ := readOrEmpty(e, gooseConfig)
		if _, changed, err := gooseWired(b, url, hdr); err != nil || changed {
			out = append(out, "goose")
		}
	}
	return out
}

// codexWired returns Codex's config with the mcpjungle section pointing
// at url and sending hdr: its url and http_headers lines replaced (the
// headers line dropped without hdr), or the section appended.
func codexWired(b []byte, url string, hdr map[string]string) []byte {
	want := []string{fmt.Sprintf("url = %q", url)}
	if len(hdr) > 0 {
		keys := make([]string, 0, len(hdr))
		for k := range hdr {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var kv []string
		for _, k := range keys {
			kv = append(kv, fmt.Sprintf("%q = %q", k, hdr[k]))
		}
		want = append(want, fmt.Sprintf("http_headers = { %s }", strings.Join(kv, ", ")))
	}
	lines := strings.Split(string(b), "\n")
	for i, l := range lines {
		if l != codexSection {
			continue
		}
		// The section's own lines, without url and http_headers, then ours.
		j := i + 1
		var rest []string
		for ; j < len(lines) && !strings.HasPrefix(lines[j], "["); j++ {
			k := strings.TrimSpace(lines[j])
			if !strings.HasPrefix(k, "url") && !strings.HasPrefix(k, "http_headers") {
				rest = append(rest, lines[j])
			}
		}
		out := slices.Concat(lines[:i+1], want, rest, lines[j:])
		return []byte(strings.Join(out, "\n"))
	}
	return append(append([]byte{}, b...), fmt.Sprintf("\n%s\n%s\n", codexSection, strings.Join(want, "\n"))...)
}

func hasLine(b []byte, line string) bool {
	for _, l := range strings.Split(string(b), "\n") {
		if l == line {
			return true
		}
	}
	return false
}

func (w mcpWireStep) Check(ctx context.Context, e *Env) (bool, error) {
	if !wire(e) {
		return true, nil
	}
	hdr, err := agentHeaders(ctx, e)
	if err != nil {
		return false, nil
	}
	return len(w.todo(ctx, e, hdr)) == 0, nil
}

func (w mcpWireStep) Apply(ctx context.Context, e *Env) error {
	if !wire(e) {
		return nil
	}
	hdr, err := agentHeaders(ctx, e)
	if err != nil {
		return err
	}
	for _, agent := range w.todo(ctx, e, hdr) {
		var err error
		switch agent {
		case "claude!":
			if _, err = e.run(ctx, Cmd{Name: "claude", Args: []string{"mcp", "remove", "mcpjungle", "--scope", "user"}, AsUser: true}); err != nil {
				break
			}
			fallthrough
		case "claude":
			args := []string{"mcp", "add", "--transport", "http", "mcpjungle", agentURL(e), "--scope", "user"}
			for k, v := range hdr {
				args = append(args, "--header", fmt.Sprintf("%s: %s", k, v))
			}
			_, err = e.run(ctx, Cmd{Name: "claude", Args: args, AsUser: true})
		case "codex":
			err = w.codex(e, hdr)
		case "gemini":
			err = w.gemini(ctx, e, hdr)
		case "opencode", "goose":
			p, wired := openCodeConfig, openCodeWired
			if agent == "goose" {
				p, wired = gooseConfig, gooseWired
			}
			var cur, b []byte
			if cur, err = readOrEmpty(e, p); err == nil {
				if b, _, err = wired(cur, agentURL(e), hdr); err == nil {
					err = writeAgentConfig(e, p, b)
				}
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", agent, err)
		}
	}
	return nil
}

func (mcpWireStep) userDir(e *Env, d string) error {
	p := e.Path(d)
	if err := os.MkdirAll(p, 0o700); err != nil {
		return err
	}
	return e.chown(p, e.UID, e.GID)
}

func (w mcpWireStep) codex(e *Env, hdr map[string]string) error {
	if err := w.userDir(e, "~/.codex"); err != nil {
		return err
	}
	p := e.Path("~/.codex/config.toml")
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := writeFile(p, codexWired(b, agentURL(e), hdr), mode); err != nil {
		return err
	}
	return e.chown(p, e.UID, e.GID)
}

func (w mcpWireStep) gemini(ctx context.Context, e *Env, hdr map[string]string) error {
	if err := w.userDir(e, "~/.gemini"); err != nil {
		return err
	}
	p := e.Path("~/.gemini/settings.json")
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		b = []byte("{}")
	}
	// jq keeps the user's key order and formatting choices.
	h, err := json.Marshal(hdr)
	if err != nil {
		return err
	}
	out, err := e.Exec.Run(ctx, Cmd{Name: "jq", Args: []string{"--arg", "u", agentURL(e), "--argjson", "h", string(h),
		".mcpServers.mcpjungle = ({httpUrl: $u} + if $h then {headers: $h} else {} end)"}, Stdin: b})
	if err != nil {
		return fmt.Errorf("jq: %w: %s", err, out)
	}
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := writeFile(p, out, mode); err != nil {
		return err
	}
	return e.chown(p, e.UID, e.GID)
}

// --- go:mcp_sync: register the picked servers with the gateway ---------------

// mcpSyncStep runs mcp-sync on every run: it registers servers whose keys
// are filled in and re-registers those whose config changed. Once a day
// (update --daily), and whenever the items are applied again on purpose
// (Fix), it first resolves each catalog server's image and package to
// what's newest; yardo mcp update does that at once.
type mcpSyncStep struct{}

func (mcpSyncStep) Always() bool { return true }

func (mcpSyncStep) Plan(e *Env) []Action {
	return []Action{{"run", strings.TrimSpace(strings.Join(mcpSyncArgs(e), " "))}}
}

// mcpSyncArgs is mcp-sync's command line: newest versions once a day,
// or now on Fix.
func mcpSyncArgs(e *Env) []string {
	up := []string{"mcp-sync", "update", "--daily"}
	if e.Reinstall {
		up = up[:2]
	}
	return append(up, servers(e)...)
}

func (mcpSyncStep) Check(context.Context, *Env) (bool, error) { return true, nil }

func (mcpSyncStep) Apply(ctx context.Context, e *Env) error {
	// No servers: mcp-sync with none keeps the list it saved, so empty it
	// (the last one dropped then leaves the gateway).
	if len(servers(e)) == 0 {
		if err := mcpWrite(ctx, e, "servers", nil); err != nil {
			return err
		}
	}
	if err := mcpSyncRun(ctx, e, mcpSyncArgs(e)[1:]...); err != nil {
		return fmt.Errorf("some MCP servers did not register (see the log); sudo yardo mcp status says why; sudo yardo mcp edit <server> fixes one: %w", err)
	}
	return nil
}

// --- go:mcp_firewall: VPN only ------------------------------------------------

// mcpFirewallStep keeps the gateway's port to this machine and the VPN
// interfaces when its access is "vpn", and takes the rule away otherwise.
type mcpFirewallStep struct{}

func (mcpFirewallStep) Plan(e *Env) []Action {
	t := mcpTable(e)
	if t.chains == "" {
		return nil
	}
	return []Action{{"run", fmt.Sprintf("nft: port %d only from this machine and %s (%s)", MCPPort(e), strings.Join(VPNInterfaces, ", "), t.file())}}
}

func (mcpFirewallStep) Check(ctx context.Context, e *Env) (bool, error) {
	return mcpTable(e).Check(ctx, e), nil
}

func (mcpFirewallStep) Apply(ctx context.Context, e *Env) error { return mcpTable(e).Apply(ctx, e) }

// --- go:docker_ports: where published ports can be reached from ---------------

type dockerPortsStep struct{}

func (dockerPortsStep) Plan(e *Env) []Action {
	t := dockerTable(e)
	if t.chains == "" {
		return nil
	}
	who := "this machine"
	if DockerPorts(e) == "vpn" {
		who = "this machine and " + strings.Join(VPNInterfaces, ", ")
	}
	return []Action{{"run", fmt.Sprintf("nft: containers' published ports only from %s (%s)", who, t.file())}}
}

func (dockerPortsStep) Check(ctx context.Context, e *Env) (bool, error) {
	return dockerTable(e).Check(ctx, e), nil
}

func (dockerPortsStep) Apply(ctx context.Context, e *Env) error { return dockerTable(e).Apply(ctx, e) }
