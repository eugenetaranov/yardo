package main

import (
	"bytes"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/assets"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/run"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// Exercise both native targets with real SQLite files and a controlled
// installed-version probe. Never install or remove tools on the test host.
func TestRestartState(t *testing.T) {
	oldOS, oldSystem := goos, steps.System
	goos, steps.System = runtime.GOOS, runtime.GOOS
	t.Cleanup(func() { goos, steps.System = oldOS, oldSystem })
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	all, err := catalog.Load(nil, assets.Conf())
	if err != nil {
		t.Fatal(err)
	}
	cat := all.For(goos)
	for _, migration := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "state")
		a := &answers.Answers{User: me.Username, Picks: []string{"zsh"}, MiseExtra: []string{"terraform"}}
		if migration {
			if err := answers.Write(dir, a); err != nil {
				t.Fatal(err)
			}
		}
		o := options{state: dir, user: a.User, exec: versionProbe("1")}
		st := o.store(cat)
		if err := st.Open(true, o.importState); err != nil {
			t.Fatal(err)
		}
		o.db = st.DB
		if !migration {
			if err := st.Save(a); err != nil {
				t.Fatal(err)
			}
		}
		env, err := o.env(a, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		_, j, err := beginRun(t.Context(), o.db, a.User, "setup")
		if err != nil {
			t.Fatal(err)
		}
		j.identify("Terraform", "terraform")
		j.record(run.Line{Status: "ok"})
		if err := o.capture(t.Context(), env, nil, []string{"terraform"}, []string{"mise:terraform"}, j.id); err != nil {
			t.Fatal(err)
		}
		j.finish(t.Context(), &lastRun{OK: true}, &err)
		if err != nil {
			t.Fatal(err)
		}
		if err := saveStatus(t.Context(), env, dir, userStatus{User: a.User}, time.Now()); err != nil {
			t.Fatal(err)
		}
		export := func() string {
			var out bytes.Buffer
			if err := o.export(&out, &out, cat, st, nil); err != nil {
				t.Fatal(err)
			}
			return out.String()
		}
		before := export()
		if err := o.db.Close(); err != nil {
			t.Fatal(err)
		}
		st = o.store(cat)
		if err := st.Open(false, o.importState); err != nil {
			t.Fatal(err)
		}
		o.db = st.DB
		if export() != before {
			t.Fatal("profile changed")
		}
		if l := loadLastRun(o.db, a.User, "", time.Now()); l == nil || !l.OK || len(l.Lines) != 1 {
			t.Fatal(l)
		}
		var snapshot string
		if err := o.db.QueryRow("SELECT data FROM snapshots WHERE user=?", a.User).Scan(&snapshot); err != nil || !strings.Contains(snapshot, a.User) {
			t.Fatal(snapshot, err)
		}
		if lines, err := historyPage(o.db, a.User, "terraform", 0); err != nil || len(lines) != 2 {
			t.Fatal(lines, err)
		}
		o.exec = versionProbe("2")
		lines, err := o.compare(t.Context(), cat, a)
		if err != nil || !strings.Contains(strings.Join(lines, "\n"), "1 → 2") {
			t.Fatal(lines, err)
		}
		app := ui.NewApp(ui.AppData{Info: ui.HomeInfo{
			History: func(filter string, page int) ([]string, error) { return historyPage(o.db, a.User, filter, page) },
			Compare: func() ([]string, error) { return o.compare(t.Context(), cat, a) },
		}}, nil)
		app.Open("history")
		app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
		body := app.Menu.Body(120, 12)
		for i := 0; i < len(lines) && !strings.Contains(body, "1 → 2"); i++ {
			app.Update(tea.KeyMsg{Type: tea.KeyDown})
			body = app.Menu.Body(120, 12)
		}
		if !strings.Contains(body, "1 → 2") {
			t.Fatal(body)
		}
		if err := o.db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
