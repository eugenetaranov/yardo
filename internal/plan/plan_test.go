package plan

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

func cat(t *testing.T) *catalog.Catalog {
	t.Helper()
	c, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func resolve(t *testing.T, picks ...string) []string {
	t.Helper()
	items, err := Resolve(cat(t), picks, false)
	if err != nil {
		t.Fatal(err)
	}
	return IDs(items)
}

func TestNeedsBeforeAndCatalogOrder(t *testing.T) {
	got := resolve(t, "zsh")
	for _, pair := range [][2]string{{"zshbin", "zshcfg"}, {"zshcfg", "prompt"}, {"prompt", "zshrc"}, {"zshcfg", "fzftab"}, {"cli", "fzftab"}, {"fzftab", "zsh"}, {"mise", "prompt"}} {
		if i, j := index(got, pair[0]), index(got, pair[1]); i < 0 || j < 0 || i > j {
			t.Errorf("%s should come before %s: %v", pair[0], pair[1], got)
		}
	}
}

// Every plan gets the baseline; an empty one stays empty.
func TestAlwaysItems(t *testing.T) {
	got := resolve(t, "dbclients")
	for _, id := range []string{"essentials", "autoupdates", "sshharden", "fail2ban", "devlimits", "zram", "journald", "tzlocale"} {
		if !contains(got, id) {
			t.Errorf("%s missing: %v", id, got)
		}
	}
	if items, err := Resolve(cat(t), nil, false); err != nil || len(items) != 0 {
		t.Errorf("no picks: %v, %v", IDs(items), err)
	}
}

func TestMiseFirst(t *testing.T) {
	got := resolve(t, "terraform", "dbclients")
	if got[0] != "mise" || !contains(got, "terraform") {
		t.Errorf("plan = %v, want mise first", got)
	}
	items, _ := Resolve(cat(t), []string{"zram"}, true)
	if IDs(items)[0] != "mise" {
		t.Errorf("extra mise tools should pull in mise: %v", IDs(items))
	}
}

// mcpjungle (Agents) needs mcpjungle-install (AI): it goes after.
func TestCrossTabNeeds(t *testing.T) {
	got := resolve(t, "mcpjungle")
	if index(got, "mcpjungle-install") > index(got, "mcpjungle") {
		t.Errorf("plan = %v, want mcpjungle-install, then mcpjungle", got)
	}
}

// Installing comes first: every install item before every configure item,
// and dotfiles last of all.
func TestInstallThenConfigure(t *testing.T) {
	items, err := Resolve(cat(t), []string{"dotfiles", "github", "tailscale", "docker", "mcpjungle", "agentcfg", "claude"}, false)
	if err != nil {
		t.Fatal(err)
	}
	ids := IDs(items)
	n := Configuring(items)
	for i, it := range items {
		if (i < n) == (it.Configure() || it.Last) {
			t.Errorf("%s at %d, configuring starts at %d: %v", it.ID, i, n, ids)
		}
	}
	if ids[len(ids)-1] != "dotfiles" {
		t.Errorf("dotfiles should be last: %v", ids)
	}
	if index(ids, "gitkey") < index(ids, "docker") {
		t.Errorf("gitkey (configure) should come after the installs: %v", ids)
	}
}

// The configure half of a split item kept the old id: an old pick still
// installs both halves.
func TestSplitItemsPullInTheirInstall(t *testing.T) {
	for cfg, inst := range map[string]string{"tailscale": "tailscale-install", "mcpjungle": "mcpjungle-install"} {
		got := resolve(t, cfg)
		if i, j := index(got, inst), index(got, cfg); i < 0 || i > j {
			t.Errorf("%s should pull in %s before it: %v", cfg, inst, got)
		}
	}
}

func TestUnknownPick(t *testing.T) {
	if _, err := Resolve(cat(t), []string{"nope"}, false); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Errorf("err = %v", err)
	}
}

func contains(l []string, s string) bool { return index(l, s) >= 0 }

func index(l []string, s string) int {
	for i, x := range l {
		if x == s {
			return i
		}
	}
	return -1
}

// Neovim goes after the languages it has servers for when both are
// picked (its file comes first), and doesn't pull them in.
func TestAfterOrdersWithoutPulling(t *testing.T) {
	c, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	items, err := Resolve(c, []string{"neovim", "go"}, false)
	if err != nil {
		t.Fatal(err)
	}
	ids := fmt.Sprintf(" %s ", strings.Join(IDs(items), " "))
	if strings.Index(ids, " go ") > strings.Index(ids, " neovim ") {
		t.Errorf("order %s: want go before neovim", ids)
	}
	items, _ = Resolve(c, []string{"neovim"}, false)
	if strings.Contains(fmt.Sprintf(" %s ", strings.Join(IDs(items), " ")), " go ") {
		t.Errorf("neovim pulled in go: %v", IDs(items))
	}
}

// dotfiles goes after everything, catalog.d's items included.
func TestDotfilesLast(t *testing.T) {
	local := fstest.MapFS{"team.toml": {Data: []byte("[[item]]\nid = \"teamtools\"\ntab = \"dev\"\nlabel = \"Team\"\n[[item.step]]\ntype = \"apt\"\npackages = [\"jq\"]\n")}}
	c, err := catalog.Load(local, nil)
	if err != nil {
		t.Fatal(err)
	}
	items, err := Resolve(c, []string{"dotfiles", "teamtools", "zsh", "gitid"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if ids := IDs(items); ids[len(ids)-1] != "dotfiles" {
		t.Errorf("order = %v", ids)
	}
}

// Extra mise tools bring mise and its build tools.
func TestExtraMiseBringsBuildTools(t *testing.T) {
	c, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	items, err := Resolve(c, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(IDs(items), " "); !strings.Contains(got, MiseID) || !strings.Contains(got, MiseBuildID) {
		t.Errorf("items = %s", got)
	}
	items, _ = Resolve(c, []string{"terraform"}, false)
	if strings.Contains(strings.Join(IDs(items), " "), MiseBuildID) {
		t.Error("build tools without extra mise tools")
	}
}

// A saved pick for another system is left out, not an error.
func TestOtherSystemsPicksLeftOut(t *testing.T) {
	items, err := Resolve(cat(t).For("darwin"), []string{"fail2ban"}, false)
	if err != nil || len(items) != 0 {
		t.Errorf("Resolve = %v, %v; want nothing", IDs(items), err)
	}
	if _, err := Resolve(cat(t).For("darwin"), []string{"nope"}, false); err == nil {
		t.Error("an unknown pick isn't an error")
	}
}
