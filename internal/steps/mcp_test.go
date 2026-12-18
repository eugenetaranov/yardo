package steps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/creds"
)

// EnvSet edits an env file as the bash installer's envset does.
func TestEnvSetMatchesBash(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	script, err := os.ReadFile("../assets/yardo.sh")
	if err != nil {
		t.Skip("bash installer gone")
	}
	i := strings.Index(string(script), "\nenvset() {")
	j := strings.Index(string(script)[i+1:], "\n}\n")
	fn := string(script)[i+1 : i+1+j+3]
	for _, tc := range []struct{ in, key, val string }{
		{"", "TOKEN", "abc"},
		{"# A comment\nGITHUB_TOKEN=\n", "GITHUB_TOKEN", "ghp_x"},
		{"#GITHUB_TOKEN=\nOTHER=1\n", "GITHUB_TOKEN", "v"},
		{"# GITHUB_TOKEN=\n", "GITHUB_TOKEN", "v w"},
		{"A=1\nA=2\n", "A", "3"},
		{"B=1", "A", "x"},
		{"# KUBECONFIG=~/.kube/config. More words\nKUBECONFIG=\n", "KUBECONFIG", "~/.kube/x"},
		{"KUBECONFIG=~/.kube/a\nKUBECONFIG=\nZ=1\n", "KUBECONFIG", "~/.kube/b"},
		{"#A=1\n#A=2\n", "A", "3"},
	} {
		f := filepath.Join(t.TempDir(), "env")
		if err := os.WriteFile(f, []byte(tc.in), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("bash", "-c", fn+"\nenvset \"$1\" \"$2\" \"$3\"", "_", tc.key, tc.val, f).CombinedOutput(); err != nil {
			t.Fatalf("bash envset: %v\n%s", err, out)
		}
		want, _ := os.ReadFile(f)
		if got := EnvSet([]byte(tc.in), tc.key, tc.val); string(got) != string(want) {
			t.Errorf("EnvSet(%q, %s): %q, bash %q", tc.in, tc.key, got, want)
		}
	}
}

func mcpEnv(t *testing.T, x *fakeExec) *Env {
	t.Helper()
	e := testEnv(t, x)
	e.Share = t.TempDir()
	testLedger(t, e)
	put(t, filepath.Join(e.Share, "mcp-catalog", "github.spec"), "NAME=github\nKIND=docker\nskeleton() { echo 'GITHUB_TOKEN='; }\n")
	put(t, filepath.Join(e.Share, "conf", "mcp-catalog", "github.spec"), "NAME=github\nKIND=docker\nskeleton() { printf '# GitHub\\nGITHUB_PERSONAL_ACCESS_TOKEN=\\n'; }\n")
	put(t, filepath.Join(e.Share, "mcp-sync"), "#!/bin/sh\n")
	wire := true
	e.Answers = &answers.Answers{MCPServers: []string{"github"}, WireAgents: &wire}
	e.Secrets = creds.New()
	return e
}

func TestMCPFiles(t *testing.T) {
	e := mcpEnv(t, &fakeExec{})
	st := step(t, catalog.Step{Type: "go:mcp_files"})
	apply(t, e, st)
	// yardo's own spec wins over tack-roles' of the same name.
	if got := read(t, e.Path(mcpCatalog+"/github.spec")); !strings.Contains(got, "PERSONAL_ACCESS") {
		t.Errorf("github.spec = %q", got)
	}
	if fi, _ := os.Stat(e.Path(mcpSync)); fi.Mode().Perm() != 0o755 {
		t.Errorf("mcp-sync mode %v", fi.Mode())
	}
	if !check(t, e, st) {
		t.Error("Check after Apply = false")
	}
	// The catalog is this version's: its mcp-sync may run on it; one spec
	// older, and it isn't.
	if !MCPCatalogCurrent(e.Root, e.Share, e.OS, e.Home) {
		t.Error("MCPCatalogCurrent after Apply = false")
	}
	if err := os.WriteFile(e.Path(mcpCatalog+"/github.spec"), []byte("older"), 0o644); err != nil {
		t.Fatal(err)
	}
	if MCPCatalogCurrent(e.Root, e.Share, e.OS, e.Home) {
		t.Error("MCPCatalogCurrent with an older spec = true")
	}
	apply(t, e, st)
	// A retired spec installed before goes; a team's of that name stays.
	if err := os.WriteFile(e.Path(mcpCatalog+"/aws-api.spec"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if check(t, e, st) {
		t.Error("Check with aws-api.spec installed = true")
	}
	apply(t, e, st)
	if _, err := os.Stat(e.Path(mcpCatalog + "/aws-api.spec")); err == nil {
		t.Error("aws-api.spec is still installed")
	}
	if err := os.WriteFile(e.Path(mcpCatalog+"/aws-api.spec"), []byte("ours"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.Path(mcpCatalog+"/.team-files"), []byte("aws-api.spec\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	apply(t, e, st)
	if got := read(t, e.Path(mcpCatalog+"/aws-api.spec")); got != "ours" {
		t.Errorf("the team's aws-api.spec = %q", got)
	}
}

func TestMCPServersEnv(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash (specs are shell)")
	}
	e := mcpEnv(t, &fakeExec{})
	// Only yardo's spec (tack-roles' names never overlap it).
	if err := os.Remove(filepath.Join(e.Share, "mcp-catalog", "github.spec")); err != nil {
		t.Fatal(err)
	}
	st := step(t, catalog.Step{Type: "go:mcp_servers"})
	if check(t, e, st) {
		t.Fatal("Check with no env file = true")
	}
	apply(t, e, st)
	p := e.Path("~/.mcp/github/env")
	if got := read(t, p); got != "# GitHub\nGITHUB_PERSONAL_ACCESS_TOKEN=\n" {
		t.Errorf("skeleton env = %q", got)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("env mode %v", fi.Mode())
	}
	if !check(t, e, st) {
		t.Error("Check after Apply = false")
	}
	if got := recorded(t, e); len(got) != 1 || got[0] != (answers.Created{Kind: "file", Value: "/home/ada/.mcp/github/env"}) {
		t.Errorf("created = %+v", got)
	}
	// A key typed on a later run goes in; the user's edits stay.
	put(t, p, "# GitHub\nGITHUB_PERSONAL_ACCESS_TOKEN=\nEXTRA=mine\n")
	e.Secrets.MCP["github GITHUB_PERSONAL_ACCESS_TOKEN"] = "ghp_1"
	if check(t, e, st) {
		t.Error("Check with a new key typed = true")
	}
	apply(t, e, st)
	if got := read(t, p); got != "# GitHub\nGITHUB_PERSONAL_ACCESS_TOKEN=ghp_1\nEXTRA=mine\n" {
		t.Errorf("env = %q", got)
	}
	if len(recorded(t, e)) != 1 {
		t.Error("an existing env file was recorded as created")
	}
}

func TestMCPUnit(t *testing.T) {
	active := false
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "systemctl" && (c.Args[0] == "is-enabled" || c.Args[0] == "is-active") && !active {
			return nil, errors.New("inactive")
		}
		return nil, nil
	}}
	e := mcpEnv(t, x)
	e.Answers.MCPListen, e.Answers.MCPPort = "0.0.0.0", 8081
	// Phase 1's single gateway ran as ada: the instance replaces it.
	put(t, e.Path(oldMCPUnit), "[Service]\nUser=ada\n")
	st := step(t, catalog.Step{Type: "go:mcpjungle_unit"})
	if check(t, e, st) {
		t.Fatal("Check = true before the unit is written")
	}
	apply(t, e, st)
	if got := read(t, e.Path(mcpUnit)); !strings.Contains(got, "User=mcp-%i\n") || !strings.Contains(got, "EnvironmentFile=/etc/mcpjungle/%i.env") {
		t.Errorf("unit:\n%s", got)
	}
	// All interfaces: enterprise mode, in a database of its own.
	if got := read(t, e.Path("/etc/mcpjungle/ada.env")); got != "MCP_HOST=0.0.0.0\nMCP_PORT=8081\nMCP_DIR=/home/ada/.mcp\nMCP_DB=/home/ada/.mcp/mcpjungle-enterprise.db\nSERVER_MODE=enterprise\n" {
		t.Errorf("env = %q", got)
	}
	if _, err := os.Stat(e.Path(oldMCPUnit)); err == nil {
		t.Error("the old mcpjungle.service is still there")
	}
	if got := strings.Join(x.commands(), "; "); got != "systemctl disable --now mcpjungle; systemctl daemon-reload; systemctl enable mcpjungle@ada; systemctl restart mcpjungle@ada" {
		t.Errorf("ran %s", got)
	}
	active = true
	if !check(t, e, st) {
		t.Error("Check with the unit written and running = false")
	}
	// Unchanged unit, stopped service: only enable --now.
	active = false
	x.ran = nil
	apply(t, e, st)
	if got := strings.Join(x.commands(), "; "); got != "systemctl enable --now mcpjungle@ada" {
		t.Errorf("ran %s", got)
	}
	// Another user's old gateway is left alone.
	put(t, e.Path(oldMCPUnit), "[Service]\nUser=bob\n")
	active = true
	if !check(t, e, st) {
		t.Error("bob's old gateway made ada's step undone")
	}
}

func TestMCPWaitNotes(t *testing.T) {
	e := mcpEnv(t, &fakeExec{})
	var notes []string
	e.Note = func(s string) { notes = append(notes, s) }
	oldUp, oldTries := mcpUp, mcpWaitTries
	defer func() { mcpUp, mcpWaitTries = oldUp, oldTries }()
	mcpUp, mcpWaitTries = func(context.Context, string) bool { return false }, 1
	apply(t, e, step(t, catalog.Step{Type: "go:mcp_wait"}))
	if len(notes) != 1 || !strings.Contains(notes[0], "journalctl -u mcpjungle@ada") {
		t.Errorf("notes = %q", notes)
	}
}

func TestMCPWireCodex(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "sh" && strings.HasSuffix(c.Args[1], " codex") {
			return nil, nil // codex is installed
		}
		return nil, errors.New("no")
	}}
	e := mcpEnv(t, x)
	st := step(t, catalog.Step{Type: "go:mcp_wire"})
	put(t, e.Path("~/.codex/config.toml"), "model = \"o4\"\n")
	if check(t, e, st) {
		t.Fatal("Check = true before wiring codex")
	}
	apply(t, e, st)
	if got := read(t, e.Path("~/.codex/config.toml")); got != "model = \"o4\"\n\n[mcp_servers.mcpjungle]\nurl = \"http://localhost:8080/mcp\"\n" {
		t.Errorf("config.toml = %q", got)
	}
	if !check(t, e, st) {
		t.Error("Check after wiring = false")
	}
	// The user's port moved: the url is rewritten in place.
	e.Answers.MCPPort = 8082
	if check(t, e, st) {
		t.Error("Check = true with the old port")
	}
	apply(t, e, st)
	if got := read(t, e.Path("~/.codex/config.toml")); got != "model = \"o4\"\n\n[mcp_servers.mcpjungle]\nurl = \"http://localhost:8082/mcp\"\n" {
		t.Errorf("config.toml after the move = %q", got)
	}
	no := false
	e.Answers.WireAgents = &no
	if !check(t, e, st) {
		t.Error("not wiring: Check = false")
	}
}

func TestMCPSyncAlways(t *testing.T) {
	x := &fakeExec{}
	e := mcpEnv(t, x)
	st := step(t, catalog.Step{Type: "go:mcp_sync"})
	if a, ok := st.(Always); !ok || !a.Always() {
		t.Fatal("mcp_sync is not an Always step")
	}
	apply(t, e, st)
	if got := x.commands(); len(got) != 1 || got[0] != "(as user) env MCP_DIR=/home/ada/.mcp MCP_CATALOG="+mcpCatalog+" MCPJUNGLE_REGISTRY=http://127.0.0.1:8080 /usr/local/bin/mcp-sync update --daily github" {
		t.Errorf("ran %q", got)
	}
	// Fix: the newest versions now, not once a day.
	x.ran, e.Reinstall = nil, true
	apply(t, e, st)
	if got := x.commands(); len(got) != 1 || !strings.HasSuffix(got[0], "/mcp-sync update github") {
		t.Errorf("on Fix, ran %q", got)
	}
}

// As root, ~/.mcp is the service user's: yardo reads and writes it
// as mcp-ada, and mcp-sync runs as mcp-ada.
func TestMCPAsServiceUser(t *testing.T) {
	old := mcpAsService
	defer func() { mcpAsService = old }()
	mcpAsService = func(*Env) bool { return true }
	x := &fakeExec{}
	e := mcpEnv(t, x)
	e.Secrets.MCP["github GITHUB_PERSONAL_ACCESS_TOKEN"] = "ghp_1"
	apply(t, e, step(t, catalog.Step{Type: "go:mcp_servers"}))
	// The env's read and write (the reads of the instances' list aside).
	var got []string
	var ran []Cmd
	for i, c := range x.commands() {
		if !strings.HasSuffix(c, instancesFile) {
			got, ran = append(got, c), append(ran, x.ran[i])
		}
	}
	if len(got) != 2 || !strings.HasPrefix(got[0], "(as mcp-ada) sh -c ") || !strings.HasSuffix(got[0], " _ /home/ada/.mcp/github/env") ||
		!strings.HasPrefix(got[1], "(as mcp-ada) sh -c 'umask 077") {
		t.Errorf("ran %q", got)
	}
	if in := string(ran[1].Stdin); !strings.Contains(in, "GITHUB_PERSONAL_ACCESS_TOKEN=ghp_1\n") {
		t.Errorf("wrote %q", in)
	}
	x.ran = nil
	apply(t, e, step(t, catalog.Step{Type: "go:mcp_sync"}))
	if got := x.commands(); len(got) != 1 || !strings.HasPrefix(got[0], "(as mcp-ada) env MCP_DIR=/home/ada/.mcp ") {
		t.Errorf("sync ran %q", got)
	}
}

func TestMCPUserStep(t *testing.T) {
	exists := false
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		switch c.Name {
		case "id":
			if !exists {
				return nil, errors.New("no such user")
			}
			return []byte("mcp-ada docker\n"), nil
		case "stat":
			return []byte("mcp-ada 700\n"), nil
		case "getfacl":
			return []byte("user::rwx\nuser:mcp-ada:--x\ngroup::r-x\n"), nil
		}
		return nil, nil
	}}
	e := mcpEnv(t, x)
	st := step(t, catalog.Step{Type: "go:mcp_user"})
	if check(t, e, st) {
		t.Fatal("Check = true without the service user")
	}
	x.ran = nil
	apply(t, e, st)
	want := []string{
		"id -u mcp-ada",
		"useradd --system --user-group --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin --comment 'MCPJungle gateway for ada' mcp-ada",
		"usermod -aG docker mcp-ada",
		"install -d -m 0700 -o mcp-ada -g mcp-ada /home/ada/.mcp",
		"chown -R mcp-ada:mcp-ada /home/ada/.mcp",
		"setfacl -m u:mcp-ada:x /home/ada",
	}
	if got := x.commands(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("ran\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	exists = true
	if !check(t, e, st) {
		t.Error("Check = false with the user, its group, ~/.mcp and the ACL")
	}
}

func TestMCPWireOpenCodeGoose(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "sh" && (strings.HasSuffix(c.Args[1], " opencode") || strings.HasSuffix(c.Args[1], " goose")) {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	e := mcpEnv(t, x)
	put(t, e.Path(gooseConfig), "# my goose\nGOOSE_PROVIDER: anthropic\nextensions:\n  developer:\n    enabled: true\n    type: builtin\n")
	st := step(t, catalog.Step{Type: "go:mcp_wire"})
	if check(t, e, st) {
		t.Fatal("Check = true before wiring")
	}
	apply(t, e, st)
	oc := read(t, e.Path(openCodeConfig))
	if !strings.Contains(oc, `"$schema"`) || !strings.Contains(oc, `"servers": {`) || !strings.Contains(oc, `"url": "http://localhost:8080/mcp"`) || !strings.Contains(oc, `"type": "remote"`) {
		t.Errorf("opencode.json:\n%s", oc)
	}
	g := read(t, e.Path(gooseConfig))
	for _, want := range []string{"# my goose\n", "GOOSE_PROVIDER: anthropic\n", "  developer:\n", "  mcpjungle:\n", "    uri: http://localhost:8080/mcp\n", "    type: streamable_http\n"} {
		if !strings.Contains(g, want) {
			t.Errorf("config.yaml lacks %q:\n%s", want, g)
		}
	}
	if !check(t, e, st) {
		t.Error("Check = false after wiring")
	}
}

// VPN only (and "tailscale", saved before): the gateway binds every
// interface, needs tokens, and yardo's firewall lets its port in from this
// machine and the VPN interfaces only. Tailscale needn't be up.
func TestMCPListenVPN(t *testing.T) {
	x := &fakeExec{}
	e := mcpEnv(t, x)
	e.Answers.MCPListen, e.Answers.MCPPort = "tailscale", 8081
	apply(t, e, step(t, catalog.Step{Type: "go:mcpjungle_unit"}))
	if got := read(t, e.Path("/etc/mcpjungle/ada.env")); !strings.HasPrefix(got, "MCP_HOST=0.0.0.0\n") || !strings.Contains(got, "SERVER_MODE=enterprise") {
		t.Errorf("env = %q", got)
	}
	if agentURL(e) != "http://localhost:8081/mcp" || mcpURL(e) != "http://127.0.0.1:8081" {
		t.Errorf("urls %s %s", agentURL(e), mcpURL(e))
	}
	fw := step(t, catalog.Step{Type: "go:mcp_firewall"})
	apply(t, e, fw)
	nft := read(t, e.Path("/etc/yardo/firewall/yardo_mcp_ada.nft"))
	for _, want := range []string{"table inet yardo_mcp_ada\ndelete table inet yardo_mcp_ada\n", `tcp dport 8081 iifname "lo" accept`,
		`tcp dport 8081 iifname { "tailscale0", "wt0", "yardo-wg", "tun0", "wg0" } accept`, "tcp dport 8081 meta iiftype 65534 accept", "tcp dport 8081 drop"} {
		if !strings.Contains(nft, want) {
			t.Errorf("table lacks %q:\n%s", want, nft)
		}
	}
	if got := strings.Join(x.commands(), "; "); !strings.Contains(got, "nft -f /etc/yardo/firewall/yardo_mcp_ada.nft") || !strings.Contains(got, "systemctl enable yardo-firewall") {
		t.Errorf("ran %s", got)
	}
	if !check(t, e, fw) {
		t.Error("Check = false after the firewall")
	}
	// Back to this machine only: the table goes.
	e.Answers.MCPListen = ""
	if check(t, e, fw) {
		t.Error("this machine only, the table still there: Check = true")
	}
	apply(t, e, fw)
	if _, err := os.Stat(e.Path("/etc/yardo/firewall/yardo_mcp_ada.nft")); err == nil {
		t.Error("the table's file is still there")
	}
	if !strings.Contains(strings.Join(x.commands(), "; "), "nft delete table inet yardo_mcp_ada") {
		t.Error("the table wasn't deleted")
	}
}

// Containers' published ports: VPN only, this machine only, or (no table)
// everywhere, as Docker does.
func TestDockerPorts(t *testing.T) {
	x := &fakeExec{}
	e := mcpEnv(t, x)
	st := step(t, catalog.Step{Type: "go:docker_ports"})
	if !check(t, e, st) {
		t.Error("everywhere (no table): Check = false")
	}
	e.Answers.DockerPorts = "vpn"
	apply(t, e, st)
	nft := read(t, e.Path("/etc/yardo/firewall/yardo_docker_ports.nft"))
	for _, want := range []string{"hook forward priority filter - 1", `ct state new ct status dnat iifname { "lo", "docker0" } accept`,
		`ct state new ct status dnat iifname { "tailscale0"`, "ct state new ct status dnat meta iiftype 65534 accept", "ct state new ct status dnat drop"} {
		if !strings.Contains(nft, want) {
			t.Errorf("vpn table lacks %q:\n%s", want, nft)
		}
	}
	e.Answers.DockerPorts = "local"
	apply(t, e, st)
	if nft := read(t, e.Path("/etc/yardo/firewall/yardo_docker_ports.nft")); strings.Contains(nft, "tailscale0") {
		t.Errorf("local table lets the VPN in:\n%s", nft)
	}
}

// Beyond this machine the gateway needs tokens: yardo initializes it (the
// admin token lands in ~/.mcp for mcp-sync) and creates the agents' and
// the laptop's (client) from files, so no token is on a command line. A
// client made before its token had a file is replaced, and 0.17's laptop
// removed.
func TestMCPAuth(t *testing.T) {
	var e *Env
	clients := "client\nlaptop\n" // client: made by hand once, its token printed; laptop: 0.17's
	deleted := ""
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		args := strings.Join(c.Args, " ")
		switch {
		case strings.HasSuffix(args, " init-server"):
			put(t, e.Path("~/.mcp/.mcpjungle.conf"), "registry_url: x\naccess_token: admin-1\n")
		case strings.Contains(args, " create mcp-client --conf "):
			clients += strings.TrimSuffix(filepath.Base(c.Args[len(c.Args)-1]), ".json") + "\n"
		case strings.Contains(args, " delete mcp-client "):
			deleted += c.Args[len(c.Args)-1] + " "
		case strings.HasSuffix(args, " list mcp-clients"):
			// As mcpjungle says it: the descriptions name laptop and client too.
			var out []string
			for i, n := range strings.Fields(strings.ReplaceAll(clients, "agent-client", "yardo-agents")) {
				out = append(out, fmt.Sprintf("%d. %s\nDescription:  your laptop (yardo)\nThis client does not have access to any MCP servers.", i+1, n))
			}
			return []byte(strings.Join(out, "\n\n") + "\n"), nil
		}
		return nil, nil
	}}
	e = mcpEnv(t, x)
	put(t, e.Path("~/.mcp/clients/laptop.json"), `{"name": "laptop", "description": "your laptop (yardo)"}`)
	put(t, e.Path("~/.mcp/clients/laptop.token"), "old\n")
	st := step(t, catalog.Step{Type: "go:mcp_auth"})
	if !check(t, e, st) {
		t.Error("this machine only: no tokens, Check = false")
	}
	e.Answers.MCPListen = "0.0.0.0"
	if check(t, e, st) {
		t.Fatal("enterprise, before the tokens: Check = true")
	}
	apply(t, e, st)
	tok := strings.TrimSpace(read(t, e.Path("~/.mcp/agent-token")))
	if len(tok) != 64 {
		t.Errorf("agent token = %q", tok)
	}
	client := read(t, e.Path("~/.mcp/agent-client.json"))
	if !strings.Contains(client, `"allowed_servers": ["*"]`) || !strings.Contains(client, "/home/ada/.mcp/agent-token") || strings.Contains(client, tok) {
		t.Errorf("client config = %s", client)
	}
	for _, c := range x.commands() {
		if strings.Contains(c, tok) {
			t.Errorf("the token is on a command line: %s", c)
		}
		if strings.Contains(c, "mcpjungle") && !strings.Contains(c, "HOME=/home/ada/.mcp") {
			t.Errorf("mcpjungle without ~/.mcp as its home: %s", c)
		}
	}
	lap := strings.TrimSpace(read(t, e.Path("~/.mcp/clients/client.token")))
	if len(lap) != 64 || lap == tok {
		t.Errorf("laptop token = %q", lap)
	}
	if c := read(t, e.Path("~/.mcp/clients/client.json")); !strings.Contains(c, `"name": "client"`) || !strings.Contains(c, "/home/ada/.mcp/clients/client.token") {
		t.Errorf("laptop config = %s", c)
	}
	if deleted != "laptop client " {
		t.Errorf("deleted %q: 0.17's laptop, then the old client", deleted)
	}
	if _, err := os.Stat(e.Path("~/.mcp/clients/laptop.token")); err == nil {
		t.Error("0.17's laptop token is still there")
	}
	if !check(t, e, st) {
		t.Error("Check = false after the tokens")
	}
}

// In enterprise mode the agents send the token; back on this machine only,
// they stop.
func TestMCPWireToken(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "sh" && (strings.HasSuffix(c.Args[1], " codex") || strings.HasSuffix(c.Args[1], " opencode") || strings.HasSuffix(c.Args[1], " goose")) {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	e := mcpEnv(t, x)
	e.Answers.MCPListen = "0.0.0.0"
	put(t, e.Path("~/.mcp/agent-token"), "tok-1\n")
	st := step(t, catalog.Step{Type: "go:mcp_wire"})
	apply(t, e, st)
	if got := read(t, e.Path("~/.codex/config.toml")); !strings.Contains(got, `http_headers = { "Authorization" = "Bearer tok-1" }`) {
		t.Errorf("config.toml = %q", got)
	}
	if got := read(t, e.Path(openCodeConfig)); !strings.Contains(got, `"Authorization": "Bearer tok-1"`) {
		t.Errorf("opencode.json:\n%s", got)
	}
	if got := read(t, e.Path(gooseConfig)); !strings.Contains(got, "Authorization: Bearer tok-1") {
		t.Errorf("goose config.yaml:\n%s", got)
	}
	if !check(t, e, st) {
		t.Error("Check = false after wiring with the token")
	}
	e.Answers.MCPListen = ""
	if check(t, e, st) {
		t.Error("back on this machine only, the token still in the configs: Check = true")
	}
	apply(t, e, st)
	if got := read(t, e.Path("~/.codex/config.toml")); strings.Contains(got, "http_headers") || !strings.Contains(got, `url = "http://localhost:8080/mcp"`) {
		t.Errorf("config.toml after going local = %q", got)
	}
	if got := read(t, e.Path(openCodeConfig)) + read(t, e.Path(gooseConfig)); strings.Contains(got, "Bearer") {
		t.Errorf("a token stayed:\n%s", got)
	}
}

// On the internet: Caddy's site for the user's domain, to the gateway on
// loopback; fail2ban's jail; the gateway itself on loopback, with tokens.
func TestMCPPublic(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "dpkg-query" {
			return []byte("install ok installed"), nil
		}
		return nil, nil
	}}
	e := mcpEnv(t, x)
	e.Answers.MCPListen, e.Answers.MCPDomain, e.Answers.MCPPort = "public", "mcp.example.com", 8081
	if bindHost(e) != "127.0.0.1" || !Enterprise(e) {
		t.Errorf("public: bind %s, enterprise %v", bindHost(e), Enterprise(e))
	}
	// Caddy's repository is there already (no key to fetch in a test).
	repo := aptRepoStep{catalog.Step{Type: "apt_repo", Name: "caddy", Source: caddyRepoBody}}
	put(t, e.Path(repo.keyPath()), "key")
	put(t, e.Path(repo.listPath()), repo.source(e))
	put(t, e.Path(caddyfile), ":80 {\n\tfile_server\n}")
	if err := os.MkdirAll(e.Path("/etc/fail2ban"), 0o755); err != nil {
		t.Fatal(err)
	}
	st := step(t, catalog.Step{Type: "go:mcp_public"})
	apply(t, e, st)
	if got := read(t, e.Path(caddyfile)); !strings.HasPrefix(got, ":80 {\n\tfile_server\n}\n") || !strings.Contains(got, "\nimport /etc/caddy/yardo/*.caddy\n") {
		t.Errorf("Caddyfile:\n%s", got)
	}
	site := read(t, e.Path("/etc/caddy/yardo/mcp-ada.caddy"))
	if !strings.Contains(site, "mcp.example.com {\n\treverse_proxy 127.0.0.1:8081\n") || !strings.Contains(site, "/var/log/caddy/yardo-mcp-ada.log") {
		t.Errorf("site:\n%s", site)
	}
	if got := read(t, e.Path(f2bJail)); !strings.Contains(got, "logpath = /var/log/caddy/yardo-mcp-*.log") {
		t.Errorf("jail:\n%s", got)
	}
	ran := strings.Join(x.commands(), "; ")
	for _, want := range []string{"systemctl enable --now caddy", "systemctl reload caddy", "systemctl try-reload-or-restart fail2ban"} {
		if !strings.Contains(ran, want) {
			t.Errorf("didn't run %q: %s", want, ran)
		}
	}
	if !check(t, e, st) {
		t.Error("Check = false after Apply")
	}
	// A domain that isn't one never reaches Caddy's config.
	e.Answers.MCPDomain = "x.com {\n}\nevil.com"
	if err := st.Apply(context.Background(), e); err == nil {
		t.Error("a bad domain was applied")
	}
	// No longer public: the site goes.
	e.Answers.MCPListen, e.Answers.MCPDomain = "", ""
	apply(t, e, st)
	if _, err := os.Stat(e.Path("/etc/caddy/yardo/mcp-ada.caddy")); err == nil {
		t.Error("the site is still there")
	}
	if !check(t, e, st) {
		t.Error("not public: Check = false")
	}
}

func TestValidDomain(t *testing.T) {
	for d, want := range map[string]bool{"mcp.example.com": true, "a.b-c.io": true, "localhost": false, "x.com {": false, "-a.com": false, "a..com": false, "": false} {
		if ValidDomain(d) != want {
			t.Errorf("ValidDomain(%q) = %v", d, !want)
		}
	}
}

// Another instance of a server (github:work): its own env from the
// spec's skeleton, a spec link to the catalog's, its own typed keys; once
// dropped, the link goes and the env stays.
func TestMCPInstances(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash (specs are shell)")
	}
	e := mcpEnv(t, &fakeExec{})
	if err := os.Remove(filepath.Join(e.Share, "mcp-catalog", "github.spec")); err != nil {
		t.Fatal(err)
	}
	e.Answers.MCPServers = []string{"github", "github:work"}
	e.Secrets.MCP["github-work GITHUB_PERSONAL_ACCESS_TOKEN"] = "ghp_work"
	st := step(t, catalog.Step{Type: "go:mcp_servers"})
	apply(t, e, st)
	if got := read(t, e.Path("~/.mcp/github-work/env")); got != "# GitHub\nGITHUB_PERSONAL_ACCESS_TOKEN=ghp_work\n" {
		t.Errorf("instance env = %q", got)
	}
	if got := read(t, e.Path("~/.mcp/github/env")); strings.Contains(got, "ghp_work") {
		t.Errorf("the instance's key went to github's env: %q", got)
	}
	if got, _ := os.Readlink(e.Path("~/.mcp/github-work/spec")); got != mcpCatalog+"/github.spec" {
		t.Errorf("spec link = %q", got)
	}
	if got := read(t, e.Path("~/.mcp/"+instancesFile)); got != "github-work\n" {
		t.Errorf("instances = %q", got)
	}
	if !check(t, e, st) {
		t.Error("Check after Apply = false")
	}
	if got := strings.Join(servers(e), " "); got != "github github-work" {
		t.Errorf("servers = %q", got)
	}
	// A link made by hand (not yardo's) stays when instances are dropped.
	if err := os.Symlink(mcpCatalog+"/github.spec", e.Path("~/.mcp/mine")); err != nil {
		t.Fatal(err)
	}
	e.Answers.MCPServers = []string{"github"}
	if check(t, e, st) {
		t.Error("Check = true with an instance dropped")
	}
	apply(t, e, st)
	if _, err := os.Lstat(e.Path("~/.mcp/github-work/spec")); err == nil {
		t.Error("the dropped instance's spec link is still there")
	}
	if got := read(t, e.Path("~/.mcp/github-work/env")); !strings.Contains(got, "ghp_work") {
		t.Errorf("the dropped instance's env went: %q", got)
	}
	if _, err := os.Lstat(e.Path("~/.mcp/mine")); err != nil {
		t.Error("a link made by hand was removed")
	}
	if !check(t, e, st) {
		t.Error("Check after dropping = false")
	}
}

// An AWS server's env still as v0.22.0 made it (read-only, which hid its
// API tool) gets the new default; read-only picked since, or another
// server's, stays.
func TestUpgradedAWSEnv(t *testing.T) {
	old := []byte("AWS_REGION=us-east-1\nAWS_PROFILE=shared\n\n" + oldAWSReadOnly + "\n#AWS_MCP_ENDPOINT_REGION=\n")
	got := upgraded(mcpServer{name: "aws-prod", spec: "aws"}, old)
	if EnvGet(got, "READ_OPERATIONS_ONLY") != "false" || EnvGet(got, "AWS_PROFILE") != "shared" || strings.Contains(string(got), "Only read operations") {
		t.Errorf("upgraded:\n%s", got)
	}
	if again := upgraded(mcpServer{name: "aws-prod", spec: "aws"}, got); string(again) != string(got) {
		t.Error("not once")
	}
	picked := []byte(strings.Replace(newAWSReadOnly, "READ_OPERATIONS_ONLY=false", "READ_OPERATIONS_ONLY=true", 1))
	if got := upgraded(mcpServer{name: "aws-x", spec: "aws"}, picked); string(got) != string(picked) {
		t.Errorf("picked read-only changed:\n%s", got)
	}
	if got := upgraded(mcpServer{name: "jira", spec: "jira"}, old); string(got) != string(old) {
		t.Error("another server's changed")
	}
	// The same words as the skeleton's.
	spec, err := os.ReadFile("../assets/conf/mcp-catalog/aws.spec")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(spec), newAWSReadOnly) {
		t.Error("newAWSReadOnly isn't aws.spec's skeleton's")
	}
}

// A run brings an AWS server's old read-only env up to date: Check says
// so, Apply changes just that.
func TestMCPServersUpgradeAWS(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash (specs are shell)")
	}
	e := mcpEnv(t, &fakeExec{})
	put(t, filepath.Join(e.Share, "conf", "mcp-catalog", "aws.spec"), "KIND=docker\nskeleton() { echo 'AWS_REGION='; }\n")
	e.Answers.MCPServers = []string{"aws:prod"}
	st := step(t, catalog.Step{Type: "go:mcp_servers"})
	apply(t, e, st)
	p := e.Path("~/.mcp/aws-prod/env")
	put(t, p, "AWS_REGION=us-east-1\n"+oldAWSReadOnly)
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if check(t, e, st) {
		t.Fatal("Check with the old read-only default = true")
	}
	apply(t, e, st)
	if got := read(t, p); got != "AWS_REGION=us-east-1\n"+newAWSReadOnly {
		t.Errorf("env = %q", got)
	}
	if !check(t, e, st) {
		t.Error("Check after Apply = false")
	}
}

// A server whose spec was renamed (kubernetes is k8s): its settings move
// to its new name through mcp-sync rename, from either name it had
// (kubernetes-k8s-dev1 or kubernetes-dev1 for k8s-dev1); one already
// there stays.
func TestMCPServersRenamedSpec(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash (specs are shell)")
	}
	for _, old := range []string{"kubernetes-k8s-dev1", "kubernetes-dev1"} {
		x := &fakeExec{}
		e := mcpEnv(t, x)
		x.reply = func(c Cmd) ([]byte, error) {
			if n := len(c.Args); n >= 3 && c.Args[n-3] == "rename" {
				return nil, os.Rename(e.Path("~/.mcp/"+c.Args[n-2]), e.Path("~/.mcp/"+c.Args[n-1]))
			}
			return nil, nil
		}
		put(t, filepath.Join(e.Share, "conf", "mcp-catalog", "k8s.spec"), "KIND=docker\nskeleton() { echo 'KUBECONFIG='; }\n")
		e.Answers.MCPServers = []string{"k8s:dev1"}
		put(t, e.Path(fmt.Sprintf("~/.mcp/%s/env", old)), "KUBECONFIG=~/.kube/config\n")
		apply(t, e, step(t, catalog.Step{Type: "go:mcp_servers"}))
		if got := read(t, e.Path("~/.mcp/k8s-dev1/env")); got != "KUBECONFIG=~/.kube/config\n" {
			t.Errorf("%s: env = %q (ran %v)", old, got, x.commands())
		}
		renames := 0
		for _, c := range x.commands() {
			if strings.Contains(c, fmt.Sprintf("mcp-sync rename %s k8s-dev1", old)) {
				renames++
			}
		}
		if renames != 1 {
			t.Errorf("%s: ran %v", old, x.commands())
		}
		x.ran = nil
		apply(t, e, step(t, catalog.Step{Type: "go:mcp_servers"}))
		if strings.Contains(strings.Join(x.commands(), "\n"), "rename") {
			t.Errorf("%s: renamed again: %v", old, x.commands())
		}
	}
}

// A KEY= line wins over a comment that reads like one (a skeleton's
// prose); duplicate KEY= lines go, the last would win.
func TestEnvSet(t *testing.T) {
	for _, tc := range []struct{ in, key, val, want string }{
		{"# KUBECONFIG=~/.kube/config. More words\nKUBECONFIG=\n", "KUBECONFIG", "~/.kube/x", "# KUBECONFIG=~/.kube/config. More words\nKUBECONFIG=~/.kube/x\n"},
		{"KUBECONFIG=~/.kube/a\nKUBECONFIG=\nZ=1\n", "KUBECONFIG", "~/.kube/b", "KUBECONFIG=~/.kube/b\nZ=1\n"},
		{"#A=1\n#A=2\n", "A", "3", "A=3\n#A=2\n"},
		{"B=1\n", "A", "x", "B=1\nA=x\n"},
	} {
		if got := string(EnvSet([]byte(tc.in), tc.key, tc.val)); got != tc.want {
			t.Errorf("EnvSet(%q, %s): %q, want %q", tc.in, tc.key, got, tc.want)
		}
	}
}

// A server turned off asks for nothing: its empty keys aren't missing.
func TestMCPServersMissingOff(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash (specs are shell)")
	}
	e := mcpEnv(t, &fakeExec{})
	put(t, filepath.Join(e.Share, "conf", "mcp-catalog", "jira.spec"), "KIND=docker\nREQUIRED=JIRA_API_TOKEN\n")
	e.Answers.MCPServers = []string{"github", "jira"}
	put(t, e.Path("~/.mcp/jira/env"), "JIRA_API_TOKEN=\n")
	miss := func() []string {
		return mcpServersStep{}.Missing(context.Background(), e)
	}
	if got := miss(); !slices.Equal(got, []string{"~/.mcp/jira/env: JIRA_API_TOKEN"}) {
		t.Fatalf("on: missing %q", got)
	}
	put(t, e.Path("~/.mcp/jira/off"), "")
	if got := miss(); len(got) != 0 {
		t.Errorf("jira off: missing %q", got)
	}
	_ = os.Remove(e.Path("~/.mcp/jira/off"))
	put(t, e.Path("~/.mcp/off"), "")
	if got := miss(); len(got) != 0 {
		t.Errorf("all off: missing %q", got)
	}
}

// The gateway moves from OpenCode's older mcp.mcpjungle to mcp.servers,
// the user's other servers and settings kept.
func TestOpenCodeWiredMoves(t *testing.T) {
	cur := []byte(`{"model": "m", "mcp": {"mcpjungle": {"type": "remote", "url": "http://localhost:8080/mcp", "enabled": true}, "servers": {"mine": {"type": "local", "command": ["x"]}}}}`)
	b, changed, err := openCodeWired(cur, "http://localhost:8080/mcp", nil)
	if err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	var doc struct {
		Model string
		MCP   map[string]any
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	servers, _ := doc.MCP["servers"].(map[string]any)
	if doc.Model != "m" || doc.MCP["mcpjungle"] != nil || servers["mine"] == nil || servers["mcpjungle"] == nil {
		t.Errorf("config:\n%s", b)
	}
	if _, changed, _ := openCodeWired(b, "http://localhost:8080/mcp", nil); changed {
		t.Error("a second wiring changed it again")
	}
}
