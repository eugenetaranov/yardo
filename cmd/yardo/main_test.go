package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/creds"
	"github.com/eugenetaranov/yardo/internal/plan"
	"github.com/eugenetaranov/yardo/internal/profile"
	"github.com/eugenetaranov/yardo/internal/run"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

func TestMain(m *testing.M) {
	// The Linux catalog and behaviour, on any system the tests run on;
	// tests of the Mac's set goos themselves.
	goos, steps.System = "linux", "linux"
	// Homes (and the users' answers files) under a temp dir, not the real one.
	dir, err := os.MkdirTemp("", "yardo-homes")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("YARDO_HOMES", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func TestDryRunPlan(t *testing.T) {
	state := t.TempDir()
	me, _ := user.Current()
	if err := answers.Write(state, &answers.Answers{User: me.Username, Picks: []string{"zsh", "terraform"}, MiseExtra: []string{"starship"}}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if err := cli([]string{"--yes", "--dry-run", "--state", state}, &out, &errb); err != nil {
		t.Fatalf("run: %v\n%s", err, errb.String())
	}
	got := out.String()
	for _, want := range []string{"For user: " + me.Username, "zsh (login shell)\n  apt    zsh git\n  shell  ", "  clone  https://github.com/romkatv/powerlevel10k.git", "mise   terraform@latest terragrunt@latest", "Extra mise tools\n  mise   starship", "== Install\n", "== Configure\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestYesWithoutAnswers(t *testing.T) {
	err := cli([]string{"--yes", "--dry-run", "--state", t.TempDir()}, &bytes.Buffer{}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no saved choices yet") {
		t.Errorf("err = %v", err)
	}
}

func TestLegacyCmd(t *testing.T) {
	c := legacyCmd("/usr/local/share/yardo/yardo.sh", "/var/lib/yardo", "--only", "docker")
	if c.String() != "bash /usr/local/share/yardo/yardo.sh --only docker" {
		t.Errorf("cmd = %s", c)
	}
	env := strings.Join(c.Env, " ")
	if !strings.Contains(env, "YARDO_STATE=/var/lib/yardo") || !strings.Contains(env, "YARDO_SHARE=/usr/local/share/yardo") {
		t.Errorf("env = %v", c.Env)
	}
	if legacyRunner(nil, "/nonexistent/yardo.sh", "/tmp") != nil {
		t.Error("a missing bash installer should give no legacy runner")
	}
}

func TestBashHandles(t *testing.T) {
	for args, want := range map[string]bool{
		"": false, "--dry-run": false, "forget": true, "forget --yes": true, "--help": false,
		"--yes": false, "-y --dry-run": false, "--verify": false, "--version": false,
	} {
		if got := bashHandles(strings.Fields(args)); got != want {
			t.Errorf("bashHandles(%q) = %v, want %v", args, got, want)
		}
	}
}

func TestExportAndProfile(t *testing.T) {
	me, _ := user.Current()
	src := t.TempDir()
	if err := answers.Write(src, &answers.Answers{User: me.Username, Picks: []string{"dbclients", "terraform"}, TZ: "UTC"}); err != nil {
		t.Fatal(err)
	}
	f := t.TempDir() + "/team.toml"
	if err := cli([]string{"--state", src, "export", f}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := cli([]string{"--state", src, "export", "a.toml", "b.toml"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Error("export with two files: want an error")
	}
	// What's locked depends on what this machine has; it must parse back.
	var locked bytes.Buffer
	if err := cli([]string{"--state", src, "export", "--lock"}, &locked, &bytes.Buffer{}); err != nil || !strings.Contains(locked.String(), "terraform") {
		t.Errorf("export --lock: %v\n%s", err, locked.String())
	}
	if _, err := profile.Parse("locked", locked.Bytes()); err != nil {
		t.Errorf("export --lock doesn't parse: %v\n%s", err, locked.String())
	}
	me2 := t.TempDir() + "/me.toml"
	if err := os.WriteFile(me2, []byte("[system]\ntz = \"Europe/Berlin\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	t.Setenv("SUDO_USER", me.Username)
	var out bytes.Buffer
	if err := cli([]string{"--state", dst, "--profile", f, "--profile", me2, "--yes", "--dry-run"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Terraform") || !strings.Contains(out.String(), "DB clients") {
		t.Errorf("dry run of the profile:\n%s", out.String())
	}
	if _, err := os.Stat(dst + "/answers.json"); err == nil {
		t.Error("--dry-run saved the profile's answers")
	}
	if err := cli([]string{"--state", dst, "--profile", "http://example.com/p.toml", "--yes", "--dry-run"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "https") {
		t.Errorf("plain http profile: err = %v", err)
	}
}

// A named profile applied again lists what it dropped; --user names a
// user to create, which a dry run only reports.
func TestProfileLayersAndUser(t *testing.T) {
	me, _ := user.Current()
	state := t.TempDir()
	a := &answers.Answers{User: me.Username, Picks: []string{"dbclients", "neovim", "terraform"}, Layers: map[string][]string{"team": {"neovim", "terraform"}}}
	if err := answers.Write(state, a); err != nil {
		t.Fatal(err)
	}
	f := t.TempDir() + "/team.toml"
	if err := os.WriteFile(f, []byte("name = \"team\"\npicks = [\"neovim\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	t.Setenv("SUDO_USER", me.Username)
	if err := cli([]string{"--state", state, "--profile", f, "--yes", "--dry-run"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	// Layers are per user: a new user has nothing for the profile to drop.
	if err := cli([]string{"--state", state, "--profile", f, "--user", "yardonewuser", "--yes", "--dry-run"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.Count(got, "Dropped by the profile") != 1 {
		t.Errorf("want one drop list (for %s):\n%s", me.Username, got)
	}
	for _, want := range []string{"Dropped by the profile (still installed, no longer re-applied):\n  - Terraform + terragrunt, tflint, terraform-docs, checkov (terraform)\n", "Would create user yardonewuser", "For user: yardonewuser\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Terraform\n") {
		t.Errorf("dropped item still planned:\n%s", got)
	}
	if b, _, _ := answers.Read(state); b.User != me.Username {
		t.Error("--dry-run saved the answers")
	}
	if err := cli([]string{"--state", state, "--user", "Bad User", "--yes", "--dry-run"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Error("want an error for --user 'Bad User'")
	}
}

type fakeExec struct{ cmds []string }

func (f *fakeExec) Run(_ context.Context, c steps.Cmd) ([]byte, error) {
	f.cmds = append(f.cmds, c.String())
	if c.Name == "id" {
		return []byte("ubuntu adm sudo docker\n"), nil
	}
	return nil, nil
}

func TestCreateUser(t *testing.T) {
	sudoersDir = t.TempDir()
	x := &fakeExec{}
	if err := createUser(context.Background(), x, "ada", "ubuntu"); err != nil {
		t.Fatal(err)
	}
	if want := "useradd -m -U -s /bin/bash -G adm,sudo,docker ada"; len(x.cmds) != 2 || x.cmds[1] != want {
		t.Errorf("commands = %q, want %q last", x.cmds, want)
	}
	b, err := os.ReadFile(sudoersDir + "/90-yardo-ada")
	if err != nil || string(b) != "ada ALL=(ALL) NOPASSWD:ALL\n" {
		t.Errorf("sudo rule = %q, %v", b, err)
	}
}

// A profile's [lock] shows in the plan: exact mise versions, apt pkg=ver.
func TestProfileLockPlan(t *testing.T) {
	me, _ := user.Current()
	t.Setenv("SUDO_USER", me.Username)
	f := t.TempDir() + "/locked.toml"
	src := "picks = [\"zsh\", \"terraform\"]\nmise_extra = [\"starship\"]\n[lock.mise]\nterraform = \"1.9.8\"\nstarship = \"1.21.1\"\n[lock.apt]\nzsh = \"5.9-6ubuntu2\"\n"
	if err := os.WriteFile(f, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := cli([]string{"--state", t.TempDir(), "--profile", f, "--yes", "--dry-run"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"apt    zsh=5.9-6ubuntu2 git\n", "mise   terraform@1.9.8 ", "Extra mise tools\n  mise   starship@1.21.1\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out.String())
		}
	}
}

func TestTargets(t *testing.T) {
	root := t.TempDir()
	st := &answers.Store{State: root + "/state", IsSystem: func(string) bool { return false },
		Account: func(n string) (answers.Account, error) {
			return answers.Account{Home: fmt.Sprintf("%s/%s", root, n), UID: os.Getuid(), GID: os.Getgid()}, os.MkdirAll(fmt.Sprintf("%s/%s", root, n), 0o755)
		}}
	for _, u := range []string{"bob", "ada"} {
		if err := st.Save(&answers.Answers{User: u, Picks: []string{"zsh"}}); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SUDO_USER", "ubuntu")
	o := &options{}
	if got, err := o.targets(st, nil, false, &bytes.Buffer{}); err != nil || strings.Join(got, " ") != "ada bob" {
		t.Errorf("--yes: %v, %v", got, err)
	}
	if got, _ := o.targets(st, []*profile.Profile{{User: "cy"}, {}}, false, &bytes.Buffer{}); strings.Join(got, " ") != "cy" {
		t.Errorf("profile user: %v", got)
	}
	// Interactive: the user who ran sudo, without asking.
	if got, err := o.targets(st, nil, true, &bytes.Buffer{}); err != nil || strings.Join(got, " ") != "ubuntu" {
		t.Errorf("interactive: %v, %v", got, err)
	}
	if got, _ := o.targets(st, []*profile.Profile{{}}, false, &bytes.Buffer{}); strings.Join(got, " ") != "ubuntu" {
		t.Errorf("profile without a user: %v", got)
	}
	o.user = "dee"
	if got, _ := o.targets(st, []*profile.Profile{{User: "cy"}}, false, &bytes.Buffer{}); strings.Join(got, " ") != "dee" {
		t.Errorf("--user: %v", got)
	}
}

// yardo gitkey: the key on stdin, set up alone for the sudo user.
func TestGitKeySubcommand(t *testing.T) {
	me, _ := user.Current()
	t.Setenv("SUDO_USER", me.Username)
	state := t.TempDir()
	if err := answers.Write(state, &answers.Answers{User: me.Username, Picks: []string{"zsh", "dbclients"}}); err != nil {
		t.Fatal(err)
	}
	keyf := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyf, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nx\n-----END OPENSSH PRIVATE KEY-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(keyf)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	old := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = old }()
	var out bytes.Buffer
	if err := cli([]string{"--state", state, "--dry-run", "gitkey", "--host", "github.com", "--host", "git.acme.io"}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if !strings.Contains(got, "SSH for git") || !strings.Contains(got, "write the key sent on stdin to ~/.ssh/yardo_git_key for git.acme.io") ||
		!strings.Contains(got, "write the key given to ~/.ssh/identities/github for github.com") {
		t.Errorf("plan:\n%s", got)
	}
	if strings.Contains(got, "zsh (login shell)") {
		t.Errorf("gitkey ran more than its item:\n%s", got)
	}
	if err := cli([]string{"--state", state, "--dry-run", "gitkey", "--host", "bad host"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Error("want an error for a bad --host")
	}
	if err := cli([]string{"--state", state, "--dry-run", "gitkey", "bitbukcet"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Error("want an error for a bad provider")
	}
	// Bitbucket, named or by its host: its identity, the key replaced
	// only with --replace.
	for _, args := range [][]string{{"bitbucket"}, {"--host", "bitbucket.org"}, {"--replace", "bitbucket"}} {
		if _, err := in.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := cli(append([]string{"--state", state, "--dry-run", "gitkey"}, args...), &out, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		want := "write the key given to ~/.ssh/identities/bitbucket for bitbucket.org"
		if !strings.Contains(out.String(), want) || strings.Contains(out.String(), "github.com") {
			t.Errorf("%v: plan:\n%s", args, out.String())
		}
	}
}

// The key yardo gitkey is given goes in the run's secrets, never the
// answers.
func TestGiveKey(t *testing.T) {
	key := []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nsecret\n-----END OPENSSH PRIVATE KEY-----\n")
	o := &options{gitKey: key, gitProviders: []string{"bitbucket"}, gitHosts: []string{"git.acme.io"}, gitReplace: true}
	a, sec := &answers.Answers{}, creds.New()
	picks := o.giveKey(a, sec)
	if strings.Join(picks, " ") != "gitkey bitbucket" {
		t.Errorf("picks = %v", picks)
	}
	if !bytes.Equal(sec.GitKeys["bitbucket"], key) || !sec.GitReplace["bitbucket"] || !bytes.Equal(sec.GitKey, key) {
		t.Errorf("secrets = %+v", sec)
	}
	b, _ := json.Marshal(a)
	if bytes.Contains(b, []byte("secret")) || a.Bitbucket.Key != "~/.ssh/identities/bitbucket" {
		t.Errorf("answers: %s", b)
	}
}

// Git defaults keeps the global ignores as a block, not a one-off file.
func TestDryRunGitIgnores(t *testing.T) {
	me, _ := user.Current()
	state := t.TempDir()
	if err := answers.Write(state, &answers.Answers{User: me.Username, Picks: []string{"gitcfg"}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := cli([]string{"--yes", "--dry-run", "--state", state}, &out, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "block  ~/.config/git/ignore (yardo's block from gitignore_global)") {
		t.Errorf("plan:\n%s", out.String())
	}
}

// New keys come last: where to add each, then the key alone on its line.
func TestPrintKeys(t *testing.T) {
	state := t.TempDir()
	rows := "github.com\ton GitHub\t~/.ssh/yardo_git_key.pub\tssh-ed25519 AAAA1 ada@vm (git)\n" +
		"git.acme.io\tthere\t~/.ssh/yardo_git_key.pub\tssh-ed25519 AAAA1 ada@vm (git)\n" +
		"bitbucket.org\ton Bitbucket\t~/.ssh/id_ed25519.pub\tssh-ed25519 BBBB2 ada@vm\n"
	if err := os.WriteFile(filepath.Join(state, keysFile), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printKeys(&out, readKeys(state), "/home/ada")
	want := "\nSSH key to add\n  github.com: on GitHub\n  git.acme.io: there\n\nssh-ed25519 AAAA1 ada@vm (git)\n\nShow it again: cat /home/ada/.ssh/yardo_git_key.pub\n" +
		"\nSSH key to add\n  bitbucket.org: on Bitbucket\n\nssh-ed25519 BBBB2 ada@vm\n\nShow it again: cat /home/ada/.ssh/id_ed25519.pub\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
	out.Reset()
	printKeys(&out, readKeys(t.TempDir()), "/home/ada")
	if out.Len() != 0 {
		t.Errorf("no keys: %q", out.String())
	}
	// A run prints only the keys it made.
	before := readKeys(state)[:1]
	out.Reset()
	printKeys(&out, newKeys(before, readKeys(state)), "/home/ada")
	if strings.Contains(out.String(), "AAAA1") || !strings.Contains(out.String(), "BBBB2") {
		t.Errorf("this run's: %q", out.String())
	}
}

// Keys to add: kept across runs, one per key; a git host's goes once its
// item reads working, and d (dropKey) takes one off.
func TestKeysToAdd(t *testing.T) {
	state := t.TempDir()
	rows := "github.com\tgithub.com/settings/keys\t~/.ssh/identities/github.pub\tssh-ed25519 GH ada@vm\n" +
		"github.com\tgithub.com/settings/keys\t~/.ssh/identities/github.pub\tssh-ed25519 GH ada@vm\n" +
		"bitbucket.org\tbitbucket.org/account/settings/ssh-keys\t~/.ssh/identities/bitbucket.pub\tssh-ed25519 BB ada@vm\n"
	if err := os.WriteFile(filepath.Join(state, keysFile), []byte(rows), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{User: "ada"}
	ks := keysToAdd(state, a, func(string) bool { return false })
	if len(ks) != 2 || len(ks[0].Where) != 1 || ks[0].Where[0] != "github.com: github.com/settings/keys" {
		t.Fatalf("keys: %+v", ks)
	}
	ks = keysToAdd(state, a, func(id string) bool { return id == "github" })
	if len(ks) != 1 || ks[0].Pub != "ssh-ed25519 BB ada@vm" || len(readKeys(state)) != 1 {
		t.Errorf("github working: %+v, file %+v", ks, readKeys(state))
	}
	if err := dropKey(state, "ssh-ed25519 BB ada@vm"); err != nil || len(readKeys(state)) != 0 {
		t.Errorf("dismissed: %v, %+v", err, readKeys(state))
	}
}

// Last run: kept for the home, a failed step with its output's tail.
func TestLastRun(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	res := &run.Result{Failed: []string{"docker"}, Errors: map[string]string{"docker": "exit status 100\nE: Unable to locate package\nE: apt failed"}}
	lines := []run.Line{{Status: "ok", Text: "Go"}, {Status: "fail", Text: cat.Item("docker").Label}}
	l := &lastRun{When: time.Date(2026, 11, 20, 14, 5, 0, 0, time.Local), Failed: res.Failed, Lines: failTails(cat, lines, res), Notes: []string{"a note"}}
	if err := l.save(state, "ada"); err != nil {
		t.Fatal(err)
	}
	got := loadLastRun(state, "ada", "/var/log/yardo.log", time.Date(2026, 11, 21, 9, 0, 0, 0, time.Local))
	if got == nil || got.OK || got.When != "yesterday at 14:05" || len(got.Lines) != 2 || strings.Join(got.Lines[1].Tail, "|") != "E: Unable to locate package|E: apt failed" ||
		got.Log != "/var/log/yardo.log" || got.Notes[0] != "a note" {
		t.Errorf("last run: %+v", got)
	}
	if loadLastRun(t.TempDir(), "ada", "", time.Now()) != nil {
		t.Error("a last run with none")
	}
}

func TestNewShellHint(t *testing.T) {
	for changed, want := range map[string]string{
		"":                  "",
		"dbclients tmux":    "",
		"mise neovim":       "exec bash -l",
		"shellcfg":          "exec bash -l",
		"zshbin mise zshrc": "exec zsh -l",
	} {
		if got := newShellHint(strings.Fields(changed)); !strings.Contains(got, want) || (want == "") != (got == "") {
			t.Errorf("%q: %q, want %q", changed, got, want)
		}
	}
}

// yardo status --json: one schema-1 report for scripts, and a snapshot per
// user in the state directory.
func TestStatusJSON(t *testing.T) {
	state := t.TempDir()
	me, _ := user.Current()
	if err := answers.Write(state, &answers.Answers{User: me.Username, Picks: []string{"dbclients"}, MiseExtra: []string{"starship"}}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if err := cli([]string{"--state", state, "status", "--json"}, &out, &errb); err != nil {
		t.Fatalf("status: %v\n%s", err, errb.String())
	}
	var r statusReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if r.Schema != 1 || len(r.Users) != 1 || r.Users[0].User != me.Username {
		t.Fatalf("report = %+v", r)
	}
	ids := map[string]string{}
	for _, it := range r.Users[0].Items {
		ids[it.ID] = it.State
	}
	if ids["dbclients"] == "" || ids["mise:starship"] == "" {
		t.Errorf("items = %v", ids)
	}
	if _, err := os.Stat(filepath.Join(state, "status", me.Username+".json")); err != nil {
		t.Errorf("no snapshot: %v", err)
	}
	// For people: a summary line, then the items.
	out.Reset()
	if err := cli([]string{"--state", state, "status"}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), me.Username+": ") || !strings.Contains(out.String(), "DB clients") {
		t.Errorf("status:\n%s", out.String())
	}
}

// yardo status without sudo prints the copy the last check left in
// ~/.cache/yardo, and how old it is.
func TestCachedStatus(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	if err := cachedStatus(nil, &bytes.Buffer{}, now); err == nil || !strings.Contains(err.Error(), "sudo yardo status") {
		t.Errorf("no copy yet: err = %v", err)
	}
	b := `{"schema": 1, "checked_at": "2026-10-28T10:00:00Z", "user": "ada", "counts": {"ok": 1, "down": 1},
	  "items": [{"id": "mcpjungle-install", "label": "MCPJungle gateway", "state": "down", "detail": "mcpjungle@ada isn't running"},
	            {"id": "go", "label": "Go", "state": "ok"}]}`
	if err := os.MkdirAll(filepath.Join(home, ".cache", "yardo"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, userStatusCache), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := cachedStatus(nil, &out, now); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ada: 1 ok · 1 down", "down      MCPJungle gateway: mcpjungle@ada isn't running", "Checked 2h ago;"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("lacks %q:\n%s", want, out.String())
		}
	}
}

// The home's Connection panel says Local settings' everyday setups from
// their How: what to type, then the key fact first; for the gateway's
// token the file it's in, never the token.
func TestConnectRows(t *testing.T) {
	addrs := []address{{"100.64.1.7", "tailscale0", "Tailscale", "vm.tail.ts.net"}}
	a := &answers.Answers{User: "ada", MCPListen: "vpn", MCPPort: 8081, DockerPorts: "vpn"}
	tok := laptopToken("ada", "client")
	how := func(ss []ui.Setup, id string) string {
		for _, s := range ss {
			if s.ID == id {
				return s.How
			}
		}
		return ""
	}
	ss := laptopSetups(a, addrs, []string{tok}, true, false, "vm")
	for id, want := range map[string]string{"ssh": "ssh vm  ·  ada@100.64.1.7 via Tailscale · Host vm", "docker": "docker context use vm  ·  over SSH, no port to open · -p ports: VPN only",
		"mcp-other": "http://100.64.1.7:8081/mcp  ·  token: sudo cat ~/.mcp/clients/client.token"} {
		if !strings.HasPrefix(how(ss, id), want) {
			t.Errorf("%s: %q, want %q…", id, how(ss, id), want)
		}
	}
	// All of it first; copying to your computer, once per computer, last.
	if ss[0].ID != "script" || ss[len(ss)-1].ID != "clipboard" || !ss[len(ss)-1].Once {
		t.Errorf("order: %s … %s", ss[0].ID, ss[len(ss)-1].ID)
	}
	for _, s := range ss {
		if strings.Contains(strings.Join(append([]string{s.How}, s.Say...), " "), "laptop") {
			t.Errorf("%s says laptop: %+v", s.ID, s)
		}
	}
	if h := how(laptopSetups(a, addrs, nil, true, false, "vm"), "mcp-other"); !strings.Contains(h, "token: sudo yardo --yes makes ~/.mcp/clients/client.token") {
		t.Errorf("no token yet: %q", h)
	}
	a.MCPListen = ""
	if h := how(laptopSetups(a, addrs, nil, true, false, "vm"), "mcp-other"); !strings.HasPrefix(h, "ssh -N -L 8081:127.0.0.1:8081 ") || !strings.Contains(h, "no token needed: the tunnel is the login") {
		t.Errorf("this machine only: %q", h)
	}
	var out strings.Builder
	a.MCPListen = "vpn"
	printConnect(&out, a, addrs, nil, "", []string{tok}, false)
	if !strings.Contains(out.String(), "sudo cat "+tok) || strings.Contains(out.String(), "next run") {
		t.Errorf("connect with a token:\n%s", out.String())
	}
}

// yardo connect: Docker over SSH always; the gateway with a token when it's
// reachable, else through an SSH tunnel. The first address is a VPN's.
func TestPrintConnect(t *testing.T) {
	addrs := []address{{"100.64.1.7", "tailscale0", "Tailscale", ""}, {"10.0.0.5", "eth0", "", ""}}
	var out bytes.Buffer
	printConnect(&out, &answers.Answers{User: "ada", MCPListen: "vpn", MCPPort: 8081, DockerPorts: "vpn"}, addrs, nil, "", nil, false)
	got := out.String()
	for _, want := range []string{`docker context create`, `"host=ssh://ada@100.64.1.7"`, "reachable from local and VPN", "docker context use makes it the default", "export DOCKER_CONTEXT=",
		"sudo cat /home/ada/.mcp/clients/client.token", "http://100.64.1.7:8081/mcp --header \"Authorization: Bearer <token>\"", "tailscale0 · Tailscale"} {
		if !strings.Contains(got, want) {
			t.Errorf("vpn: lacks %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "Ghostty, kitty") || !strings.Contains(got, "AllowClipboardAccess -bool true") {
		t.Errorf("clipboard, unknown terminal:\n%s", got)
	}
	out.Reset()
	printConnect(&out, &answers.Answers{User: "ada"}, addrs, nil, "iTerm2", nil, false)
	if got := out.String(); !strings.Contains(got, "defaults write com.googlecode.iterm2 AllowClipboardAccess -bool true") || strings.Contains(got, "Ghostty") {
		t.Errorf("clipboard, iTerm2:\n%s", got)
	}
	out.Reset()
	printConnect(&out, &answers.Answers{User: "ada"}, addrs, nil, "", nil, false)
	if got := out.String(); !strings.Contains(got, "ssh -N -L 8080:127.0.0.1:8080 ada@100.64.1.7") || strings.Contains(got, "Bearer") {
		t.Errorf("local:\n%s", got)
	}
}

// With Tailscale's name, everything uses it: the ssh block, Docker, the
// gateway; an untagged node's key expiry is said. No VPN: the local
// address, and why it's only for home.
func TestPrintConnectNames(t *testing.T) {
	host, _ := os.Hostname()
	short := strings.SplitN(host, ".", 2)[0]
	addrs := []address{{"100.64.1.7", "tailscale0", "Tailscale", "devbox.tail1234.ts.net"}, {"192.168.0.185", "eth0", "", ""}}
	exp := time.Date(2027, 4, 28, 0, 0, 0, 0, time.UTC)
	ts := &steps.TSStatus{BackendState: "Running"}
	ts.Self.KeyExpiry = &exp
	var out bytes.Buffer
	printConnect(&out, &answers.Answers{User: "ada", MCPListen: "vpn", MCPPort: 8081}, addrs, ts, "", nil, false)
	got := ui.Unmark(out.String())
	for _, want := range []string{"Use 100.64.1.7 at home and away", "Its name, devbox.tail1234.ts.net, works too", fmt.Sprintf("Host %s\n    HostName 100.64.1.7\n    User ada\n    HostKeyAlias %s", short, short),
		"ServerAliveInterval 15", `"host=ssh://ada@100.64.1.7"`, fmt.Sprintf("\"host=ssh://%s\"", short), "http://100.64.1.7:8081/mcp", "expires on 2027-04-28"} {
		if !strings.Contains(got, want) {
			t.Errorf("tailscale: lacks %q:\n%s", want, got)
		}
	}
	ts.Self.Tags = []string{"tag:devvm"}
	out.Reset()
	printConnect(&out, &answers.Answers{User: "ada"}, addrs, ts, "", nil, false)
	if strings.Contains(out.String(), "expires") {
		t.Error("tagged: expiry said")
	}
	out.Reset()
	printConnect(&out, &answers.Answers{User: "ada"}, addrs[1:], nil, "", nil, false)
	if got := out.String(); !strings.Contains(got, "works only on its own network") || strings.Contains(got, "HostKeyAlias") {
		t.Errorf("no vpn:\n%s", got)
	}
}

// A VPN client (this machine connected out) is no way in: it ranks after
// the local network and gets no ssh block; yardo's OpenVPN server does.
func TestConnectVPNKinds(t *testing.T) {
	out := []address{{"10.135.100.2", "tun0", "", ""}, {"192.168.0.171", "eth0", "", ""}, {"10.8.0.1", "tun1", "", ""}, {"100.64.1.7", "tailscale0", "", ""}}
	slices.SortStableFunc(out, func(a, b address) int { return a.rank() - b.rank() })
	if got := []string{out[0].ip, out[1].ip, out[2].ip, out[3].ip}; !slices.Equal(got, []string{"100.64.1.7", "10.8.0.1", "192.168.0.171", "10.135.100.2"}) {
		t.Errorf("order = %v", got)
	}
	name, _ := vpnOf("tun0", "10.135.100.2")
	client := []address{{"192.168.0.171", "eth0", "", ""}, {"10.135.100.2", "tun0", name, ""}}
	var b bytes.Buffer
	printConnect(&b, &answers.Answers{User: "ada"}, client, nil, "", nil, false)
	if got := b.String(); strings.Contains(got, "HostKeyAlias") || !strings.Contains(got, "tun0 · OpenVPN client (this machine's connection out)\n") {
		t.Errorf("client:\n%s", got)
	}
	name, _ = vpnOf("tun0", "10.8.0.1")
	b.Reset()
	printConnect(&b, &answers.Answers{User: "ada"}, []address{{"10.8.0.1", "tun0", name, ""}}, nil, "", nil, false)
	if got := b.String(); !strings.Contains(got, "keep OpenVPN (yardo's server) connected on your laptop") || !strings.Contains(got, "HostName 10.8.0.1") {
		t.Errorf("server:\n%s", got)
	}
}

// An item yardo applied before that is missing now has drifted.
func TestAppliedDrift(t *testing.T) {
	state := t.TempDir()
	now := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	if err := markApplied(state, "ada", []string{"tmuxcfg"}, now); err != nil {
		t.Fatal(err)
	}
	m := loadApplied(state, "ada")
	if m["tmuxcfg"] != "2026-10-28T12:00:00Z "+version || len(m) != 1 {
		t.Fatalf("applied = %v", m)
	}
	env := &steps.Env{User: "ada", Home: "/home/ada", Root: t.TempDir(), Exec: steps.OSExec{}}
	items := []*catalog.Item{
		{ID: "tmuxcfg", Tab: "shell", Label: "tmux config", Steps: []catalog.Step{{Type: "line", To: "~/.tmux.conf", Line: "set -g mouse on"}}},
		{ID: "vimcfg", Tab: "shell", Label: "vim config", Steps: []catalog.Step{{Type: "line", To: "~/.vimrc", Line: "set nu"}}},
	}
	us := userStatusOf(context.Background(), env, "ada", items, nil, m, false)
	got := map[string]string{}
	for _, it := range us.Items {
		got[it.ID] = it.State
	}
	if got["tmuxcfg"] != "drifted" || got["vimcfg"] != "missing" || us.Items[0].ID != "tmuxcfg" {
		t.Errorf("states = %v (order %v)", got, us.Items)
	}
	// Applied by another yardo version: outdated, not changed by hand. A
	// record from before versions were kept still reads as drifted.
	for applied, want := range map[string]string{"2026-10-28T12:00:00Z v0.0.1": "outdated", "2026-10-28T12:00:00Z": "drifted"} {
		us = userStatusOf(context.Background(), env, "ada", items[:1], nil, map[string]string{"tmuxcfg": applied}, false)
		if us.Items[0].State != want {
			t.Errorf("applied %q: state %s, want %s", applied, us.Items[0].State, want)
		}
	}
}

func TestHelp(t *testing.T) {
	for args, want := range map[string]bool{
		"--help": true, "-h": true, "help": true, "status --help": true, "--yes -h": true,
		"": false, "--yes": false, "forget --help": false, "--profile help": false, "-- -h": false,
	} {
		if got := wantsHelp(strings.Fields(args)); got != want {
			t.Errorf("wantsHelp(%q) = %v, want %v", args, got, want)
		}
	}
	for args, want := range map[string]string{
		"--help": "Commands:", "status -h": "Usage: sudo yardo status", "--yes export --help": "--name NAME",
		"version up -h": "Usage: yardo version", "--profile x.toml -h": "Commands:",
	} {
		var b bytes.Buffer
		printHelp(&b, strings.Fields(args))
		if !strings.Contains(b.String(), want) {
			t.Errorf("printHelp(%q) lacks %q:\n%s", args, want, b.String())
		}
	}
	var out, errb bytes.Buffer
	if err := cli([]string{"--help"}, &out, &errb); err != nil || !strings.Contains(out.String(), "Commands:") {
		t.Errorf("cli --help: err %v, out %q", err, out.String())
	}
}

func TestOSRelease(t *testing.T) {
	for body, want := range map[string][3]string{ // distro, codename, supported ("" ok)
		"ID=ubuntu\nID_LIKE=debian\nVERSION_CODENAME=noble\nUBUNTU_CODENAME=noble\n":               {"ubuntu", "noble", ""},
		"ID=debian\nVERSION_CODENAME=bookworm\n":                                                   {"debian", "bookworm", ""},
		"ID=linuxmint\nID_LIKE=\"ubuntu debian\"\nVERSION_CODENAME=wilma\nUBUNTU_CODENAME=noble\n": {"ubuntu", "noble", ""},
		"ID=fedora\nPRETTY_NAME=\"Fedora Linux 40\"\nVERSION_CODENAME=\"\"\n":                      {"", "noble", "Fedora Linux 40"},
	} {
		f := filepath.Join(t.TempDir(), "os-release")
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		r := readOSRelease(f)
		err := r.supported()
		if r.distro() != want[0] || r.codename() != want[1] || (want[2] == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want[2])) {
			t.Errorf("%q: distro %q codename %q err %v, want %v", body, r.distro(), r.codename(), err, want)
		}
	}
	if err := readOSRelease("/nonexistent").supported(); err == nil {
		t.Error("no os-release should be unsupported")
	}
}

// The editor off the user's shell's marked line, past whatever their rc
// files print.
func TestParseEditor(t *testing.T) {
	for out, want := range map[string]string{
		"p10k says hi\n\n" + editorMark + "\t/home/ada/.local/share/mise/shims/nvim\tnvim\n": "/home/ada/.local/share/mise/shims/nvim",
		"\n" + editorMark + "\t/usr/bin/code\tcode --wait\n":                                 "/usr/bin/code --wait",
		"\n" + editorMark + "\tmyfn\tmyfn\n":                                                 "",
		"nothing set\n":                                                                      "",
	} {
		if got := strings.Join(parseEditor(out, "/home/ada"), " "); got != want {
			t.Errorf("parseEditor(%q) = %q, want %q", out, got, want)
		}
	}
}

// The GitHub login gets the terminal when GitHub or commit signing is new
// in the run, or being fixed; not when another item (OpenVPN) is added.
func TestGHLogin(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	resolve := func(picks ...string) []*catalog.Item {
		items, err := plan.Resolve(cat, picks, false)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	had := planHas(resolve("github"))
	none := func(string) bool { return false }
	for name, c := range map[string]struct {
		items  []*catalog.Item
		before func(string) bool
		fix    []string
		want   bool
	}{
		"first run":          {resolve("github"), none, nil, true},
		"another item added": {resolve("github", "openvpn-client"), had, nil, false},
		"signing added":      {resolve("github", "gitsign"), had, nil, true},
		"github fixed":       {resolve("github"), had, []string{"github"}, true},
		"no github":          {resolve("openvpn-client"), none, nil, false},
	} {
		if got := ghLogin(c.items, c.before, c.fix); got != c.want {
			t.Errorf("%s: ghLogin = %v, want %v", name, got, c.want)
		}
	}
}

// After a run, the home says how it went: what was fixed, or what
// failed, naming Last run; never to quit to see the output.
func TestRanSays(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := ranSays(cat, []string{"docker"}, nil, nil); !strings.HasPrefix(got, "✓ Done: Docker") || strings.Contains(got, "q quits") {
		t.Errorf("fixed: %q", got)
	}
	if got := ranSays(cat, nil, nil, nil); got != "✓ Done" {
		t.Errorf("applied: %q", got)
	}
	if got := ranSays(cat, nil, nil, &runFailed{ids: []string{"docker"}}); got != fmt.Sprintf("✗ %s failed · Last run shows what happened", ui.Short(cat.Item("docker").Label)) {
		t.Errorf("failed: %q", got)
	}
	if got := ranSays(cat, nil, nil, errCancelled); got != "Cancelled: nothing changed." {
		t.Errorf("cancelled: %q", got)
	}
	if got := ranSays(cat, []string{"terraform"}, []string{"terraform", "mise:uv"}, nil); got != fmt.Sprintf("✓ Updated %s, uv", ui.Short(cat.Item("terraform").Label)) {
		t.Errorf("updated: %q", got)
	}
	if got := ranSays(cat, nil, []string{"terraform"}, &runFailed{ids: []string{"updates"}}); got != "✗ updates failed · Last run shows what happened" {
		t.Errorf("update failed: %q", got)
	}
}

// What needs an item: the picks whose plan has it, not the item itself.
func TestNeededBy(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := neededBy(cat, []string{"docker", "mcpjungle-install", "mcpjungle", "go"}, "docker")
	if strings.Join(got, " ") != "mcpjungle-install mcpjungle" {
		t.Errorf("docker: %v", got)
	}
	if got := neededBy(cat, []string{"docker", "go"}, "go"); len(got) != 0 {
		t.Errorf("go: %v", got)
	}
}

// --theme takes one of the looks.
func TestThemeFlag(t *testing.T) {
	var out, errb bytes.Buffer
	if err := cli([]string{"--theme", "neon", "--dry-run"}, &out, &errb); err == nil || !strings.Contains(err.Error(), "classic, bridge, covert or tactical") {
		t.Errorf("--theme neon: %v", err)
	}
}

// tsExec answers tailscale status with out, and netbird status with nb.
type tsExec struct{ out, nb string }

func (x tsExec) Run(_ context.Context, c steps.Cmd) ([]byte, error) {
	switch c.Name {
	case "tailscale":
		return []byte(x.out), nil
	case "netbird":
		return []byte(x.nb), nil
	}
	return nil, nil
}

// NetBird's address gets its FQDN, alone or beside Tailscale; connect
// says to use it at home and away.
func TestWithNamesNetbird(t *testing.T) {
	nb := `{"management":{"connected":true},"netbirdIp":"100.92.0.7/16","fqdn":"devbox.netbird.cloud"}`
	lan := []address{{"100.92.0.7", "wt0", "NetBird", ""}, {"192.168.0.105", "eth0", "", ""}}
	got, ts := withNames(context.Background(), tsExec{nb: nb}, slices.Clone(lan))
	if ts != nil || got[0].name != "devbox.netbird.cloud" || got[0].vpn != "NetBird" {
		t.Fatalf("netbird: %+v", got)
	}
	var b strings.Builder
	printConnect(&b, &answers.Answers{User: "ada"}, got, ts, "", nil, false)
	if v := b.String(); !strings.Contains(v, "Use 100.92.0.7 at home and away") || !strings.Contains(v, "Its name, devbox.netbird.cloud, works too") {
		t.Errorf("connect:\n%s", v)
	}
	up := `{"BackendState":"Running","Self":{"DNSName":"devbox.tail1234.ts.net.","TailscaleIPs":["100.64.1.7"]}}`
	both := append([]address{{"100.64.1.7", "tailscale0", "Tailscale", ""}}, lan...)
	got, ts = withNames(context.Background(), tsExec{up, nb}, both)
	if ts == nil || got[0].name != "devbox.tail1234.ts.net" || got[1].name != "devbox.netbird.cloud" {
		t.Errorf("both: %+v", got)
	}
	// Disconnected: no name; connect says why it has only the address.
	got, _ = withNames(context.Background(), tsExec{nb: `{"management":{"connected":false}}`}, slices.Clone(lan))
	b.Reset()
	printConnect(&b, &answers.Answers{User: "ada"}, got, nil, "", nil, false)
	if got[0].name != "" || !strings.Contains(b.String(), "NetBird gave no name") {
		t.Errorf("disconnected: %+v\n%s", got, b.String())
	}
}

// Tailscale's address comes first, with its name, even with no tailscale0
// (userspace networking, in an LXC container); down, the LAN's stays.
func TestWithNames(t *testing.T) {
	up := `{"BackendState":"Running","Self":{"DNSName":"devbox.tail1234.ts.net.","TailscaleIPs":["100.64.1.7","fd7a:115c:a1e0::7"]}}`
	lan := []address{{"192.168.0.105", "eth0", "", ""}}
	got, ts := withNames(context.Background(), tsExec{out: up}, slices.Clone(lan))
	if ts == nil || len(got) != 2 || got[0] != (address{"100.64.1.7", tsUserspace, "Tailscale", "devbox.tail1234.ts.net"}) {
		t.Errorf("userspace: %+v", got)
	}
	var b strings.Builder
	printConnect(&b, &answers.Answers{User: "ubuntu"}, got, ts, "", nil, false)
	if !strings.Contains(b.String(), `host=ssh://ubuntu@100.64.1.7"`) {
		t.Errorf("connect:\n%s", b.String())
	}
	got, _ = withNames(context.Background(), tsExec{out: up}, []address{{"192.168.0.105", "eth0", "", ""}, {"100.64.1.7", "tailscale0", "Tailscale", ""}})
	if len(got) != 2 || got[0].iface != "tailscale0" || got[0].name != "devbox.tail1234.ts.net" {
		t.Errorf("tailscale0: %+v", got)
	}
	got, ts = withNames(context.Background(), tsExec{out: `{"BackendState":"NeedsLogin"}`}, slices.Clone(lan))
	if ts != nil || len(got) != 1 || got[0].ip != "192.168.0.105" {
		t.Errorf("logged out: %+v", got)
	}
}
