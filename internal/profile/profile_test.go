package profile

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
)

func cat(t *testing.T) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const sample = `
picks      = ["essentials", "zsh", "neovim", "tmux", "docker", "go", "k8s", "terraform"]
mise_extra = ["starship", "terraform@1.9"]
[git]
name  = "Ada Lovelace"
email = "ada@example.com"
[system]
tz = "Europe/Istanbul"
[mcp]
servers = ["github", "context7"]
`

func TestTypoRejected(t *testing.T) {
	_, err := Parse("p.toml", []byte(`pick = ["cli"]`))
	if err == nil || !strings.Contains(err.Error(), "unknown key pick") {
		t.Errorf("err = %v", err)
	}
	if _, err := Parse("p.toml", []byte("[git]\nnmae = \"x\"\n")); err == nil || !strings.Contains(err.Error(), "git.nmae") {
		t.Errorf("err = %v", err)
	}
}

func TestOldAndUnknownIDs(t *testing.T) {
	p, err := Parse("p.toml", []byte(`picks = ["shell", "nope", "mise"]`))
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{}
	_, warn := p.Apply(a, cat(t))
	if want := []string{"zsh"}; !reflect.DeepEqual(a.Picks, want) {
		t.Errorf("picks = %v, want %v", a.Picks, want)
	}
	if len(warn) != 2 || !strings.Contains(warn[0], `"nope"`) || !strings.Contains(warn[1], `"mise"`) {
		t.Errorf("warnings = %v", warn)
	}
}

func TestApplyAccumulates(t *testing.T) {
	p, err := Parse("p.toml", []byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{Picks: []string{"dbclients"}, Git: answers.Git{Name: "Old"}}
	if _, w := p.Apply(a, cat(t)); len(w) != 0 {
		t.Errorf("warnings: %v", w)
	}
	if a.Picks[0] != "dbclients" || len(a.Picks) != 9 || a.Git.Name != "Ada Lovelace" || a.TZ != "Europe/Istanbul" || len(a.MCPServers) != 2 {
		t.Errorf("answers = %+v", a)
	}
}

// Exported on one machine, applied on a fresh one: the same answers.
func TestRoundTrip(t *testing.T) {
	yes := true
	src := &answers.Answers{Picks: []string{"dbclients", "zsh"}, MiseExtra: []string{"starship"}, Git: answers.Git{Name: "Ada", Email: "ada@example.com"},
		TZ: "UTC", MCPServers: []string{"github"}, MCPListen: "127.0.0.1", WireAgents: &yes}
	b := Export(src, nil, "")
	p, err := Parse("exported", b)
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	dst := &answers.Answers{}
	p.Apply(dst, cat(t))
	if !Equal(src, dst) || dst.WireAgents == nil || !*dst.WireAgents {
		t.Errorf("round trip:\n%s\n got %+v", b, dst)
	}
	if strings.Contains(string(b), "token") || strings.Contains(string(b), "user") {
		t.Errorf("export carries the user or a secret:\n%s", b)
	}
}

func TestBadListen(t *testing.T) {
	if _, err := Parse("p", []byte("[mcp]\nlisten = \"10.0.0.1\"\n")); err == nil {
		t.Error("want an error for listen 10.0.0.1")
	}
}

func TestSecretsRefused(t *testing.T) {
	for _, src := range []string{
		"picks = []\n[creds]\nANTHROPIC_API_KEY = \"sk-1\"\n",
		"picks = []\ngithub_token = \"ghp\"\n",
		"picks = []\n[mcp]\nservers = []\n[mcp.github]\nGITHUB_PERSONAL_ACCESS_TOKEN = \"x\"\n",
		"picks = []\n[tailscale]\nauthkey = \"tskey\"\n",
	} {
		_, err := Parse("p.toml", []byte(src))
		if err == nil || !strings.Contains(err.Error(), "never hold secrets") {
			t.Errorf("%q: err = %v", src, err)
		}
	}
	if _, err := Parse("p.toml", []byte("picks = []\ncolour = \"red\"\n")); err == nil || !strings.Contains(err.Error(), "unknown key colour") {
		t.Errorf("plain unknown key: %v", err)
	}
}

func apply(t *testing.T, a *answers.Answers, src string) []string {
	t.Helper()
	p, err := Parse("p.toml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	dropped, warn := p.Apply(a, cat(t))
	if len(warn) > 0 {
		t.Errorf("warnings: %v", warn)
	}
	return dropped
}

// A named profile applied again replaces its layer; hand picks and other
// layers' picks stay.
func TestNamedLayerReplaces(t *testing.T) {
	a := &answers.Answers{}
	apply(t, a, `picks = ["dbclients", "go"]`) // unnamed: like picks made by hand
	apply(t, a, `name = "team"
picks = ["docker", "k8s", "go", "terraform"]`)
	apply(t, a, `name = "infra"
picks = ["terraform"]`)
	a.Pick([]string{"docker"}) // by hand, after the team listed it
	dropped := apply(t, a, `name = "team"
picks = ["neovim"]`)
	if want := []string{"k8s"}; !reflect.DeepEqual(dropped, want) {
		t.Errorf("dropped = %v, want %v", dropped, want)
	}
	if want := []string{"dbclients", "go", "docker", "terraform", "neovim"}; !reflect.DeepEqual(a.Picks, want) {
		t.Errorf("picks = %v, want %v", a.Picks, want)
	}
	if want := []string{"neovim"}; !reflect.DeepEqual(a.Layers["team"], want) {
		t.Errorf("team layer = %v", a.Layers["team"])
	}
	// The same profile again drops nothing.
	if d := apply(t, a, "name = \"team\"\npicks = [\"neovim\"]\n"); len(d) != 0 {
		t.Errorf("re-apply dropped %v", d)
	}
}

func TestUserAndName(t *testing.T) {
	a := &answers.Answers{User: "ubuntu"}
	apply(t, a, `user = "ada"`)
	if a.User != "ada" {
		t.Errorf("user = %q", a.User)
	}
	for _, src := range []string{`user = "Ada Lovelace"`, `user = "root;rm"`, `name = "a b"`, `name = ""
user = "-x"`} {
		if _, err := Parse("p.toml", []byte(src)); err == nil {
			t.Errorf("%s: want an error", src)
		}
	}
}

func TestLock(t *testing.T) {
	src := &answers.Answers{Picks: []string{"go"}}
	lock := &answers.Lock{Mise: map[string]string{"go": "1.23.4", "go:golang.org/x/tools/gopls": "0.16.2"}, Apt: map[string]string{"docker-ce": "5:27.3.1-1~ubuntu.24.04~noble"}}
	b := Export(src, lock, "")
	p, err := Parse("exported", b)
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	if !reflect.DeepEqual(p.Lock, lock) {
		t.Errorf("lock round trip:\n%s\n got %+v", b, p.Lock)
	}
	if strings.Contains(string(Export(src, &answers.Lock{}, "")), "lock") {
		t.Error("an empty lock is exported")
	}
	for _, bad := range []string{"[lock.mise]\ngo = \"1.2 3\"\n", "[lock.apt]\ncurl = \"\"\n", "[lock.mise]\ngo = \"$(x)\"\n", "[lock]\nkubectl = \"1.31.2\"\n"} {
		if _, err := Parse("p.toml", []byte(bad)); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

// export --name: the exported profile is a layer, so a changed one drops
// what it no longer lists; an unnamed export says how to make it one.
func TestExportNamed(t *testing.T) {
	src := &answers.Answers{Picks: []string{"dbclients", "go"}}
	b := Export(src, nil, "team")
	if strings.Contains(string(b), "Unnamed") {
		t.Errorf("named export has the unnamed hint:\n%s", b)
	}
	a := &answers.Answers{}
	apply(t, a, string(b))
	if d := apply(t, a, "name = \"team\"\npicks = [\"go\"]\n"); !reflect.DeepEqual(d, []string{"dbclients"}) {
		t.Errorf("dropped = %v, want [dbclients]", d)
	}
	if !strings.Contains(string(Export(src, nil, "")), "--name") {
		t.Error("unnamed export should say how to name it")
	}
}

// Another instance of a server (grafana:prod) is a server entry of its
// own; one that isn't a name is an error.
func TestMCPInstancesInProfile(t *testing.T) {
	p, err := Parse("p.toml", []byte("[mcp]\nservers = [\"grafana\", \"grafana:prod\"]\n"))
	if err != nil || len(p.MCP.Servers) != 2 {
		t.Fatalf("p = %+v, err %v", p, err)
	}
	if _, err := Parse("p.toml", []byte("[mcp]\nservers = [\"grafana:Prod Box\"]\n")); err == nil || !strings.Contains(err.Error(), "mcp.servers") {
		t.Errorf("bad instance: err = %v", err)
	}
}

// A tool the user uninstalled stays off when a profile lists it again,
// with a warning naming it.
func TestApplySkipsDeclined(t *testing.T) {
	p, err := Parse("p.toml", []byte("name = \"team\"\npicks = [\"aws\", \"terraform\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{Declined: []string{"aws"}}
	_, w := p.Apply(a, cat(t))
	if !slices.Equal(a.Picks, []string{"terraform"}) || len(w) != 1 || !strings.Contains(w[0], "aws skipped: you uninstalled it") {
		t.Errorf("picks %q warnings %q", a.Picks, w)
	}
}

// A profile asks nothing: its new git hosts get ~/.ssh/identities/<item>,
// a host already set up keeps its key; it can set ssh_accept_new, which
// export keeps.
func TestProfileGitKeys(t *testing.T) {
	p, err := Parse("p.toml", []byte("ssh_accept_new = true\npicks = [\"github\", \"bitbucket\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{Picks: []string{"bitbucket"}, Bitbucket: answers.GitHost{Mode: "agent"}}
	p.Apply(a, cat(t))
	if a.GitHub.Key != "~/.ssh/identities/github" || a.Bitbucket.Key != "" || a.SSHAcceptNew != "on" {
		t.Errorf("github %+v bitbucket %+v accept %q", a.GitHub, a.Bitbucket, a.SSHAcceptNew)
	}
	if b := Export(a, nil, ""); !strings.Contains(string(b), "ssh_accept_new = true") {
		t.Errorf("export:\n%s", b)
	}
}

// sessions sets Session on login; only tmux, zellij and off are good.
func TestSessions(t *testing.T) {
	p, err := Parse("p.toml", []byte("sessions = \"zellij\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{}
	p.Apply(a, nil)
	if a.Session != "zellij" {
		t.Errorf("session %q", a.Session)
	}
	if b := Export(a, nil, ""); !strings.Contains(string(b), `sessions = "zellij"`) {
		t.Errorf("export:\n%s", b)
	}
	if _, err := Parse("p.toml", []byte("sessions = \"screen\"\n")); err == nil || !strings.Contains(err.Error(), "want tmux, zellij or off") {
		t.Errorf("bad value: %v", err)
	}
}

func TestApplySkipsOtherSystems(t *testing.T) {
	p, err := Parse("p.toml", []byte(`picks = ["fail2ban"]`))
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{}
	_, warn := p.Apply(a, cat(t).For("darwin"))
	if len(a.Picks) != 0 || len(warn) != 1 || !strings.Contains(warn[0], "fail2ban is not available on") {
		t.Errorf("picks = %v, warnings = %v", a.Picks, warn)
	}
}
