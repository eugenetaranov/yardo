package steps

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

func init() {
	RegisterGo("git_identity", func(catalog.Step) Step { return gitIdentityStep{} })
}

// gitIdentityStep gives each git account with a commit name or email its
// own, for repositories whose remote is on its host: ~/.config/git/yardo-
// <account> ([user] name, email), included from the user's git config by
// includeIf "hasconfig:remote.*.url:<pattern>" for each shape of its
// remotes' URLs. Includes of yardo's files no account has any more go.
// git older than 2.36 doesn't know hasconfig: nothing is written.
type gitIdentityStep struct{}

// identityPrefix starts the path of each account's file, as included.
const identityPrefix = "~/.config/git/yardo-"

// gitAccount is a git account's hosts, SSH user and port, and identity.
type gitAccount struct {
	id          string
	hosts       []string
	user        string
	port        int
	name, email string
}

// gitAccounts are the accounts with a commit name or email.
func gitAccounts(e *Env) []gitAccount {
	a := e.Answers
	if a == nil {
		return nil
	}
	var out []gitAccount
	for _, p := range []struct {
		id    string
		hosts []string
	}{{"github", []string{"github.com"}}, {"gitlab", []string{a.GitLabHost()}}, {"bitbucket", []string{"bitbucket.org", "ssh.bitbucket.org"}}} {
		g := a.GitHostOf(p.id)
		if slices.Contains(a.Picks, p.id) && g.Name+g.Email != "" {
			out = append(out, gitAccount{id: p.id, hosts: p.hosts, user: "git", name: g.Name, email: g.Email})
		}
	}
	for _, c := range a.GitCustom {
		if c.Name+c.Email != "" {
			out = append(out, gitAccount{id: c.Host, hosts: []string{c.Host}, user: c.SSHUser(), port: c.Port, name: c.Name, email: c.Email})
		}
	}
	return out
}

// GitURLPatterns are the remote URL shapes of a host reached as user on
// port (0: 22), as includeIf hasconfig matches them.
func GitURLPatterns(host, user string, port int) []string {
	// scp-like (user@host:path): ** spans folders only after a slash.
	out := []string{user + "@" + host + ":*", user + "@" + host + ":*/**", "ssh://" + user + "@" + host + "/**"}
	if port != 0 && port != 22 {
		out = append(out, fmt.Sprintf("ssh://%s@%s:%d/**", user, host, port))
	}
	return append(out, "https://"+host+"/**")
}

func (g gitAccount) file() string { return identityPrefix + g.id }

func (g gitAccount) text() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# yardo: the commit name and email for repositories on %s (sudo yardo git edit %s).\n[user]\n", g.hosts[0], g.id)
	if g.name != "" {
		fmt.Fprintf(&b, "\tname = %s\n", quoteGit(g.name))
	}
	if g.email != "" {
		fmt.Fprintf(&b, "\temail = %s\n", quoteGit(g.email))
	}
	return []byte(b.String())
}

// quoteGit is v as a git config value.
func quoteGit(v string) string {
	if strings.ContainsAny(v, "\"\\#;") || strings.TrimSpace(v) != v {
		return strconv.Quote(v)
	}
	return v
}

// identityIncludes are the include keys and paths the accounts want.
func identityIncludes(accts []gitAccount) map[string]string {
	want := map[string]string{}
	for _, g := range accts {
		for _, h := range g.hosts {
			for _, p := range GitURLPatterns(h, g.user, g.port) {
				want["includeIf.hasconfig:remote.*.url:"+p+".path"] = g.file()
			}
		}
	}
	return want
}

// globalGitConfig is the user's git config file: ~/.gitconfig, or
// git's XDG one when only that is there.
func globalGitConfig(ctx context.Context, e *Env) string {
	if b, _ := sshRead(ctx, e, "~/.gitconfig"); b == nil {
		if x, _ := sshRead(ctx, e, "~/.config/git/config"); x != nil {
			return "~/.config/git/config"
		}
	}
	return "~/.gitconfig"
}

var includeLine = regexp.MustCompile(`(?i)^(includeif\..*\.path) (.*)$`)

// yardoIncludes are the includes of yardo's files in the user's config,
// key to path.
func yardoIncludes(ctx context.Context, e *Env, cfg string) map[string]string {
	out, _ := e.Exec.Run(ctx, Cmd{Name: "git", Args: []string{"config", "--file", e.Path(cfg), "--get-regexp", `^includeif\..*\.path$`}, AsUser: true})
	have := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if m := includeLine.FindStringSubmatch(l); m != nil && strings.HasPrefix(m[2], identityPrefix) {
			have[m[1]] = m[2]
		}
	}
	return have
}

// GitHasConfig reports whether git knows includeIf hasconfig (2.36).
func GitHasConfig(ctx context.Context, e *Env) bool {
	out, err := e.Exec.Run(ctx, Cmd{Name: "git", Args: []string{"--version"}})
	if err != nil {
		return false
	}
	m := regexp.MustCompile(`(\d+)\.(\d+)`).FindStringSubmatch(string(out))
	if m == nil {
		return false
	}
	maj, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return maj > 2 || maj == 2 && minor >= 36
}

func (gitIdentityStep) Plan(e *Env) []Action {
	var out []Action
	for _, g := range gitAccounts(e) {
		out = append(out, Action{"file", fmt.Sprintf("%s: commits on %s as %s <%s>", g.file(), g.hosts[0], g.name, g.email)})
	}
	return out
}

func (gitIdentityStep) Check(ctx context.Context, e *Env) (bool, error) {
	accts := gitAccounts(e)
	cfg := globalGitConfig(ctx, e)
	have := yardoIncludes(ctx, e, cfg)
	if len(accts) == 0 && len(have) == 0 {
		return true, nil
	}
	if !GitHasConfig(ctx, e) {
		return true, nil // said by Apply; nothing it can do
	}
	want := identityIncludes(accts)
	if len(want) != len(have) {
		return false, nil
	}
	for k, v := range want {
		if !slices.ContainsFunc(keysOf(have), func(h string) bool { return strings.EqualFold(h, k) && have[h] == v }) {
			return false, nil
		}
	}
	for _, g := range accts {
		if b, err := sshRead(ctx, e, g.file()); err != nil || !bytes.Equal(b, g.text()) {
			return false, err
		}
	}
	return true, nil
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (gitIdentityStep) Apply(ctx context.Context, e *Env) error {
	accts := gitAccounts(e)
	if len(accts) > 0 && !GitHasConfig(ctx, e) {
		e.note("Git: each account's commit name and email need git 2.36 or newer (git --version); commits use the global ones.")
		return nil
	}
	cfg := globalGitConfig(ctx, e)
	for _, g := range accts {
		if b, err := sshRead(ctx, e, g.file()); err != nil {
			return err
		} else if !bytes.Equal(b, g.text()) {
			if err := sshWriteMode(ctx, e, g.file(), g.text(), 0o644); err != nil {
				return err
			}
		}
	}
	want := identityIncludes(accts)
	for k := range yardoIncludes(ctx, e, cfg) {
		if _, ok := want[k]; ok {
			continue
		}
		if !slices.ContainsFunc(keysOf(want), func(w string) bool { return strings.EqualFold(w, k) }) {
			if _, err := e.run(ctx, Cmd{Name: "git", Args: []string{"config", "--file", e.Path(cfg), "--unset-all", k}, AsUser: true}); err != nil {
				return err
			}
		}
	}
	for k, v := range want {
		if _, err := e.run(ctx, Cmd{Name: "git", Args: []string{"config", "--file", e.Path(cfg), "--replace-all", k, v}, AsUser: true}); err != nil {
			return err
		}
	}
	// Files of accounts gone are left: nothing includes them.
	return nil
}
