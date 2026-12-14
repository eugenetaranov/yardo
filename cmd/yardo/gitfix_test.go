package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
)

func TestIdentityFiles(t *testing.T) {
	out := "user git\nhostname bitbucket.org\nidentityfile ~/.ssh/work\nidentityfile ~/.ssh/id_ed25519\nport 22\n"
	if got := identityFiles(out); strings.Join(got, " ") != "~/.ssh/work ~/.ssh/id_ed25519" {
		t.Errorf("got %v", got)
	}
}

// A refused key: the follow-up says the user's ~/.ssh/config decides and
// which key ssh offers, copies that key's public half and gives the page;
// Edit ~/.ssh/config opens it at the host's line, and once it signs in,
// the follow-up is done.
func TestGitFix(t *testing.T) {
	a := &answers.Answers{Picks: []string{"bitbucket"}, Bitbucket: answers.GitHost{Key: answers.IdentityKey("bitbucket")}}
	r, _ := gitTestRun(t, a, []string{fixCopy, fixTest, fixConfig}, nil)
	var out bytes.Buffer
	r.out, r.k.out, r.tty = &out, &out, true
	putKey(t, r.k.home, "config", "Host ssh.bitbucket.org\n  IdentityFile ~/.ssh/work\n")
	putKey(t, r.k.home, "work", "PRIVATE")
	putKey(t, r.k.home, "work.pub", "ssh-ed25519 AAAAwork ada@vm\n")
	old := sshConfigRun
	sshConfigRun = func(context.Context, string, ...string) string { return "identityfile ~/.ssh/work\n" }
	t.Cleanup(func() { sshConfigRun = old })
	edited := -1
	r.editFile = func(path string, line int) error {
		edited = line
		sshTestRun = func(context.Context, string, ...string) (string, int) {
			return "authenticated via ssh key.\n\nYou can use git to connect to Bitbucket. Shell access is disabled\nlogged in as ada.", 0
		}
		return nil
	}
	g, _ := r.find("bitbucket")
	if err := r.check(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	for _, want := range []string{"Your ~/.ssh/config sets ssh.bitbucket.org (line 1)", "ssh offers it ~/.ssh/work (yardo's is",
		"ssh-ed25519 AAAAwork ada@vm", "\x1b]52;c;", "Add it at https://bitbucket.org/account/settings/ssh-keys/"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q:\n%s", want, s)
		}
	}
	if edited != 1 || !r.asked {
		t.Errorf("edited at %d, asked %v", edited, r.asked)
	}
}

// Back ends it at once; without a terminal, nothing is asked.
func TestGitFixBack(t *testing.T) {
	a := &answers.Answers{Picks: []string{"github"}, GitHub: answers.GitHost{Key: answers.IdentityKey("github")}}
	r, _ := gitTestRun(t, a, []string{fixBack}, nil)
	r.tty = true
	old := sshConfigRun
	sshConfigRun = func(context.Context, string, ...string) string { return "" }
	t.Cleanup(func() { sshConfigRun = old })
	g, _ := r.find("github")
	if err := r.check(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	r, _ = gitTestRun(t, a, nil, nil)
	if err := r.check(context.Background(), g); err != nil || r.asked {
		t.Errorf("no terminal: %v, asked %v", err, r.asked)
	}
}
