package steps

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
)

// localExec runs commands here, as whoever runs the tests (AsUser too).
type localExec struct{}

func (localExec) Run(ctx context.Context, c Cmd) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Env = append(os.Environ(), c.Env...)
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	return cmd.CombinedOutput()
}

// Each account's name and email apply to repositories on its host, and
// only there; includes of accounts gone are taken out.
func TestGitIdentity(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	e := testEnv(t, nil)
	e.Exec = localExec{}
	e.Answers = &answers.Answers{Picks: []string{"github", "gitlab"},
		GitHub:    answers.GitHost{Name: "Ada", Email: "ada@home.example"},
		GitLab:    answers.GitHost{Host: "gitlab.work.example"},
		GitCustom: []answers.GitCustom{{Host: "git.example.com", Port: 2222, User: "forge", GitHost: answers.GitHost{Name: "Ada L", Email: "ada@work.example"}}}}
	put(t, e.Path("~/.gitconfig"), "[user]\n\tname = Ada Global\n\temail = ada@global.example\n[includeIf \"hasconfig:remote.*.url:git@old.example:**\"]\n\tpath = ~/.config/git/yardo-old.example\n")
	st := step(t, catalog.Step{Type: "go:git_identity"})
	if check(t, e, st) {
		t.Fatal("Check = true before Apply")
	}
	apply(t, e, st)
	if !check(t, e, st) {
		t.Fatal("Check = false after Apply")
	}
	cfg := read(t, e.Path("~/.gitconfig"))
	if strings.Contains(cfg, "old.example") || !strings.Contains(cfg, "ssh://forge@git.example.com:2222/**") || strings.Contains(cfg, "gitlab.work.example") {
		t.Errorf("config:\n%s", cfg)
	}
	home := e.Path("~")
	email := func(remote string) string {
		repo := t.TempDir()
		run := func(args ...string) string {
			c := exec.Command("git", args...)
			c.Dir, c.Env = repo, append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "GIT_CONFIG_NOSYSTEM=1")
			out, _ := c.Output()
			return strings.TrimSpace(string(out))
		}
		run("init", "-q")
		run("remote", "add", "origin", remote)
		return run("config", "user.email")
	}
	for remote, want := range map[string]string{
		"git@github.com:ada/app.git":                  "ada@home.example",
		"https://github.com/ada/app.git":              "ada@home.example",
		"ssh://forge@git.example.com:2222/team/x.git": "ada@work.example",
		"forge@git.example.com:team/x.git":            "ada@work.example",
		"forge@git.example.com:x.git":                 "ada@work.example",
		"git@github.com:ada/sub/app.git":              "ada@home.example",
		"git@gitlab.work.example:team/app.git":        "ada@global.example",
	} {
		if got := email(remote); got != want {
			t.Errorf("%s: email %q, want %q", remote, got, want)
		}
	}
	// GitHub's identity gone: its includes go.
	e.Answers.GitHub = answers.GitHost{}
	apply(t, e, st)
	if cfg := read(t, e.Path("~/.gitconfig")); strings.Contains(cfg, "github.com") || !strings.Contains(cfg, "git.example.com") {
		t.Errorf("after GitHub's went:\n%s", cfg)
	}
}
