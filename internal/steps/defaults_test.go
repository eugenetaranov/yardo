package steps

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// defaultsExec answers defaults read from have (domain key → value as
// defaults prints it; missing: not set).
func defaultsExec(have map[string]string) *fakeExec {
	return &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name != "defaults" || c.Args[0] != "read" {
			return nil, nil
		}
		v, ok := have[c.Args[1]+" "+c.Args[2]]
		if !ok {
			return nil, errors.New("does not exist")
		}
		return []byte(v + "\n"), nil
	}}
}

func TestDefaultsStep(t *testing.T) {
	s := catalog.Step{Type: "defaults", Domain: "com.apple.dock", Restart: "Dock",
		Settings: map[string]any{"autohide": true, "autohide-delay": 0.0, "tilesize": int64(48), "orientation": "left"}}
	st := step(t, s)
	e := testEnv(t, defaultsExec(map[string]string{"com.apple.dock autohide": "1", "com.apple.dock autohide-delay": "0", "com.apple.dock tilesize": "48", "com.apple.dock orientation": "left"}))
	if done, _ := st.Check(context.Background(), e); !done {
		t.Error("check failed with every key set")
	}

	x := defaultsExec(map[string]string{"com.apple.dock autohide": "0"})
	e = testEnv(t, x)
	if done, _ := st.Check(context.Background(), e); done {
		t.Error("check passed with the keys not set")
	}
	apply(t, e, st)
	got := strings.Join(x.commands(), "\n")
	for _, want := range []string{"defaults write com.apple.dock autohide -bool true", "defaults write com.apple.dock autohide-delay -float 0",
		"defaults write com.apple.dock tilesize -int 48", "defaults write com.apple.dock orientation -string left", "killall Dock"} {
		if !strings.Contains(got, want) {
			t.Errorf("ran no %q:\n%s", want, got)
		}
	}
	for _, c := range x.ran {
		if !c.AsUser {
			t.Errorf("%s %v not run as the user", c.Name, c.Args)
		}
	}
}

func TestDefaultsGlobalAndHome(t *testing.T) {
	x := defaultsExec(nil)
	e := testEnv(t, x)
	apply(t, e, step(t, catalog.Step{Type: "defaults", Domain: "NSGlobalDomain", Settings: map[string]any{"KeyRepeat": int64(2)}}))
	apply(t, e, step(t, catalog.Step{Type: "defaults", Domain: "com.apple.screencapture", Settings: map[string]any{"location": "{{home}}/Pictures"}}))
	got := strings.Join(x.commands(), "\n")
	for _, want := range []string{"defaults write -g KeyRepeat -int 2", "defaults write com.apple.screencapture location -string " + e.Home + "/Pictures"} {
		if !strings.Contains(got, want) {
			t.Errorf("ran no %q:\n%s", want, got)
		}
	}
}

func TestRemoveDefaults(t *testing.T) {
	x := defaultsExec(map[string]string{"com.apple.dock autohide": "1", "com.apple.dock show-recents": "1"})
	e := testEnv(t, x)
	it := &catalog.Item{ID: "mac-dock", Steps: []catalog.Step{{Type: "defaults", Domain: "com.apple.dock", Restart: "Dock",
		Settings: map[string]any{"autohide": true, "show-recents": false, "mru-spaces": false}}}}
	p, err := PlanRemove(context.Background(), e, it, Kept{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(x.commands(), "\n")
	// autohide is yardo's: back to the default; show-recents was changed
	// since, and mru-spaces isn't set.
	if !strings.Contains(got, "defaults delete com.apple.dock autohide") || strings.Contains(got, "delete com.apple.dock show-recents") ||
		strings.Contains(got, "delete com.apple.dock mru-spaces") || !strings.Contains(got, "killall Dock") {
		t.Errorf("ran:\n%s", got)
	}
	if !strings.Contains(strings.Join(p.Keep, "\n"), "com.apple.dock show-recents (changed since)") {
		t.Errorf("keep = %v", p.Keep)
	}
}
