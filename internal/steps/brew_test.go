package steps

import (
	"context"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// brewExec answers brew list and brew tap from what's installed.
func brewExec(formulae, casks, taps string) *fakeExec {
	return &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name != "brew" {
			return nil, nil
		}
		switch strings.Join(c.Args, " ") {
		case "list --formula -1":
			return []byte(formulae), nil
		case "list --cask -1":
			return []byte(casks), nil
		case "tap":
			return []byte(taps), nil
		}
		return nil, nil
	}}
}

func TestBrewStep(t *testing.T) {
	s := catalog.Step{Type: "brew", Taps: []string{"hashicorp/tap"}, Formulae: []string{"jq", "hashicorp/tap/terraform"}, Casks: []string{"iterm2"}}
	x := brewExec("jq\nterraform\n", "iterm2\n", "")
	e := testEnv(t, x)
	st := step(t, s)
	if done, _ := st.Check(context.Background(), e); !done {
		t.Error("a tapped formula installed by its short name isn't seen")
	}
	if got := st.Plan(e)[0].Target; got != "tap hashicorp/tap · jq hashicorp/tap/terraform · --cask iterm2" {
		t.Errorf("plan = %q", got)
	}

	x = brewExec("jq\n", "", "homebrew/core\n")
	e = testEnv(t, x)
	if done, _ := st.Check(context.Background(), e); done {
		t.Error("check passed with terraform and iterm2 missing")
	}
	apply(t, e, st)
	got := strings.Join(x.commands(), "\n")
	for _, want := range []string{"brew tap hashicorp/tap", "brew install --quiet hashicorp/tap/terraform", "brew install --quiet --cask iterm2"} {
		if !strings.Contains(got, want) {
			t.Errorf("ran no %q:\n%s", want, got)
		}
	}
	for _, c := range x.ran {
		if c.Name == "brew" && !c.AsUser {
			t.Errorf("brew %v not run as the user (Homebrew refuses root)", c.Args)
		}
	}
	if strings.Contains(got, "install --quiet jq") {
		t.Errorf("installed jq again:\n%s", got)
	}
}

func TestRemoveBrew(t *testing.T) {
	x := brewExec("jq\nripgrep\n", "iterm2\n", "")
	e := testEnv(t, x)
	it := &catalog.Item{ID: "cli", Steps: []catalog.Step{{Type: "brew", Formulae: []string{"jq", "ripgrep", "fd"}, Casks: []string{"iterm2"}}}}
	keep := KeptBy(e, []*catalog.Item{{ID: "helpers", Label: "Helpers", Steps: []catalog.Step{{Type: "brew", Formulae: []string{"jq"}}}}})
	if _, err := Remove(context.Background(), e, it, keep); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(x.commands(), "\n")
	// jq is Helpers', fd isn't installed.
	for _, want := range []string{"brew uninstall --formula ripgrep\n", "brew uninstall --cask iterm2"} {
		if !strings.Contains(got+"\n", want) {
			t.Errorf("ran no %q:\n%s", want, got)
		}
	}
}
