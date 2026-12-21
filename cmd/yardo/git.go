package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/creds"
	"github.com/eugenetaranov/yardo/internal/run"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// The Git tab and sudo yardo git: the git accounts (GitHub, GitLab,
// Bitbucket, the user's own hosts), their SSH keys, a test of each, and
// the commit name and email each uses. They live in the answers; a change
// is applied at once by the SSH-for-git steps (and a provider's item when
// it's new).

// gitAcct is a git account as listed.
type gitAcct struct {
	// id is the provider (github, gitlab, bitbucket) or the host (a
	// custom one, or one given the shared key with yardo gitkey).
	id, label, host string
	// kind is provider, custom or shared.
	kind string
	// key is its key's path ("" none here: a forwarded agent).
	key         string
	sshUser     string
	port        int
	name, email string
}

const (
	gitProvider = "provider"
	gitCustom   = "custom"
	gitShared   = "shared"
)

// gitAccounts are a's git accounts: the providers picked, the custom
// hosts, then the hosts given the shared key.
func gitAccounts(a *answers.Answers) []gitAcct {
	var out []gitAcct
	for _, id := range answers.GitProviders {
		if !slices.Contains(a.Picks, id) {
			continue
		}
		g := a.GitHostOf(id)
		host := map[string]string{"github": "github.com", "gitlab": a.GitLabHost(), "bitbucket": "bitbucket.org"}[id]
		out = append(out, gitAcct{id: id, label: gitHostNames[id], host: host, kind: gitProvider, key: providerKey(id, *g),
			sshUser: "git", name: g.Name, email: g.Email})
	}
	for _, c := range a.GitCustom {
		key := c.Key
		if key == answers.NoKey {
			key = ""
		}
		out = append(out, gitAcct{id: c.Host, label: c.Host, host: c.Host, kind: gitCustom, key: key, sshUser: c.SSHUser(), port: c.Port, name: c.Name, email: c.Email})
	}
	for _, h := range a.GitKeyHosts {
		host, port := splitPort(h)
		out = append(out, gitAcct{id: h, label: host, host: host, kind: gitShared, key: steps.GitKeyPath, sshUser: "git", port: port})
	}
	return out
}

// providerKey is the key a provider uses, by its mode when none was
// chosen (machines set up by an earlier yardo).
func providerKey(id string, g answers.GitHost) string {
	switch {
	case g.Key == answers.NoKey:
		return ""
	case g.Key != "":
		return g.Key
	case g.Mode == "sent":
		return steps.GitKeyPath
	case g.Mode == "key":
		return "~/.ssh/" + id
	case g.Mode == "agent", g.Mode == "token":
		return ""
	}
	return "~/.ssh/id_ed25519"
}

func splitPort(h string) (string, int) {
	host, p, ok := strings.Cut(h, ":")
	if !ok {
		return h, 0
	}
	n, _ := strconv.Atoi(p)
	return host, n
}

// keyPage is where a provider's keys are added; for others, what to do.
func keyPage(g gitAcct) string {
	switch g.id {
	case "github":
		return "https://github.com/settings/ssh/new"
	case "gitlab":
		return "https://" + g.host + "/-/user_settings/ssh_keys"
	case "bitbucket":
		return "https://bitbucket.org/account/settings/ssh-keys/"
	}
	return "add it as a deploy key, or on your account at " + g.host
}

// --- tests -------------------------------------------------------------------

// gitTest is an account's last test.
type gitTest struct {
	State string    `json:"state"` // ok, refused or unreachable
	Who   string    `json:"who,omitempty"`
	Why   string    `json:"why,omitempty"`
	At    time.Time `json:"at"`
}

var (
	sshWho = []*regexp.Regexp{
		regexp.MustCompile(`Hi ([^!\s]+)! You've successfully authenticated`), // GitHub
		regexp.MustCompile(`Welcome to GitLab, @([^!\s]+)!`),
		regexp.MustCompile(`logged in as ([^\s.]+)`), // Bitbucket
		regexp.MustCompile(`Hi there, ([^!\s]+)!`),   // Gitea, Forgejo
	}
)

// parseSSHTest reads ssh -T's output and exit status: signed in (as whom,
// when the host says), refused, or not reached (why).
func parseSSHTest(out string, code int) gitTest {
	for _, re := range sshWho {
		if m := re.FindStringSubmatch(out); m != nil {
			return gitTest{State: "ok", Who: m[1]}
		}
	}
	if code == 255 {
		if strings.Contains(out, "Permission denied") {
			return gitTest{State: "refused"}
		}
		why := "ssh failed"
		for _, l := range strings.Split(out, "\n") {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "Warning: Permanently added") {
				why = l
				break
			}
		}
		return gitTest{State: "unreachable", Why: why}
	}
	return gitTest{State: "ok"}
}

// sshTestRun runs ssh -T as user (tests replace it): output and status.
var sshTestRun = func(ctx context.Context, user string, args ...string) (string, int) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	c := steps.UserCommand(ctx, user, append([]string{"ssh"}, args...)...)
	out, err := c.CombinedOutput()
	code := 0
	if e := (*exec.ExitError)(nil); errors.As(err, &e) {
		code = e.ExitCode()
	} else if err != nil {
		return err.Error(), 255
	}
	return string(out), code
}

// testGit tests g as user: ssh -T to its host, as its SSH settings say.
func testGit(ctx context.Context, user string, g gitAcct) gitTest {
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10"}
	if g.port != 0 && g.port != 22 {
		args = append(args, "-p", strconv.Itoa(g.port))
	}
	out, code := sshTestRun(ctx, user, append(args, g.sshUser+"@"+g.host)...)
	t := parseSSHTest(out, code)
	t.At = time.Now()
	return t
}

func (o *options) gitTestsFile(user string) string {
	return filepath.Join(o.state, "git-tests", user+".json")
}

func (o *options) gitTests(user string) map[string]gitTest {
	m := map[string]gitTest{}
	if b, err := os.ReadFile(o.gitTestsFile(user)); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (o *options) saveGitTest(user, id string, t gitTest) {
	m := o.gitTests(user)
	m[id] = t
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	p := o.gitTestsFile(user)
	if os.MkdirAll(filepath.Dir(p), 0o700) == nil && os.WriteFile(p+".tmp", b, 0o600) == nil {
		_ = os.Rename(p+".tmp", p)
	}
}

// testSays is a test in words.
func testSays(t gitTest, ok bool) string {
	switch {
	case !ok:
		return "not checked"
	case t.State == "ok" && t.Who != "":
		return "✓ signs in as " + t.Who
	case t.State == "ok":
		return "✓ signs in"
	case t.State == "refused":
		return "✗ key refused"
	}
	return "✗ couldn't reach it: " + t.Why
}

// --- the list ----------------------------------------------------------------

// gitRow is g in a line: its host, key, identity and last test.
func gitRow(k *asker, g gitAcct, t gitTest, tested bool) string {
	key := "no key here (a forwarded agent)"
	if g.key != "" {
		key = g.key + "  " + shortKeyInfo(k.expand(g.key))
	}
	who := "commits as the global name and email"
	if g.name+g.email != "" {
		who = "commits as " + strings.TrimSpace(fmt.Sprintf("%s <%s>", g.name, g.email))
	}
	label := g.label
	if g.kind == gitShared {
		label += " (shared key)"
	}
	if cfg, err := os.ReadFile(k.expand("~/.ssh/config")); err == nil {
		if n, l := steps.UserSetsHost(cfg, g.id, g.host); n != "" {
			key = fmt.Sprintf("your ~/.ssh/config sets %s (line %d): yardo leaves it to you", n, l)
		}
	}
	// The test first: what's cut off on a narrow screen is the details.
	return fmt.Sprintf("%-14s  %-18s  %s  ·  %s  ·  %s", label, testSays(t, tested), g.host, who, key)
}

// shortKeyInfo is a key's type and fingerprint (ssh-keygen -l).
func shortKeyInfo(p string) string {
	f := strings.Fields(keyInfo(p))
	if len(f) < 2 || !strings.HasPrefix(f[1], "SHA256:") {
		return "(can't read it)"
	}
	return strings.Trim(f[len(f)-1], "()") + " " + f[1]
}

// gitRun is one session of the Git tab or sudo yardo git.
type gitRun struct {
	o   *options
	cat *catalog.Catalog
	st  *answers.Store
	a   *answers.Answers
	k   *asker
	out io.Writer
	tty bool
	// applied stands in for applying (tests): the secrets and new item;
	// editFile for editing a file at a line.
	applied  func(sec *creds.Secrets, newItem string) error
	editFile func(path string, line int) error
	// asked: a test's follow-up asked what to do (nothing left to read).
	asked bool
}

func (o *options) gitSession(cat *catalog.Catalog, st *answers.Store, out io.Writer) (*gitRun, error) {
	u, err := o.userFor(st)
	if err != nil {
		return nil, err
	}
	a, _, err := st.Load(u)
	if err != nil {
		return nil, err
	}
	a.User = u
	return &gitRun{o: o, cat: cat, st: st, a: a, k: &asker{a: a, out: out}, out: out,
		tty: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))}, nil
}

func (r *gitRun) find(id string) (gitAcct, bool) {
	for _, g := range gitAccounts(r.a) {
		if g.id == id || strings.EqualFold(g.label, id) {
			return g, true
		}
	}
	return gitAcct{}, false
}

// account is the one named, else one picked from a list.
func (r *gitRun) account(args []string, what string) (gitAcct, error) {
	if len(args) > 0 {
		g, ok := r.find(args[0])
		if !ok {
			return gitAcct{}, fmt.Errorf("no git account %s (sudo yardo git lists them)", args[0])
		}
		return g, nil
	}
	gs := gitAccounts(r.a)
	if len(gs) == 0 {
		return gitAcct{}, errors.New("no git accounts: sudo yardo git add")
	}
	if !r.tty {
		return gitAcct{}, fmt.Errorf("which account to %s? name it (sudo yardo git lists them)", what)
	}
	var opts []string
	for _, g := range gs {
		opts = append(opts, g.label+"  ·  "+g.host)
	}
	ch, err := r.k.pick("Which account to "+what+"?", opts)
	if err != nil {
		return gitAcct{}, err
	}
	return gs[slices.Index(opts, ch)], nil
}

// pick is one of opts, from a list typing filters.
func (k *asker) pick(title string, opts []string) (string, error) {
	if k.choose != nil {
		return k.choose(title, opts, "")
	}
	return ui.ChooseTyped(title, "type to narrow, up and down, enter", opts)
}

// ask is a line typed, starting from def.
func (k *asker) line(title, desc, def string) (string, error) {
	if k.text != nil {
		v, err := k.text(title, desc)
		if v == "" {
			v = def
		}
		return v, err
	}
	v, err := ui.Input(title, desc, def)
	return strings.TrimSpace(v), err
}

// --- apply -------------------------------------------------------------------

// apply saves the answers and applies them: a new provider's item, the
// SSH settings and keys, and the commit identities. sec carries a key
// pasted or to replace.
func (r *gitRun) apply(ctx context.Context, sec *creds.Secrets, newItem string) error {
	if err := r.st.Save(r.a); err != nil {
		return err
	}
	if r.applied != nil {
		return r.applied(sec, newItem)
	}
	env, err := r.o.env(r.a, sec, io.Discard)
	if err != nil {
		return err
	}
	env.Note = func(text string) { fmt.Fprintln(r.out, "  "+text) }
	env.Key = func(steps.NewKey) {} // shown after, with where to add it
	var items []*catalog.Item
	for _, id := range []string{"gitkey", newItem} {
		if it := r.cat.Item(id); it != nil && id != "" {
			items = append(items, it)
		}
	}
	res := (&run.Runner{Env: env, Progress: run.Plain{W: io.Discard}}).Run(ctx, items, nil)
	for id, e := range res.Errors {
		return fmt.Errorf("%s: %s", id, e)
	}
	return nil
}

// showKey shows g's public key and where to add it.
func (r *gitRun) showKey(g gitAcct) {
	if g.key == "" {
		return
	}
	pub, err := os.ReadFile(r.k.expand(g.key) + ".pub")
	if err != nil {
		return
	}
	fmt.Fprintf(r.out, "\n%s's public key (%s.pub):\n\n%s\n\n", g.label, g.key, strings.TrimSpace(string(pub)))
	if p := keyPage(g); strings.HasPrefix(p, "https://") {
		fmt.Fprintf(r.out, "Add it at %s\n", p)
	} else {
		fmt.Fprintf(r.out, "To use it: %s.\n", p)
	}
}

// test tests g and says how it went.
func (r *gitRun) test(ctx context.Context, g gitAcct) gitTest {
	fmt.Fprintf(r.out, "Testing %s (ssh -T %s@%s)…\n", g.label, g.sshUser, g.host)
	t := testGit(ctx, r.a.User, g)
	r.o.saveGitTest(r.a.User, g.id, t)
	fmt.Fprintln(r.out, testSays(t, true))
	if t.State == "refused" && g.key != "" && !r.tty {
		fmt.Fprintf(r.out, "The host doesn't know this key yet. %s\n", strings.TrimSpace("Add it, then test again ("+keyPage(g)+")."))
	}
	return t
}

// --- the actions -------------------------------------------------------------

// addAccount asks for a new account, applies it, shows its key and tests it.
func (r *gitRun) addAccount(ctx context.Context) error {
	const custom = "Custom: a git host of yours"
	var opts []string
	for _, id := range answers.GitProviders {
		opts = append(opts, gitHostNames[id])
	}
	ch, err := r.k.chooseOne("Which git host?", append(opts, custom), "")
	if err != nil {
		return err
	}
	sec := creds.New()
	c := &choices{secrets: sec}
	newItem := ""
	var id string
	if ch == custom {
		cu, err := r.askCustom(answers.GitCustom{})
		if err != nil {
			return err
		}
		if r.a.CustomOf(cu.Host) != nil {
			fmt.Fprintf(r.out, "%s is set up already: edit it instead (sudo yardo git edit %s).\n", cu.Host, cu.Host)
			return nil
		}
		cu.Key = answers.IdentityKey(cu.Host)
		r.a.GitCustom = append(r.a.GitCustom, cu)
		r.a.Picks = answers.Merge(r.a.Picks, []string{"gitkey"})
		id = cu.Host
	} else {
		id = answers.GitProviders[slices.Index(opts, ch)]
		if slices.Contains(r.a.Picks, id) {
			fmt.Fprintf(r.out, "%s is set up already: edit it, or replace its key (sudo yardo git edit|key %s).\n", ch, id)
			return nil
		}
		if id == "gitlab" {
			h, err := r.k.line("GitLab's host", "gitlab.com, or yours (gitlab.example.com)", r.a.GitLabHost())
			if err != nil {
				return err
			}
			if h == "gitlab.com" {
				h = ""
			}
			r.a.GitLab.Host = h
		}
		r.a.Picks = answers.Merge(r.a.Picks, []string{id})
		newItem = id
	}
	if err := r.k.askGitKey(c, id); err != nil {
		return err
	}
	if err := r.askIdentity(id); err != nil {
		return err
	}
	if err := r.apply(ctx, sec, newItem); err != nil {
		return err
	}
	g, _ := r.find(id)
	fmt.Fprintf(r.out, "✓ %s added.\n", g.label)
	r.showKey(g)
	return r.check(ctx, g)
}

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// askCustom asks for a custom host's address, from cu.
func (r *gitRun) askCustom(cu answers.GitCustom) (answers.GitCustom, error) {
	for {
		h, err := r.k.line("Its host", "git.example.com", cu.Host)
		if err != nil {
			return cu, err
		}
		h = strings.ToLower(h)
		switch {
		case !hostName.MatchString(h):
			fmt.Fprintf(r.out, "%q isn't a host name.\n", h)
			continue
		case r.a.ProviderOf(h) != "":
			fmt.Fprintf(r.out, "%s is %s's: add %s instead.\n", h, gitHostNames[r.a.ProviderOf(h)], gitHostNames[r.a.ProviderOf(h)])
			continue
		}
		cu.Host = h
		break
	}
	port := "22"
	if cu.Port != 0 {
		port = strconv.Itoa(cu.Port)
	}
	for {
		p, err := r.k.line("Its SSH port", "22 unless it says otherwise", port)
		if err != nil {
			return cu, err
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			fmt.Fprintf(r.out, "%q isn't a port.\n", p)
			continue
		}
		cu.Port = n
		if n == 22 {
			cu.Port = 0
		}
		break
	}
	u, err := r.k.line("Its SSH user", "git, unless it says otherwise", cu.SSHUser())
	if err != nil {
		return cu, err
	}
	if u == "git" {
		u = ""
	}
	cu.User = u
	return cu, nil
}

// askIdentity asks for id's commit name and email: another account's,
// the global ones, or typed.
func (r *gitRun) askIdentity(id string) error {
	g := r.a.GitHostOf(id)
	const typed, global = "Type a name and email", "The global ones"
	globalSays := global
	if r.a.Git.Name+r.a.Git.Email != "" {
		globalSays = fmt.Sprintf("%s (%s <%s>)", global, r.a.Git.Name, r.a.Git.Email)
	}
	type pair struct{ name, email string }
	var opts []string
	from := map[string]pair{}
	for _, o := range gitAccounts(r.a) {
		if o.id == id || o.name+o.email == "" {
			continue
		}
		l := fmt.Sprintf("Same as %s (%s <%s>)", o.label, o.name, o.email)
		if !slices.ContainsFunc(opts, func(s string) bool { p := from[s]; return p.name == o.name && p.email == o.email }) {
			opts = append(opts, l)
			from[l] = pair{o.name, o.email}
		}
	}
	opts = append(opts, typed, globalSays)
	sel := globalSays
	if g.Name+g.Email != "" {
		sel = typed
	}
	ch, err := r.k.chooseOne(fmt.Sprintf("The name and email of commits on %s", r.hostOf(id)), opts, sel)
	if err != nil {
		return err
	}
	switch ch {
	case globalSays:
		g.Name, g.Email = "", ""
	case typed:
		if g.Name, err = r.k.line("Commit name", "as it shows on commits", cmpOr(g.Name, r.a.Git.Name)); err != nil {
			return err
		}
		if g.Email, err = r.k.line("Commit email", "the one this host knows you by", cmpOr(g.Email, r.a.Git.Email)); err != nil {
			return err
		}
	default:
		p := from[ch]
		g.Name, g.Email = p.name, p.email
	}
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (r *gitRun) hostOf(id string) string {
	if g, ok := r.find(id); ok {
		return g.host
	}
	if c := r.a.CustomOf(id); c != nil {
		return c.Host
	}
	return map[string]string{"github": "github.com", "gitlab": r.a.GitLabHost(), "bitbucket": "bitbucket.org"}[id]
}

// editAccount changes g's identity, and GitLab's host or a custom one's
// address.
func (r *gitRun) editAccount(ctx context.Context, g gitAcct) error {
	switch g.kind {
	case gitShared:
		return fmt.Errorf("%s uses the key sent with yardo gitkey: add it as Custom to give it its own (sudo yardo git add)", g.host)
	case gitCustom:
		cu := r.a.CustomOf(g.id)
		next, err := r.askCustom(*cu)
		if err != nil {
			return err
		}
		if next.Host != cu.Host && r.a.CustomOf(next.Host) != nil {
			return fmt.Errorf("%s is set up already", next.Host)
		}
		*cu = next
		g.id = cu.Host
	default:
		if g.id == "gitlab" {
			h, err := r.k.line("GitLab's host", "gitlab.com, or yours", r.a.GitLabHost())
			if err != nil {
				return err
			}
			if h == "gitlab.com" {
				h = ""
			}
			r.a.GitLab.Host = h
		}
	}
	if err := r.askIdentity(g.id); err != nil {
		return err
	}
	if err := r.apply(ctx, nil, ""); err != nil {
		return err
	}
	g, _ = r.find(g.id)
	fmt.Fprintf(r.out, "✓ %s saved.\n", g.label)
	return r.check(ctx, g)
}

// replaceKey asks for g's key again; a key yardo made is moved aside.
func (r *gitRun) replaceKey(ctx context.Context, g gitAcct) error {
	if g.kind == gitShared {
		return fmt.Errorf("%s uses the key sent with yardo gitkey: add it as Custom to give it its own (sudo yardo git add)", g.host)
	}
	sec := creds.New()
	if err := r.k.askGitKey(&choices{secrets: sec}, g.id); err != nil {
		return err
	}
	if err := r.apply(ctx, sec, ""); err != nil {
		return err
	}
	g, _ = r.find(g.id)
	fmt.Fprintf(r.out, "✓ %s's key: %s\n", g.label, cmpOr(g.key, "none here (a forwarded agent)"))
	r.showKey(g)
	return r.check(ctx, g)
}

// deleteAccount takes g away: its SSH settings and identity; its key only
// when asked, moved aside.
func (r *gitRun) deleteAccount(ctx context.Context, g gitAcct, yes bool) error {
	if !yes {
		if !r.tty && r.k.choose == nil {
			return fmt.Errorf("deleting %s needs --yes without a terminal", g.label)
		}
		ok, err := r.k.confirm(fmt.Sprintf("Delete %s (%s)?", g.label, g.host), "Its SSH settings and commit name and email go; its key stays unless you say so next.")
		if err != nil || !ok {
			return err
		}
	}
	dropKey := false
	if g.key != "" && strings.HasPrefix(g.key, "~/.ssh/identities/") && !yes {
		var err error
		if dropKey, err = r.k.confirm("Also put its key away?", fmt.Sprintf("%s is moved aside (renamed), not deleted.", g.key)); err != nil {
			return err
		}
	}
	switch g.kind {
	case gitProvider:
		r.a.Picks = slices.DeleteFunc(r.a.Picks, func(p string) bool { return p == g.id })
		r.a.Hand = slices.DeleteFunc(r.a.Hand, func(p string) bool { return p == g.id })
		*r.a.GitHostOf(g.id) = answers.GitHost{}
	case gitCustom:
		r.a.GitCustom = slices.DeleteFunc(r.a.GitCustom, func(c answers.GitCustom) bool { return c.Host == g.id })
	case gitShared:
		r.a.GitKeyHosts = slices.DeleteFunc(r.a.GitKeyHosts, func(h string) bool { return h == g.id })
	}
	if len(r.a.GitCustom) == 0 && len(r.a.GitKeyHosts) == 0 {
		// Picked only for other hosts: none left (the providers need it
		// anyway). Left picked, a load would take it for the old item.
		drop := func(p string) bool { return p == "gitkey" }
		r.a.Picks, r.a.Hand = slices.DeleteFunc(r.a.Picks, drop), slices.DeleteFunc(r.a.Hand, drop)
	}
	if err := r.apply(ctx, nil, ""); err != nil {
		return err
	}
	say := fmt.Sprintf("✓ %s deleted; its key stays at %s.", g.label, g.key)
	if g.key == "" {
		say = fmt.Sprintf("✓ %s deleted.", g.label)
	}
	if dropKey {
		to := g.key + ".old-" + time.Now().Format("20060102-150405")
		c := steps.UserCommand(ctx, r.a.User, "sh", "-c", `mv -n -- "$1" "$2" && { [ ! -e "$1.pub" ] || mv -n -- "$1.pub" "$2.pub"; }`, "_", r.k.expand(g.key), r.k.expand(to))
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("moving %s aside: %s", g.key, strings.TrimSpace(string(out)))
		}
		say = fmt.Sprintf("✓ %s deleted; its key is at %s.", g.label, to)
	}
	if g.kind == gitProvider && g.id != "bitbucket" {
		say += fmt.Sprintf(" Its tools stay (sudo yardo remove %s takes them away).", g.id)
	}
	fmt.Fprintln(r.out, say)
	return nil
}

func (k *asker) confirm(title, desc string) (bool, error) {
	if k.choose != nil {
		ch, err := k.choose(title, []string{"Yes", "No"}, "No")
		return ch == "Yes", err
	}
	return ui.Confirm(title, desc, false)
}

// gitNote is the Git tab's note: the accounts, those refused first.
func (o *options) gitNote(a *answers.Answers) string {
	gs := gitAccounts(a)
	if len(gs) == 0 {
		return ""
	}
	tests := o.gitTests(a.User)
	var bad, names []string
	for _, g := range gs {
		names = append(names, g.label)
		if t, ok := tests[g.id]; ok && t.State != "ok" {
			bad = append(bad, g.label)
		}
	}
	note := strings.Join(names, ", ")
	if len(bad) > 0 {
		note = "doesn't sign in: " + strings.Join(bad, ", ") + " · " + note
	}
	return note
}

// --- the screen and the command ----------------------------------------------

// list is the accounts, as the tab and sudo yardo git show them.
func (r *gitRun) list() ([]gitAcct, []string) {
	gs := gitAccounts(r.a)
	return gs, r.o.gitRowsOf(r.k, gs)
}

func (o *options) gitRowsOf(k *asker, gs []gitAcct) []string {
	tests := o.gitTests(k.a.User)
	rows := make([]string, len(gs))
	for i, g := range gs {
		t, ok := tests[g.id]
		rows[i] = gitRow(k, g, t, ok)
	}
	return rows
}

// gitRows are a's accounts, a line each (the home's Git tab).
func (o *options) gitRows(a *answers.Answers) []string {
	return o.gitRowsOf(&asker{a: a}, gitAccounts(a))
}

var gitActions = []ui.Action{{Key: "enter", Label: "test"}, {Key: "n", Label: "new"}, {Key: "e", Label: "edit"}, {Key: "k", Label: "key"}, {Key: "d", Label: "delete"}}

// screen is the Git tab: the accounts, and what to do with one, until esc.
func (r *gitRun) screen(ctx context.Context) error {
	for {
		gs, rows := r.list()
		note := "Your git hosts: the SSH key each uses, the name and email its commits use, and whether the key signs in."
		if len(gs) == 0 {
			note = "No git accounts yet: n adds one (GitHub, GitLab, Bitbucket, or a host of yours)."
		}
		key, i, err := ui.ListActions("Git", note, rows, gitActions)
		if errors.Is(err, ui.ErrQuit) || key == "" {
			return nil
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(r.out)
		r.asked = false
		switch {
		case key == "n":
			err = r.addAccount(ctx)
		case i < 0 || i >= len(gs):
			continue
		case key == "enter":
			err = r.check(ctx, gs[i])
		case key == "e":
			err = r.editAccount(ctx, gs[i])
		case key == "k":
			err = r.replaceKey(ctx, gs[i])
		case key == "d":
			err = r.deleteAccount(ctx, gs[i], false)
		}
		if err != nil && !errors.Is(err, ui.ErrQuit) {
			fmt.Fprintln(r.out, "✗ "+err.Error())
		}
	}
}

// lastSaid passes writes through to w and keeps the last line that
// said something: what an action ended on, for the home's toast.
type lastSaid struct {
	w    io.Writer
	last string
}

func (l *lastSaid) Write(b []byte) (int, error) {
	for _, s := range strings.Split(ansi.Strip(string(b)), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			l.last = s
		}
	}
	return l.w.Write(b)
}

// gitCmd is sudo yardo git [list|add|edit|rm|key|test] [ACCOUNT].
func (o *options) gitCmd(ctx context.Context, cat *catalog.Catalog, st *answers.Store, out io.Writer, args []string) error {
	if os.Geteuid() != 0 {
		return errors.New("run it with sudo: sudo yardo git " + strings.Join(args, " "))
	}
	r, err := o.gitSession(cat, st, out)
	if err != nil {
		return err
	}
	yes := slices.Contains(args, "--yes")
	args = slices.DeleteFunc(slices.Clone(args), func(s string) bool { return s == "--yes" })
	if len(args) == 0 {
		args = []string{"list"}
	}
	needsTTY := func(what string) error {
		if !r.tty {
			return fmt.Errorf("sudo yardo git %s asks its questions: run it in a terminal", what)
		}
		return nil
	}
	switch args[0] {
	case "list", "ls":
		_, rows := r.list()
		if len(rows) == 0 {
			fmt.Fprintln(out, "No git accounts: sudo yardo git add")
		}
		for _, l := range rows {
			fmt.Fprintln(out, l)
		}
		return nil
	case "add":
		if err := needsTTY("add"); err != nil {
			return err
		}
		return r.addAccount(ctx)
	case "test":
		var gs []gitAcct
		if len(args) > 1 {
			g, err := r.account(args[1:], "test")
			if err != nil {
				return err
			}
			gs = []gitAcct{g}
		} else {
			gs = gitAccounts(r.a)
		}
		failed := 0
		for _, g := range gs {
			if r.test(ctx, g).State != "ok" {
				failed++
			}
		}
		if failed > 0 {
			return &exitErr{code: 1, err: fmt.Errorf("%d of %d didn't sign in", failed, len(gs))}
		}
		return nil
	case "edit", "key", "rm", "delete":
		g, err := r.account(args[1:], map[string]string{"edit": "edit", "key": "give a new key", "rm": "delete", "delete": "delete"}[args[0]])
		if err != nil {
			return err
		}
		switch args[0] {
		case "edit":
			if err := needsTTY("edit"); err != nil {
				return err
			}
			return r.editAccount(ctx, g)
		case "key":
			if err := needsTTY("key"); err != nil {
				return err
			}
			return r.replaceKey(ctx, g)
		}
		return r.deleteAccount(ctx, g, yes)
	}
	return fmt.Errorf("unknown: yardo git %s (list, add, edit, key, rm, test)", args[0])
}

// selectedAction rechecks the exact selected identity after loading the store.
// A stale row must never edit a different account at the same position.
func (r *gitRun) selectedAction(ctx context.Context, id, action string) error {
	if id == "n" {
		return r.addAccount(ctx)
	}
	for _, g := range gitAccounts(r.a) {
		if g.kind+":"+g.id != id {
			continue
		}
		switch action {
		case "test":
			return r.check(ctx, g)
		case "edit":
			return r.editAccount(ctx, g)
		case "key":
			return r.replaceKey(ctx, g)
		case "delete":
			return r.deleteAccount(ctx, g, false)
		}
	}
	return errors.New("git account changed: select it again in Accounts")
}
