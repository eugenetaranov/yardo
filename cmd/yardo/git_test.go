package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/creds"
)

func TestParseSSHTest(t *testing.T) {
	for _, c := range []struct {
		out       string
		code      int
		state, by string
	}{
		{"Hi ada! You've successfully authenticated, but GitHub does not provide shell access.\n", 1, "ok", "ada"},
		{"Welcome to GitLab, @ada!\n", 0, "ok", "ada"},
		{"authenticated via ssh key.\n\nYou can use git to connect to Bitbucket. Shell access is disabled\nlogged in as ada.\n", 0, "ok", "ada"},
		{"Hi there, ada! You've successfully authenticated with the key named laptop, but Gitea does not provide shell access.\n", 0, "ok", "ada"},
		{"git@github.com: Permission denied (publickey).\n", 255, "refused", ""},
		{"ssh: connect to host git.example.com port 2222: Connection refused\n", 255, "unreachable", ""},
		{"", 1, "ok", ""},
	} {
		got := parseSSHTest(c.out, c.code)
		if got.State != c.state || got.Who != c.by {
			t.Errorf("%q: %+v", c.out, got)
		}
	}
	if got := parseSSHTest("Warning: Permanently added 'x' (ED25519) to the list of known hosts.\nssh: Could not resolve hostname x\n", 255); got.Why != "ssh: Could not resolve hostname x" {
		t.Errorf("why = %q", got.Why)
	}
}

func TestGitAccountsList(t *testing.T) {
	a := &answers.Answers{Picks: []string{"github", "gitlab"},
		GitHub:      answers.GitHost{Key: answers.IdentityKey("github"), Name: "Ada", Email: "ada@home.example"},
		GitLab:      answers.GitHost{Key: answers.NoKey, Host: "gitlab.work.example"},
		Bitbucket:   answers.GitHost{Key: answers.IdentityKey("bitbucket")}, // not picked
		GitCustom:   []answers.GitCustom{{Host: "git.example.com", Port: 2222, User: "forge", GitHost: answers.GitHost{Key: answers.IdentityKey("git.example.com")}}},
		GitKeyHosts: []string{"code.example.com:2200"}}
	gs := gitAccounts(a)
	var got []string
	for _, g := range gs {
		got = append(got, fmt.Sprintf("%s %s %s %s@%d %s", g.kind, g.id, g.key, g.sshUser, g.port, g.email))
	}
	want := []string{
		"provider github ~/.ssh/identities/github git@0 ada@home.example",
		"provider gitlab  git@0 ",
		"custom git.example.com ~/.ssh/identities/git.example.com forge@2222 ",
		"shared code.example.com:2200 ~/.ssh/yardo_git_key git@2200 ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if gs[1].host != "gitlab.work.example" || keyPage(gs[1]) != "https://gitlab.work.example/-/user_settings/ssh_keys" {
		t.Errorf("gitlab: %s %s", gs[1].host, keyPage(gs[1]))
	}
	// Machines set up earlier: a mode, no key chosen.
	if k := providerKey("github", answers.GitHost{Mode: "sent"}); k != "~/.ssh/yardo_git_key" {
		t.Errorf("sent: %s", k)
	}
}

// gitTestRun is a session over a's answers with scripted picks and lines,
// applying nothing (what it would apply goes to applied).
func gitTestRun(t *testing.T, a *answers.Answers, picks, lines []string) (*gitRun, *[]string) {
	t.Helper()
	root := t.TempDir()
	st := &answers.Store{State: root + "/state", IsSystem: func(string) bool { return false },
		Account: func(n string) (answers.Account, error) {
			return answers.Account{Home: root + "/" + n, UID: os.Getuid(), GID: os.Getgid()}, os.MkdirAll(root+"/"+n, 0o755)
		}}
	a.User = "ada"
	k, _ := keyAsker(t, a, picks)
	k.text = func(title, desc string) (string, error) {
		if len(lines) == 0 {
			t.Fatalf("asked %q, no line left", title)
		}
		l := lines[0]
		lines = lines[1:]
		return l, nil
	}
	var applied []string
	r := &gitRun{o: &options{state: root + "/state"}, st: st, a: a, k: k, out: io.Discard,
		applied: func(sec *creds.Secrets, item string) error {
			applied = append(applied, item)
			return nil
		}}
	old := sshTestRun
	sshTestRun = func(context.Context, string, ...string) (string, int) {
		return "git@x: Permission denied (publickey).", 255
	}
	t.Cleanup(func() { sshTestRun = old })
	return r, &applied
}

func TestGitAdd(t *testing.T) {
	a := &answers.Answers{Git: answers.Git{Name: "Ada", Email: "ada@home.example"}, Picks: []string{"github"},
		GitHub: answers.GitHost{Key: answers.IdentityKey("github"), Name: "Ada", Email: "ada@gh.example"}}
	// Bitbucket, a new key, GitHub's name and email.
	r, applied := gitTestRun(t, a, []string{"Bitbucket", keyMake, "Same as GitHub (Ada <ada@gh.example>)"}, nil)
	if err := r.addAccount(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(a.Picks, "bitbucket") || a.Bitbucket.Key != answers.IdentityKey("bitbucket") || a.Bitbucket.Email != "ada@gh.example" {
		t.Errorf("bitbucket: %v %+v", a.Picks, a.Bitbucket)
	}
	if !slices.Equal(*applied, []string{"bitbucket"}) {
		t.Errorf("applied %v", *applied)
	}
	if tt := r.o.gitTests("ada")["bitbucket"]; tt.State != "refused" {
		t.Errorf("test: %+v", tt)
	}
	// A custom host: its address, no key here, typed name and email.
	r, applied = gitTestRun(t, a, []string{"Custom: a git host of yours", keyNone, "Type a name and email"},
		[]string{"Git.Example.com", "2222", "forge", "Ada L", "ada@work.example"})
	if err := r.addAccount(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := a.CustomOf("git.example.com")
	if c == nil || c.Port != 2222 || c.User != "forge" || c.Key != answers.NoKey || c.Email != "ada@work.example" || !slices.Contains(a.Picks, "gitkey") {
		t.Errorf("custom: %+v %v", c, a.Picks)
	}
	if !slices.Equal(*applied, []string{""}) {
		t.Errorf("applied %v", *applied)
	}
	// Taken: nothing asked past the provider.
	r, applied = gitTestRun(t, a, []string{"GitHub"}, nil)
	if err := r.addAccount(context.Background()); err != nil || len(*applied) > 0 {
		t.Errorf("taken: %v %v", err, *applied)
	}
	// A provider's host isn't a custom one.
	r, _ = gitTestRun(t, a, []string{"Custom: a git host of yours", keyNone, "The global ones (Ada <ada@home.example>)"},
		[]string{"github.com", "other.example.com", "", ""})
	if err := r.addAccount(context.Background()); err != nil || a.CustomOf("other.example.com") == nil {
		t.Errorf("after a provider's host: %v", err)
	}
}

func TestGitDelete(t *testing.T) {
	a := &answers.Answers{Picks: []string{"github", "bitbucket", "gitkey"}, Hand: []string{"bitbucket"},
		Bitbucket: answers.GitHost{Key: answers.IdentityKey("bitbucket"), Name: "Ada"},
		GitCustom: []answers.GitCustom{{Host: "git.example.com"}}}
	r, applied := gitTestRun(t, a, nil, nil)
	g, _ := r.find("bitbucket")
	if err := r.deleteAccount(context.Background(), g, true); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(a.Picks, "bitbucket") || slices.Contains(a.Hand, "bitbucket") || a.Bitbucket != (answers.GitHost{}) {
		t.Errorf("bitbucket: %v %v %+v", a.Picks, a.Hand, a.Bitbucket)
	}
	g, _ = r.find("git.example.com")
	if err := r.deleteAccount(context.Background(), g, true); err != nil || len(a.GitCustom) != 0 || slices.Contains(a.Picks, "gitkey") {
		t.Errorf("custom: %v %v %v", err, a.GitCustom, a.Picks)
	}
	if len(*applied) != 2 {
		t.Errorf("applied %v", *applied)
	}
	// Asked first: no, nothing changes.
	r, _ = gitTestRun(t, a, []string{"No"}, nil)
	g, _ = r.find("github")
	if err := r.deleteAccount(context.Background(), g, false); err != nil || !slices.Contains(a.Picks, "github") {
		t.Errorf("declined: %v %v", err, a.Picks)
	}
}

// A host the user's own ~/.ssh/config sets: the row says so.
func TestGitRowUserConfig(t *testing.T) {
	a := &answers.Answers{Picks: []string{"github", "bitbucket"}}
	k, _ := keyAsker(t, a, nil)
	putKey(t, k.home, "config", "Host ssh.bitbucket.org\n  IdentityFile ~/.ssh/work\n")
	gs := gitAccounts(a)
	if r := gitRow(k, gs[1], gitTest{}, false); !strings.Contains(r, "your ~/.ssh/config sets ssh.bitbucket.org (line 1)") {
		t.Errorf("bitbucket: %s", r)
	}
	if r := gitRow(k, gs[0], gitTest{}, false); strings.Contains(r, "config sets") {
		t.Errorf("github: %s", r)
	}
}

// lastSaid keeps the last line with something on it, colours stripped,
// and passes everything through.
func TestLastSaid(t *testing.T) {
	var out bytes.Buffer
	l := &lastSaid{w: &out}
	fmt.Fprint(l, "Testing github.com…\n")
	fmt.Fprint(l, "\x1b[32m✓ github.com: signed in as devbox\x1b[0m\n\n")
	if l.last != "✓ github.com: signed in as devbox" {
		t.Errorf("last %q", l.last)
	}
	if !strings.Contains(out.String(), "Testing github.com…") {
		t.Errorf("passed through %q", out.String())
	}
}
