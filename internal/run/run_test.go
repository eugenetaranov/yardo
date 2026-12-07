package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/steps"
)

type fakeExec struct {
	ran       []string
	inactive  map[string]bool // units enabled but not running
	installed map[string]bool
	badPkg    string
	miseFail  bool
	// badTool is an extra mise tool whose install fails like a source build.
	badTool string
}

func (f *fakeExec) Run(_ context.Context, c steps.Cmd) ([]byte, error) {
	f.ran = append(f.ran, c.String())
	switch c.Name {
	case "systemctl":
		if len(c.Args) == 3 && c.Args[0] == "is-active" && f.inactive[c.Args[2]] {
			return nil, errors.New("inactive")
		}
		return nil, nil
	case "dpkg-query":
		if len(c.Args) == 2 { // every package's status (a cached check)
			var b strings.Builder
			for p, ok := range f.installed {
				if ok {
					b.WriteString(p + "\tinstall ok installed\n")
				}
			}
			return []byte(b.String()), nil
		}
		if f.installed[c.Args[2]] {
			return []byte("install ok installed"), nil
		}
		return nil, errors.New("not installed")
	case "apt-get":
		if c.Args[len(c.Args)-1] == "update" {
			return nil, nil
		}
		pkgs := c.Args[indexOf(c.Args, "install")+1:]
		for _, p := range pkgs {
			if p == f.badPkg {
				return []byte("E: Unable to locate package " + p), errors.New("exit status 100")
			}
		}
		for _, p := range pkgs {
			f.installed[p] = true
		}
	case "brew":
		switch c.Args[0] {
		case "list":
			var b strings.Builder
			for p, ok := range f.installed {
				if ok {
					b.WriteString(p + "\n")
				}
			}
			return []byte(b.String()), nil
		case "install":
			names := slices.DeleteFunc(slices.Clone(c.Args[1:]), func(a string) bool { return strings.HasPrefix(a, "--") })
			if slices.Contains(names, f.badPkg) {
				return []byte("Error: No available formula with the name \"" + f.badPkg + "\""), errors.New("exit status 1")
			}
			for _, p := range names {
				f.installed[p] = true
			}
		}
	case "mise":
		if f.miseFail {
			return []byte("mise: boom"), errors.New("exit status 1")
		}
		if c.Args[0] == "ls" {
			return []byte("{}"), nil
		}
		if f.badTool != "" && c.Args[len(c.Args)-1] == f.badTool {
			return []byte(fmt.Sprintf("mise ✗ %s@2.2.0 failed: ./autogen.sh: 18: aclocal: not found\nmise ERROR Failed to install vfox:jdx/vfox-%s@latest", f.badTool, f.badTool)), errors.New("exit status 1")
		}
	}
	return nil, nil
}

func indexOf(l []string, s string) int {
	for i, x := range l {
		if x == s {
			return i
		}
	}
	return -1
}

func item(id string, needs []string, s ...catalog.Step) *catalog.Item {
	return &catalog.Item{ID: id, Tab: "dev", Label: id, Needs: needs, Steps: s}
}

func aptItem(id string, pkgs ...string) *catalog.Item {
	return item(id, nil, catalog.Step{Type: "apt", Packages: pkgs})
}

func runner(t *testing.T, x *fakeExec) (*Runner, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	e := &steps.Env{User: "ada", Home: "/home/ada", Exec: x, Root: t.TempDir(),
		Files: fstest.MapFS{"a.conf": {Data: []byte("a\n")}}}
	return &Runner{Env: e, Progress: Plain{&out}, TailLines: 5}, &out
}

func TestOneAptTransaction(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{"jq": true}}
	r, _ := runner(t, x)
	res := r.Run(context.Background(), []*catalog.Item{aptItem("a", "jq", "ripgrep"), aptItem("b", "tmux")}, nil)
	if !res.OK() {
		t.Fatalf("failed: %v", res.Errors)
	}
	var installs []string
	for _, c := range x.ran {
		if strings.Contains(c, " install ") {
			installs = append(installs, c)
		}
	}
	if len(installs) != 1 || !strings.HasSuffix(installs[0], "install ripgrep tmux") {
		t.Errorf("installs = %v, want one with ripgrep tmux", installs)
	}
}

func TestBadPackageFailsOnlyItsItem(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}, badPkg: "nope"}
	r, out := runner(t, x)
	items := []*catalog.Item{aptItem("good", "tmux"), aptItem("bad", "nope"), item("after", []string{"bad"}, catalog.Step{Type: "file", Src: "a.conf", To: "/etc/a.conf"})}
	res := r.Run(context.Background(), items, nil)
	if strings.Join(res.Failed, " ") != "bad" || strings.Join(res.Skipped, " ") != "after" {
		t.Errorf("failed %v skipped %v", res.Failed, res.Skipped)
	}
	if !x.installed["tmux"] {
		t.Error("tmux not installed after the retry")
	}
	if !strings.Contains(res.Errors["bad"], "Unable to locate package nope") {
		t.Errorf("bad's error lacks the output tail: %q", res.Errors["bad"])
	}
	if !strings.Contains(out.String(), "after (skipped: bad failed)") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestMiseFailureSkipsMiseItems(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}, miseFail: true}
	r, _ := runner(t, x)
	mise := item("mise", nil, catalog.Step{Type: "mise", Tools: []string{"usage"}})
	mise.Tab = catalog.HiddenTab
	tf := item("terraform", nil, catalog.Step{Type: "mise", Tools: []string{"terraform@latest"}})
	res := r.Run(context.Background(), []*catalog.Item{mise, tf}, []string{"starship"})
	if strings.Join(res.Failed, " ") != "mise" || strings.Join(res.Skipped, " ") != "terraform mise:starship" {
		t.Errorf("failed %v skipped %v", res.Failed, res.Skipped)
	}
}

func TestRerunIsNoOp(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}}
	r, _ := runner(t, x)
	items := []*catalog.Item{
		aptItem("a", "tmux"),
		item("conf", nil, catalog.Step{Type: "file", Src: "a.conf", To: "/etc/a.conf"}, catalog.Step{Type: "systemctl", Unit: "x", Action: "restart"}),
	}
	if res := r.Run(context.Background(), items, nil); len(res.Changed) != 2 {
		t.Fatalf("first run changed %v", res.Changed)
	}
	x.ran = nil
	res := r.Run(context.Background(), items, nil)
	if len(res.Changed) != 0 || len(res.Unchanged) != 2 {
		t.Errorf("second run changed %v unchanged %v", res.Changed, res.Unchanged)
	}
	for _, c := range x.ran {
		if strings.Contains(c, "restart") || strings.Contains(c, " install ") {
			t.Errorf("second run ran %q", c)
		}
	}
}

func TestDryRunAndVerify(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{"tmux": true}}
	r, _ := runner(t, x)
	items := []*catalog.Item{
		aptItem("tmux", "tmux"),
		item("tmuxcfg", nil, catalog.Step{Type: "file", Src: "a.conf", To: "~/.tmux.conf"}),
		item("cli", nil, catalog.Step{Type: "legacy"}),
	}
	var buf bytes.Buffer
	if err := DryRun(&buf, r.Env, items, []string{"starship"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"apt    tmux", "file   ~/.tmux.conf", "legacy yardo.sh --only cli", "mise   starship"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("dry run missing %q:\n%s", want, buf.String())
		}
	}
	got := map[string]string{}
	for _, s := range Verify(context.Background(), r.Env, items) {
		got[s.Item.ID] = s.State
	}
	if got["tmux"] != "ok" || got["tmuxcfg"] != "missing" || got["cli"] != "unchecked" {
		t.Errorf("verify = %v", got)
	}
	for _, c := range x.ran {
		if strings.Contains(c, "install") {
			t.Errorf("dry run / verify ran %q", c)
		}
	}
}

func TestSummaryGroups(t *testing.T) {
	var buf bytes.Buffer
	items := []*catalog.Item{
		item("terraform", nil, catalog.Step{Type: "mise", Tools: []string{"terraform@latest"}}),
		aptItem("tmux", "tmux"),
		{ID: "cli", Label: "CLI upgrades", Source: "apt install ripgrep fd-find", Steps: []catalog.Step{{Type: "legacy"}}},
		{ID: "docker", Label: "Docker", Source: "apt docker-ce (download.docker.com repo)", Steps: []catalog.Step{{Type: "legacy"}}},
	}
	Summary(&buf, items, []string{"starship"}, time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC))
	s := buf.String()
	mise, apt, other := strings.Index(s, "with mise"), strings.Index(s, "with apt"), strings.Index(s, "Vendor repos")
	if mise < 0 || apt < mise || other < apt || !strings.Contains(s, "(updated 2026-10-13)") {
		t.Fatalf("groups out of order:\n%s", s)
	}
	cli := strings.Index(s, "CLI upgrades")
	if cli < apt || cli > other || strings.Index(s, "Docker") < other {
		t.Errorf("cli belongs with apt, docker with vendor repos:\n%s", s)
	}
	if strings.Contains(s, "without a pinned checksum") {
		t.Errorf("an unverified section with nothing unverified:\n%s", s)
	}
	buf.Reset()
	ts := &catalog.Item{ID: "tailscale", Label: "Tailscale", Steps: []catalog.Step{{Type: "run", Cmd: "curl -fsSL https://tailscale.com/install.sh | sh", Unverified: "Tailscale's own installer"}}}
	Summary(&buf, append(items, ts), nil, time.Now())
	if s := buf.String(); !strings.Contains(s, "Installed without a pinned checksum") || !strings.Contains(s, "  Tailscale") || !strings.Contains(s, "Tailscale's own installer") {
		t.Errorf("tailscale not listed as unverified:\n%s", s)
	}
}

type alwaysStep struct {
	ran *int
	err error
}

func (alwaysStep) Plan(*steps.Env) []steps.Action                  { return nil }
func (alwaysStep) Check(context.Context, *steps.Env) (bool, error) { return true, nil }
func (a alwaysStep) Apply(context.Context, *steps.Env) error       { *a.ran++; return a.err }
func (alwaysStep) Always() bool                                    { return true }

// An Always step runs on every run without counting as a change, and its
// failure is a note, not a failed item.
func TestAlwaysStep(t *testing.T) {
	ran := 0
	var err error
	steps.RegisterGo("test_always", func(catalog.Step) steps.Step { return alwaysStep{&ran, err} })
	r, _ := runner(t, &fakeExec{installed: map[string]bool{}})
	var notes []string
	r.Env.Note = func(s string) { notes = append(notes, s) }
	it := item("sync", nil, catalog.Step{Type: "go:test_always"})
	res := r.Run(context.Background(), []*catalog.Item{it}, nil)
	if ran != 1 || strings.Join(res.Unchanged, " ") != "sync" {
		t.Errorf("ran %d, unchanged %v", ran, res.Unchanged)
	}
	err = errors.New("gateway down")
	res = r.Run(context.Background(), []*catalog.Item{it}, nil)
	if !res.OK() || len(notes) != 1 || !strings.Contains(notes[0], "gateway down") {
		t.Errorf("failed %v, notes %q", res.Failed, notes)
	}
	if st := Verify(context.Background(), r.Env, []*catalog.Item{it}); st[0].State != "ok" {
		t.Errorf("verify = %+v", st[0])
	}
}

type preStep struct{ x *fakeExec }

func (preStep) Plan(*steps.Env) []steps.Action                  { return nil }
func (preStep) Check(context.Context, *steps.Env) (bool, error) { return false, nil }
func (p preStep) Apply(context.Context, *steps.Env) error {
	p.x.ran = append(p.x.ran, "PRE")
	return nil
}
func (preStep) BeforeApt() bool { return true }

// A BeforeApt step (docker's daemon.json) lands before the batch installs
// the packages that read it.
func TestBeforeAptOrder(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}}
	steps.RegisterGo("test_pre", func(catalog.Step) steps.Step { return preStep{x} })
	r, _ := runner(t, x)
	it := item("docker", nil, catalog.Step{Type: "go:test_pre"}, catalog.Step{Type: "apt", Packages: []string{"docker-ce"}})
	res := r.Run(context.Background(), []*catalog.Item{it}, nil)
	if !res.OK() || strings.Join(res.Changed, " ") != "docker" {
		t.Fatalf("failed %v changed %v", res.Errors, res.Changed)
	}
	pre, inst := indexOf(x.ran, "PRE"), -1
	for i, c := range x.ran {
		if strings.Contains(c, " install docker-ce") {
			inst = i
		}
	}
	if pre < 0 || inst < 0 || pre > inst {
		t.Errorf("ran %q: want PRE before the install", x.ran)
	}
}

func TestLiveProgress(t *testing.T) {
	var buf bytes.Buffer
	l := &Live{W: &buf, Width: 40}
	l.Start("apt: installing 3 packages (git curl jq)")
	l.Done("ok", "apt: 3 packages installed")
	l.Start("zsh")
	l.Pause()
	l.Done("fail", "zsh")
	if s := buf.String(); !strings.Contains(s, "✓ apt: 3 packages installed\n") || !strings.Contains(s, "✗ zsh\n") {
		t.Errorf("output %q", s)
	}
	if got := l.label("apt: installing 87 packages (git curl wget ca-certificates unzip)", 75*time.Second); len([]rune(got)) > 37 || !strings.HasSuffix(got, "… (1m15s)") {
		t.Errorf("label %q", got)
	}
}

// Extra mise tools install one by one: a source build that fails is
// reported alone, with a hint, and the others still install.
func TestExtraMiseToolsOneByOne(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}, badTool: "ag"}
	r, _ := runner(t, x)
	res := r.Run(context.Background(), nil, []string{"ag", "starship"})
	if strings.Join(res.Failed, " ") != "mise:ag" || strings.Join(res.Changed, " ") != "mise:starship" {
		t.Errorf("failed %v changed %v", res.Failed, res.Changed)
	}
	if e := res.Errors["mise:ag"]; !strings.Contains(e, "no prebuilt binary in mise") || !strings.Contains(e, "apt-cache search ag") {
		t.Errorf("ag's error = %q", e)
	}
}

// Extra mise tools install at the end of installing, before configuring.
func TestExtraMiseToolsBeforeConfiguring(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}}
	r, out := runner(t, x)
	last := aptItem("dots", "stow")
	last.Last = true
	r.Run(context.Background(), []*catalog.Item{aptItem("a", "jq"), last}, []string{"starship"})
	if got, want := out.String(), "✓ a\n✓ mise: starship\n✓ dots\n"; !strings.HasSuffix(got, want) {
		t.Errorf("progress:\n%s\nwant\n%s", got, want)
	}
}

// Status says what's wrong: some steps done (partial), a service set up but
// not running (down), values left empty (secret). Packages are read once.
func TestVerifyStates(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{"tmux": true, "nginx": true}, inactive: map[string]bool{"nginx": true}}
	r, _ := runner(t, x)
	if err := os.MkdirAll(r.Env.Path("/home/ada/.config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Env.Path("/home/ada/.config/k.env"), []byte("A_KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	items := []*catalog.Item{
		item("half", nil, catalog.Step{Type: "apt", Packages: []string{"tmux"}}, catalog.Step{Type: "file", Src: "a.conf", To: "~/.a.conf"}),
		item("web", nil, catalog.Step{Type: "apt", Packages: []string{"nginx"}}, catalog.Step{Type: "systemctl", Unit: "nginx"}),
		item("keys", nil, catalog.Step{Type: "cred", Format: "env", To: "~/.config/k.env", Keys: []catalog.CredKey{{Name: "A_KEY", Prompt: "A key"}}}),
	}
	got := map[string]Status{}
	for _, s := range Verify(context.Background(), r.Env, items) {
		got[s.Item.ID] = s
	}
	if s := got["half"]; s.State != "partial" || s.Done != 1 || s.Total != 2 || !strings.Contains(s.Detail, ".a.conf") {
		t.Errorf("half = %+v", s)
	}
	if s := got["web"]; s.State != "down" || s.Detail != "nginx isn't running" || !s.Problem() {
		t.Errorf("web = %+v", s)
	}
	if s := got["keys"]; s.State != "secret" || len(s.Inputs) != 1 || s.Inputs[0] != "~/.config/k.env: A_KEY" || s.Problem() {
		t.Errorf("keys = %+v", s)
	}
	n := 0
	for _, c := range x.ran {
		if strings.HasPrefix(c, "dpkg-query") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("dpkg-query ran %d times, want once: %v", n, x.ran)
	}
}

// starts records each Start's label and each Done's text.
type starts struct{ start, done []string }

func (s *starts) Start(title string)         { s.start = append(s.start, title) }
func (s *starts) Done(status, detail string) { s.done = append(s.done, detail) }

// The progress line counts the steps: each item, the apt batch as one,
// each extra mise tool, and the caller's; the result lines don't.
func TestStepCount(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}}
	r, _ := runner(t, x)
	p := &starts{}
	r.Progress, r.More = p, 1
	r.Run(context.Background(), []*catalog.Item{aptItem("a", "jq"), aptItem("b", "tmux")}, []string{"starship", "ag"})
	r.Step("zsh completions")
	want := []string{"1 of 6 · apt: updating the package lists", "1 of 6 · apt: installing 2 packages (jq tmux)",
		"2 of 6 · a", "3 of 6 · b", "4 of 6 · mise: starship", "5 of 6 · mise: ag", "6 of 6 · zsh completions"}
	if strings.Join(p.start, "|") != strings.Join(want, "|") {
		t.Errorf("starts:\n%s\nwant\n%s", strings.Join(p.start, "\n"), strings.Join(want, "\n"))
	}
	for _, d := range p.done {
		if strings.Contains(d, " of 6") {
			t.Errorf("a result line counts: %q", d)
		}
	}
}

// Record keeps each result line, a failure's tail apart, and passes
// them on.
func TestRecord(t *testing.T) {
	var out bytes.Buffer
	r := &Record{P: Plain{&out}}
	r.Start("a")
	r.Done("ok", "a")
	r.Done("fail", "apt: one transaction failed\nE: nope")
	if len(r.Lines) != 2 || r.Lines[1].Text != "apt: one transaction failed" || strings.Join(r.Lines[1].Tail, "") != "E: nope" || !strings.Contains(out.String(), "✓ a") {
		t.Errorf("lines %+v out %q", r.Lines, out.String())
	}
}

func brewItem(id string, formulae, casks []string) *catalog.Item {
	return item(id, nil, catalog.Step{Type: "brew", Formulae: formulae, Casks: casks})
}

func TestOneBrewInstall(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{"jq": true}}
	r, _ := runner(t, x)
	res := r.Run(context.Background(), []*catalog.Item{brewItem("a", []string{"jq", "ripgrep"}, nil), brewItem("b", []string{"tmux"}, []string{"iterm2"})}, nil)
	if !res.OK() || strings.Join(res.Changed, " ") != "a b" {
		t.Fatalf("changed %v, errors %v", res.Changed, res.Errors)
	}
	var installs []string
	for _, c := range x.ran {
		if strings.Contains(c, "brew install") {
			installs = append(installs, c)
		}
	}
	if len(installs) != 2 || !strings.HasSuffix(installs[0], "install --quiet ripgrep tmux") || !strings.HasSuffix(installs[1], "install --quiet --cask iterm2") {
		t.Errorf("installs = %v, want one for the formulae and one for the casks", installs)
	}
	// Again: nothing to do.
	res = r.Run(context.Background(), []*catalog.Item{brewItem("a", []string{"jq", "ripgrep"}, nil)}, nil)
	if !res.OK() || strings.Join(res.Unchanged, " ") != "a" {
		t.Errorf("second run: changed %v unchanged %v", res.Changed, res.Unchanged)
	}
}

func TestBadFormulaFailsOnlyItsItem(t *testing.T) {
	x := &fakeExec{installed: map[string]bool{}, badPkg: "nope"}
	r, _ := runner(t, x)
	res := r.Run(context.Background(), []*catalog.Item{brewItem("good", []string{"tmux"}, nil), brewItem("bad", []string{"nope"}, nil)}, nil)
	if strings.Join(res.Failed, " ") != "bad" || !x.installed["tmux"] {
		t.Errorf("failed %v, tmux installed %v", res.Failed, x.installed["tmux"])
	}
	if !strings.Contains(res.Errors["bad"], "No available formula") {
		t.Errorf("bad's error lacks the output tail: %q", res.Errors["bad"])
	}
}
