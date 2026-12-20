package catalog

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

func load(t *testing.T, local fstest.MapFS) *Catalog {
	t.Helper()
	c, err := Load(local, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return c
}

func loadErr(t *testing.T, local fstest.MapFS) string {
	t.Helper()
	_, err := Load(local, nil)
	if err == nil {
		t.Fatal("Load succeeded, want an error")
	}
	return err.Error()
}

func TestEmbeddedCatalogLoads(t *testing.T) {
	c := load(t, nil)
	inst, conf := c.PhaseTabs(PhaseInstall), c.PhaseTabs(PhaseConfigure)
	if len(c.Tabs) != 16 || len(inst) != 11 || len(conf) != 5 || inst[0].ID != "lang" || inst[0].Group != "Dev" || conf[0].ID != "sysconf" {
		t.Errorf("tabs = %+v", c.Tabs)
	}
	// Install tabs first, then configure: the picker's two screens.
	for i, tb := range c.Tabs {
		if (i < 11) != (tb.PhaseOf() == PhaseInstall) {
			t.Errorf("tab %d %s: phase %s", i, tb.ID, tb.PhaseOf())
		}
	}
	for id, want := range map[string]bool{"docker": false, "mise": false, "gitkey": true, "github": true, "tailscale": true, "tailscale-install": false} {
		if got := c.Item(id).Configure(); got != want {
			t.Errorf("%s: Configure() = %v, want %v", id, got, want)
		}
	}
	// Short labels on what the picker offers: the rest is the item's
	// about, shown for the cursor's row; nothing a label asks.
	for _, it := range c.Items {
		if it.Hidden() || it.Always {
			continue
		}
		if n := utf8.RuneCountInString(it.Label); n > 40 || strings.Contains(it.Label, "(asks") {
			t.Errorf("%s: label %q (%d): keep it short, the rest in about", it.ID, it.Label, n)
		}
	}
	// Moved off the System tab, still machine-wide.
	for _, id := range []string{"tailscale-install", "netbird-install", "openvpn-client", "wireguard-client"} {
		if it := c.Item(id); it.Tab != "net" || !it.System() {
			t.Errorf("%s: tab %s, system %v; want net, machine-wide", id, it.Tab, it.System())
		}
	}
	// Grouped tabs: the AI tab's two sections, System's, Dev's (Shell one).
	group := map[string]string{}
	for _, tb := range c.Tabs {
		group[tb.ID] = tb.Group
	}
	for id, want := range map[string]string{"ai": "AI", "aiext": "AI", "system": "System", "net": "System", "shell": "Dev"} {
		if group[id] != want {
			t.Errorf("tab %s: group %q, want %q", id, group[id], want)
		}
	}
	// Per user, off the System tab.
	for id, tab := range map[string]string{"backup": "dev", "autoupdate-tools": "sysconf", "mcpjungle-install": "aiext"} {
		if it := c.Item(id); it.Tab != tab || it.System() {
			t.Errorf("%s: tab %s, system %v; want %s, per user", id, it.Tab, it.System(), tab)
		}
	}
	if c.Item("zsh") == nil || c.Item("mise") == nil || !c.Item("mise").Hidden() {
		t.Error("zsh and the hidden mise item should load")
	}
	if got := c.Item("terraform").Describe(); got != "mise use -g terraform terragrunt tflint terraform-docs uv pipx:checkov" {
		t.Errorf("terraform source = %q", got)
	}
}

const teamTab = `
[[item]]
id = "teamtools"
tab = "dev"
label = "Team tools"
[[item.step]]
type = "apt"
packages = ["jq"]
`

func TestLocalItemAdded(t *testing.T) {
	c := load(t, fstest.MapFS{"team.toml": {Data: []byte(teamTab)}})
	it := c.Item("teamtools")
	if it == nil || it.From != LocalDir+"/team.toml" {
		t.Fatalf("local item = %+v", it)
	}
	found := false
	for _, x := range c.TabItems("dev") {
		found = found || x.ID == "teamtools"
	}
	if !found {
		t.Error("teamtools not on the dev tab")
	}
}

func TestLocalItemReplaces(t *testing.T) {
	c := load(t, fstest.MapFS{"x.toml": {Data: []byte(`
[[item]]
id = "tmux"
tab = "shell"
label = "tmux (ours)"
[[item.step]]
type = "apt"
packages = ["tmux", "tmux-plugin-manager"]
`)}})
	it := c.Item("tmux")
	if it.Label != "tmux (ours)" || len(it.Steps[0].Packages) != 2 {
		t.Errorf("tmux not replaced: %+v", it)
	}
	n := 0
	for _, x := range c.Items {
		if x.ID == "tmux" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("tmux listed %d times", n)
	}
}

func TestValidation(t *testing.T) {
	item := func(extra, step string) fstest.MapFS {
		return fstest.MapFS{"bad.toml": {Data: []byte(fmt.Sprintf("[[item]]\nid = \"bad\"\ntab = \"dev\"\nlabel = \"Bad\"\n%s\n[[item.step]]\n%s\n", extra, step))}}
	}
	cases := map[string]struct {
		fs   fstest.MapFS
		want string
	}{
		"unknown need":    {item(`needs = ["nope"]`, `type = "apt"`+"\npackages = [\"x\"]"), `"bad": needs "nope"`},
		"unknown step":    {item("", `type = "frobnicate"`), `unknown step type "frobnicate"`},
		"run no-op":       {item("", `type = "run"`+"\ncmd = \"true\""), "needs creates, check or on_change"},
		"unknown key":     {item(`colour = "red"`, `type = "apt"`+"\npackages = [\"x\"]"), "unknown key item.colour"},
		"bad mode":        {item("", `type = "link"`+"\nsrc = \"/a\"\nto = \"/b\"\nmode = \"644\""), "mode \"644\""},
		"unknown tab":     {fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"x\"\ntab = \"nope\"\nlabel = \"X\"\n[[item.step]]\ntype = \"legacy\"\n")}}, `unknown tab "nope"`},
		"no steps":        {fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"x\"\ntab = \"dev\"\nlabel = \"X\"\n")}}, "no steps"},
		"local tab":       {fstest.MapFS{"x.toml": {Data: []byte("[[tab]]\nid = \"t\"\ntitle = \"T\"\n")}}, "can't add tabs"},
		"bad os":          {item(`os = ["windows"]`, `type = "legacy"`), `os "windows"`},
		"apt on a mac":    {item(`os = ["linux", "darwin"]`, `type = "apt"`+"\npackages = [\"x\"]"), `runs on linux only`},
		"step os wider":   {item("", `type = "legacy"`+"\nos = [\"darwin\"]"), `os "darwin", which the item isn't for`},
		"needs elsewhere": {fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"a\"\ntab = \"dev\"\nlabel = \"A\"\nos = [\"darwin\"]\nneeds = [\"fail2ban\"]\n[[item.step]]\ntype = \"legacy\"\n")}}, `needs "fail2ban", which isn't for darwin`},
		"needs a cycle":   {fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"a\"\ntab = \"dev\"\nlabel = \"A\"\nneeds = [\"b\"]\n[[item.step]]\ntype = \"legacy\"\n[[item]]\nid = \"b\"\ntab = \"dev\"\nlabel = \"B\"\nneeds = [\"a\"]\n[[item.step]]\ntype = \"legacy\"\n")}}, "needs/after cycle"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := loadErr(t, tc.fs); !strings.Contains(got, tc.want) {
				t.Errorf("error %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

func TestFor(t *testing.T) {
	c := load(t, fstest.MapFS{"x.toml": {Data: []byte(`
[[item]]
id = "both"
tab = "dev"
label = "Both"
os = ["linux", "darwin"]
[[item.step]]
type = "apt"
os = ["linux"]
packages = ["both"]
[[item.step]]
type = "legacy"
os = ["darwin"]
[[item]]
id = "penguin"
tab = "dev"
label = "Penguin"
after = ["both"]
[[item.step]]
type = "legacy"
`)}})
	mac := c.For("darwin")
	if mac.Item("penguin") != nil || mac.Elsewhere("penguin") == nil || mac.Elsewhere("both") != nil {
		t.Errorf("darwin: penguin kept or not known elsewhere")
	}
	if it := mac.Item("both"); it == nil || len(it.Steps) != 1 || it.Steps[0].Type != "legacy" {
		t.Errorf("darwin: both = %+v, want its legacy step only", it)
	}
	if it := c.Item("both"); len(it.Steps) != 2 {
		t.Errorf("For changed the catalog it came from: %+v", it)
	}
	lin := c.For("linux")
	if it := lin.Item("both"); it == nil || len(it.Steps) != 1 || it.Steps[0].Type != "apt" {
		t.Errorf("linux: both = %+v, want its apt step only", it)
	}
	if lin.Item("penguin") == nil || lin.Elsewhere("penguin") != nil {
		t.Error("linux: penguin missing")
	}
	// Today's catalog: the same on Linux but for the Mac's own settings
	// (and their tab), and every choice still valid.
	all, onLinux := load(t, nil), load(t, nil).For("linux")
	var macOnly int
	for _, it := range all.Items {
		if slices.Equal(it.OSes(), []string{"darwin"}) {
			macOnly++
		}
	}
	if got, want := len(onLinux.Items), len(all.Items)-macOnly; macOnly == 0 || got != want {
		t.Errorf("linux catalog has %d items, want %d", got, want)
	}
	if slices.ContainsFunc(onLinux.Tabs, func(tb Tab) bool { return tb.ID == "mac" }) || onLinux.ChoiceOf("iterm2") != nil {
		t.Error("linux: the Mac settings tab or choice is there")
	}
	for _, goos := range Systems {
		f := load(t, nil).For(goos)
		for _, ch := range f.Choices {
			for _, id := range ch.Held() {
				if f.Item(id) == nil {
					t.Errorf("%s: choice %s holds %s, not here", goos, ch.ID, id)
				}
			}
		}
		for _, it := range f.Items {
			for _, n := range it.Needs {
				if f.Item(n) == nil {
					t.Errorf("%s: %s needs %s, not here", goos, it.ID, n)
				}
			}
		}
	}
}

func TestMissingFileSrc(t *testing.T) {
	local := fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"x\"\ntab = \"dev\"\nlabel = \"X\"\n[[item.step]]\ntype = \"file\"\nsrc = \"nope.conf\"\nto = \"~/.nope\"\n")}}
	_, err := Load(local, fstest.MapFS{"tmux.conf": {Data: []byte("x")}})
	if err == nil || !strings.Contains(err.Error(), `src "nope.conf" is not in yardo's files`) {
		t.Errorf("err = %v", err)
	}
}

// Every file step's src is one of yardo's files.
func TestSourcesExist(t *testing.T) {
	if _, err := Load(nil, os.DirFS("../assets/conf")); err != nil {
		t.Fatal(err)
	}
}

// Pinned versions match the bash installer's while it exists.
func TestPinsMatchBash(t *testing.T) {
	b, err := os.ReadFile("../assets/yardo.sh")
	if err != nil {
		t.Skip("bash installer gone")
	}
	c := load(t, nil)
	for id, name := range map[string]string{"ecc": "ECC_VERSION", "mcpjungle-install": "MCPJUNGLE_VERSION"} {
		v := regexp.MustCompile(fmt.Sprintf("(?m)^%s=(\\S+)", name)).FindStringSubmatch(string(b))[1]
		n := 0
		for _, s := range c.Item(id).Steps {
			n += strings.Count(s.Cmd+s.Check, v)
		}
		// ecc's check names the version too, so a new pin reinstalls;
		// mcpjungle's Linux and Mac downloads both name it.
		if want := map[string]int{"ecc": 2, "mcpjungle-install": 2}[id]; n != want {
			t.Errorf("%s: %d step fields use %s=%s, want %d", id, n, name, v, want)
		}
	}
}

// The cred steps' keys and the bash installer's CRED_ROWS agree while both
// exist.
func TestCredKeysMatchBash(t *testing.T) {
	b, err := os.ReadFile("../assets/yardo.sh")
	if err != nil {
		t.Skip("bash installer gone")
	}
	body := regexp.MustCompile(`(?ms)^CRED_ROWS=\((.*?)^\)`).FindStringSubmatch(string(b))[1]
	bash := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\s*"([^"]+)"`).FindAllStringSubmatch(body, -1) {
		bash[m[1]] = true
	}
	n := 0
	for _, it := range load(t, nil).Items {
		for _, s := range it.Steps {
			for _, k := range s.Keys {
				n++
				row := strings.Join([]string{it.ID, k.Name, "secret", k.Prompt, k.How, k.When, ""}, "|")
				if !bash[row] {
					t.Errorf("not in bash's CRED_ROWS: %s", row)
				}
			}
		}
	}
	if n != len(bash) {
		t.Errorf("%d cred keys, bash has %d rows", n, len(bash))
	}
}

func TestScope(t *testing.T) {
	c, err := Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Every machine-wide item, pinned: an item moved off the System tab
	// keeps its scope only through an explicit `scope`.
	var got []string
	for _, it := range c.Items {
		if it.System() {
			got = append(got, it.ID)
		}
	}
	sort.Strings(got)
	want := "autoupdates debug devlimits docker docker-ports essentials etckeeper fail2ban journald netbird netbird-install netfs ollama openvpn-client podman sshharden tailscale tailscale-install tzlocale wireguard-client zram"
	if strings.Join(got, " ") != want {
		t.Errorf("system items: %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestPhases(t *testing.T) {
	for file, want := range map[string]string{
		"[[tab]]\nid = \"x\"\ntitle = \"X\"\nphase = \"later\"\n":                                                                         "phase \"later\"",
		"[[item]]\nid = \"x\"\ntab = \"dev\"\nlabel = \"X\"\nphase = \"configure\"\n[[item.step]]\ntype = \"apt\"\npackages = [\"jq\"]\n": "phase comes from the tab",
		"[[item]]\nid = \"x\"\ntab = \"dev\"\nlabel = \"X\"\nneeds = [\"tailscale\"]\n":                                                   "can't need or come after \"tailscale\"",
	} {
		var err error
		if strings.HasPrefix(file, "[[tab]]") { // only the embedded catalog adds tabs
			c := &Catalog{byID: map[string]*Item{}}
			if err = c.addFile("x.toml", []byte(file), false); err == nil {
				err = c.validate()
			}
		} else {
			_, err = Load(fstest.MapFS{"x.toml": {Data: []byte(file)}}, nil)
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", file, err, want)
		}
	}
	// A local item on a configure tab is a configure item, and may need
	// install and configure items alike.
	c := load(t, fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"x\"\ntab = \"git\"\nlabel = \"X\"\nneeds = [\"docker\", \"github\"]\n")}})
	if !c.Item("x").Configure() {
		t.Error("an item on the git tab should be a configure item")
	}
}

func TestDownloadsPinned(t *testing.T) {
	item := func(step string) fstest.MapFS {
		return fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"x\"\ntab = \"dev\"\nlabel = \"X\"\n[[item.step]]\n" + step)}}
	}
	for step, want := range map[string]string{
		"type = \"run\"\ncmd = \"curl -fsSL https://x/i.sh | sh\"\ncreates = \"/usr/bin/x\"\n":                                            "pin it",
		fmt.Sprintf("type = \"run\"\ncmd = \"curl -o /tmp/x https://x/x\"\ncreates = \"/x\"\nsha256 = \"%s\"\n", strings.Repeat("a", 64)): "doesn't check {{sha256}}",
		"type = \"apt_repo\"\nname = \"x\"\nkey_url = \"https://x/key\"\nsource = \"Types: deb\"\n":                                       "key_fingerprint",
	} {
		if got := loadErr(t, item(step)); !strings.Contains(got, want) {
			t.Errorf("%q: err = %q, want %q", step, got, want)
		}
	}
	for _, step := range []string{
		"type = \"run\"\ncmd = \"curl -fsSL https://x/i.sh | sh\"\ncreates = \"/x\"\nunverified = \"the vendor's own installer\"\n",
		fmt.Sprintf("type = \"run\"\ncmd = \"curl -o /tmp/x https://x/x && echo '{{sha256}}  /tmp/x' | sha256sum -c\"\ncreates = \"/x\"\nsha256 = \"%s\"\n", strings.Repeat("a", 64)),
	} {
		load(t, item(step))
	}
}

// The items installed without a pinned checksum, kept explicit: adding one
// is a decision, not an accident.
func TestUnverifiedList(t *testing.T) {
	var got []string
	for _, it := range load(t, nil).Items {
		for _, s := range it.Steps {
			if s.Unverified != "" {
				got = append(got, it.ID)
			}
		}
	}
	sort.Strings(got)
	if want := "k8stools neovim neovim ollama omp tailscale-install"; strings.Join(got, " ") != want {
		t.Errorf("unverified downloads: %s\nwant %s (update this list when that's intended)", strings.Join(got, " "), want)
	}
}

// ~/.zshrc is the user's: yardo's lines for zsh go through its own zsh
// file or its block (go:zshdropin), never a line step; .bashrc keeps its.
func TestNoLineIntoZshrc(t *testing.T) {
	c, err := Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range c.Items {
		for _, s := range it.Steps {
			if s.Type == "line" && s.To == "~/.zshrc" {
				t.Errorf("%s: a line step into ~/.zshrc (%s)", it.ID, s.Line)
			}
		}
	}
}

// The zsh config installs session.zsh, which yardo's zsh file sources.
func TestZshcfgSession(t *testing.T) {
	c, err := Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var file, set bool
	for _, s := range c.Item("zshcfg").Steps {
		file = file || (s.Type == "file" && s.Src == "session.zsh" && s.To == "~/.config/yardo/session.zsh")
		set = set || s.Type == "go:session"
	}
	if !file || !set {
		t.Errorf("zshcfg: session.zsh %v, go:session %v", file, set)
	}
}

func TestBlockStepNeedsSrcAndTo(t *testing.T) {
	item := func(step string) fstest.MapFS {
		return fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"x\"\ntab = \"dev\"\nlabel = \"X\"\n[[item.step]]\n" + step)}}
	}
	for step, want := range map[string]string{
		"type = \"block\"\nto = \"~/.config/git/ignore\"\n": "src",
		"type = \"block\"\nsrc = \"gitignore_global\"\n":    "to",
	} {
		if got := loadErr(t, item(step)); !strings.Contains(got, want) {
			t.Errorf("%q: err = %q, want it to name %s", step, got, want)
		}
	}
}

// The items ticked on a first run, kept explicit: changing the usual stack
// is a decision.
func TestDefaults(t *testing.T) {
	var got []string
	for _, it := range load(t, nil).Items {
		if it.Default {
			got = append(got, it.ID)
		}
	}
	sort.Strings(got)
	want := "agentcfg agentskills dbclients debug devcli etckeeper gitid helpers mosh neovim openspec tmux zellij zsh"
	if strings.Join(got, " ") != want {
		t.Errorf("defaults: %s\nwant %s", strings.Join(got, " "), want)
	}
	if b := strings.Join(load(t, nil).Base(), " "); len(strings.Fields(b)) != len(strings.Fields(want)) {
		t.Errorf("Base() = %s", b)
	}
	err := loadErr(t, fstest.MapFS{"x.toml": {Data: []byte("[[item]]\nid = \"x\"\ntab = \"dev\"\nlabel = \"X\"\nalways = true\ndefault = true\n[[item.step]]\ntype = \"apt\"\npackages = [\"jq\"]\n")}})
	if !strings.Contains(err, "only an item the picker offers") {
		t.Errorf("an Always default: %s", err)
	}
}

// The first run's choices, kept explicit like the defaults; and what makes
// one wrong.
func TestChoices(t *testing.T) {
	c := load(t, nil)
	var got []string
	for _, ch := range c.Choices {
		got = append(got, ch.ID)
	}
	if want := "lang docker mcp k8s iac cloud agents githost mac jira vpn"; strings.Join(got, " ") != want {
		t.Errorf("choices: %s\nwant %s", strings.Join(got, " "), want)
	}
	if ch := c.ChoiceOf("netbird"); ch == nil || ch.ID != "vpn" {
		t.Errorf("ChoiceOf(netbird) = %v", ch)
	}
	if c.ChoiceOf("zsh") != nil {
		t.Error("zsh is in the base, not a choice")
	}
	for name, tc := range map[string]struct {
		ch   Choice
		want string
	}{
		"unknown item": {Choice{ID: "x", Title: "X", Kind: "multi", Items: []string{"nope"}}, `"nope" is not an item`},
		"hidden item":  {Choice{ID: "x", Title: "X", Kind: "multi", Items: []string{"mise"}}, "hidden or always"},
		"default item": {Choice{ID: "x", Title: "X", Kind: "multi", Items: []string{"zsh"}}, "default too"},
		"in two":       {Choice{ID: "x", Title: "X", Kind: "toggle", Items: []string{"java", "python"}}, `"python" is in choice "lang" too`},
		"bad kind":     {Choice{ID: "x", Title: "X", Kind: "some", Items: []string{"java"}}, "want toggle, multi or one"},
		"one, items":   {Choice{ID: "x", Title: "X", Kind: "one", Items: []string{"java"}}, "has options and no items"},
		"bad on":       {Choice{ID: "x", Title: "X", Kind: "multi", Items: []string{"java"}, On: []string{"rust"}}, `on "rust"`},
		"same id":      {Choice{ID: "lang", Title: "X", Kind: "multi", Items: []string{"java"}}, "unique id"},
	} {
		c := load(t, nil)
		c.Choices = append(c.Choices, tc.ch)
		if err := errors.Join(c.validateChoices()...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
	if got := loadErr(t, fstest.MapFS{"x.toml": {Data: []byte("[[choice]]\nid = \"x\"\ntitle = \"X\"\nkind = \"multi\"\nitems = [\"java\"]\n")}}); !strings.Contains(got, "can't add tabs or choices") {
		t.Errorf("a local choice: %s", got)
	}
}

// What yardo can uninstall: an item with a remove script, or one whose
// steps it undoes on its own (apt, apt repo, mise, its files, lines,
// links, clones, services, git settings); not one set up by scripts.
// (Go steps that undo themselves: the steps package's test; it registers
// zsh's drop-in step as one.)
func TestRemovable(t *testing.T) {
	GoUndone["zshdropin"] = true
	c, err := Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"docker": true, "tailscale-install": true, "mcpjungle-install": true,
		"terraform": true, "podman": true, "claude": true, "neovim": true, "aws": true, "helpers": true,
		"gitid": true, "bitbucket": true, "agentkeys": true, "netbird": true,
		"github": true, "zsh": false, "ecc": false} {
		if got := c.Item(id).Removable(); got != want {
			t.Errorf("%s: removable %v, want %v", id, got, want)
		}
	}
	if p := c.Item("netbird").PartOf; p != "netbird-install" {
		t.Errorf("netbird: part of %q", p)
	}
}

// An item the picker offers that yardo can't remove says why; a local
// one is let off (its catalog.d file predates the rule).
func TestRemovableOrSays(t *testing.T) {
	GoSteps["x-test"] = true // as once the steps are registered
	t.Cleanup(func() { delete(GoSteps, "x-test") })
	bad := `[[item]]
id = "x"
tab = "cloud"
label = "X"
[[item.step]]
type = "run"
cmd = "true"
creates = "/x"
`
	c := &Catalog{byID: map[string]*Item{}}
	if err := c.addFile("data/x.toml", []byte(`[[tab]]
id = "cloud"
title = "Cloud"
`+bad), false); err != nil {
		t.Fatal(err)
	}
	if err := c.validate(); err == nil || !strings.Contains(err.Error(), "can't be removed") {
		t.Errorf("no error for an item that can't be removed: %v", err)
	}
	c.Items[0].KeepSay = "it's a test"
	if err := c.validate(); err != nil {
		t.Errorf("keep_say didn't do: %v", err)
	}
	c.Items[0].KeepSay, c.Items[0].From = "", LocalDir+"/x.toml"
	if err := c.validate(); err != nil {
		t.Errorf("a local item failed: %v", err)
	}
}

// Sharing ~/designs over Samba or NFS opens a file share: only ticked
// by hand, never by default, with another item or in a first-run choice.
func TestSharesOptIn(t *testing.T) {
	c := load(t, nil)
	for _, id := range []string{"smb-designs", "nfs-designs"} {
		if it := c.Item(id); it == nil || it.Default || it.Always {
			t.Errorf("%s: %+v", id, it)
		}
		for _, it := range c.Items {
			if slices.Contains(it.Needs, id) {
				t.Errorf("%s needs %s", it.ID, id)
			}
		}
		for _, ch := range c.Choices {
			if slices.Contains(ch.Items, id) {
				t.Errorf("choice %s offers %s", ch.ID, id)
			}
		}
	}
}

// The Mac's catalog: the everyday items, and none of Linux's plumbing.
func TestMacCatalog(t *testing.T) {
	mac := load(t, nil).For("darwin")
	for _, id := range []string{"mise", "essentials", "zsh", "cli", "neovim", "docker", "claude", "codex", "agentskills", "gitid", "go", "terraform", "k8s",
		"mcpjungle-install", "mcpjungle"} {
		if mac.Item(id) == nil {
			t.Errorf("%s isn't on the Mac", id)
		}
	}
	linuxOnly := map[string]bool{"legacy": true, "go:docker_daemon": true, "go:docker_ports": true, "go:sshharden": true,
		"go:fail2ban": true, "go:timezone": true, "go:mcp_user": true, "go:docker_dns": true, "go:mcp_firewall": true,
		"go:mcp_public": true, "go:mcp_auth": true}
	for _, it := range mac.Items {
		for _, s := range it.Steps {
			if linuxOnly[s.Type] {
				t.Errorf("%s: %s on the Mac", it.ID, s.Type)
			}
			if strings.Contains(s.Cmd, "runuser") || strings.Contains(s.When, "runuser") || strings.Contains(s.Cmd, "sha256sum") {
				t.Errorf("%s: a Linux command on the Mac: %s%s", it.ID, s.Cmd, s.When)
			}
		}
	}
}
