package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/plan"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// What the board queued becomes the run's choices: picks added and
// removed (removed ones dropped), extra mise tools, access settings.
func TestFromBoard(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{User: "ada", Picks: []string{"zsh", "tmux"}, MiseExtra: []string{"starship"}, TZ: "UTC"}
	k := &asker{cat: cat, a: a, out: io.Discard, installed: func(string) bool { return false }}
	c, err := k.fromBoard(context.Background(), ui.BoardResult{Kind: ui.BoardApply,
		Adds:     []string{"terraform", "mise:pulumi"},
		Forgets:  []string{"tmux", "mise:starship"},
		Settings: map[string]string{"mcp": "vpn", "ports": "all", "accent": "pistachio"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.picks, []string{"zsh", "terraform"}) || !slices.Equal(c.dropped, []string{"tmux"}) || !slices.Equal(c.miseExtra, []string{"pulumi"}) {
		t.Errorf("picks %v dropped %v extra %v", c.picks, c.dropped, c.miseExtra)
	}
	if a.MCPListen != "vpn" || !k.listenSet || a.DockerPorts != "" || a.Accent != "pistachio" {
		t.Errorf("settings: mcp %q ports %q", a.MCPListen, a.DockerPorts)
	}
	if len(c.items) == 0 || !slices.ContainsFunc(c.items, func(it *catalog.Item) bool { return it.ID == "terraform" }) {
		t.Errorf("items = %v", c.items)
	}
}

// Container ports is the docker-ports pick: everywhere drops it (not asked
// back to VPN), VPN or local picks it without asking.
func TestBoardDockerPorts(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		picks       []string
		saved, set  string
		want        string
		wantPick    bool
		wantDropped bool
	}{
		{[]string{"docker", "docker-ports"}, "vpn", "all", "", false, true},
		{[]string{"docker"}, "", "local", "local", true, false},
		{[]string{"docker", "docker-ports"}, "vpn", "local", "local", true, false},
	} {
		a := &answers.Answers{User: "ada", Picks: tc.picks, DockerPorts: tc.saved, TZ: "UTC"}
		k := &asker{cat: cat, a: a, out: io.Discard, installed: func(string) bool { return false }}
		c, err := k.fromBoard(context.Background(), ui.BoardResult{Kind: ui.BoardApply, Settings: map[string]string{"ports": tc.set}}, false)
		if err != nil {
			t.Fatalf("%s: %v", tc.set, err)
		}
		if a.DockerPorts != tc.want || slices.Contains(c.picks, "docker-ports") != tc.wantPick || slices.Contains(c.dropped, "docker-ports") != tc.wantDropped {
			t.Errorf("%s from %q: ports %q picks %v dropped %v", tc.set, tc.saved, a.DockerPorts, c.picks, c.dropped)
		}
	}
}

// The review shows the answers the questions took: the git name, which
// keys were given (never the key).
func TestReviewAnswers(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{User: "ada", TZ: "Europe/Berlin", Git: answers.Git{Name: "Ada Lovelace", Email: "ada@example.com"}}
	var out bytes.Buffer
	k := &asker{cat: cat, a: a, out: &out, installed: func(string) bool { return false }}
	c := k.boardChoices(ui.BoardResult{Adds: []string{"zsh", "gitid"}})
	if c.items, err = plan.Resolve(cat, c.picks, false); err != nil {
		t.Fatal(err)
	}
	c.secrets.Cred["agentkeys ANTHROPIC_API_KEY"] = "sk-ant-secret"
	k.review(c, "Install", "Quit")
	v := out.String()
	for _, want := range []string{"Git: Ada Lovelace <ada@example.com>", "Timezone: Europe/Berlin", "Prompt: Powerlevel10k", "Keys given: ANTHROPIC_API_KEY"} {
		if !strings.Contains(v, want) {
			t.Errorf("review lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "sk-ant-secret") {
		t.Errorf("the key shows:\n%s", v)
	}
}

// A first run: the choices, the questions, then the review; Install is
// ready to run, with nothing more to ask.
func TestFirstRunOrder(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &answers.Answers{User: "ada", TZ: "UTC", Git: answers.Git{Name: "Ada", Email: "ada@x"}}
	var order []string
	k := &asker{cat: cat, a: a, out: io.Discard, installed: func(string) bool { return false },
		pickChoices: func(qs []*ui.Question) (*choiceRun, error) {
			order = append(order, "choices")
			return &choiceRun{prompt: "starship", adds: []string{"go"}}, nil
		},
		reviewOf: func(c *choices, options ...string) string {
			order = append(order, "review:"+strings.Join(options, ","))
			return "Install"
		}}
	c, adds, pick, err := k.firstRun(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(order, " ") != "choices review:Install,Customize…,Quit" || pick != "Install" || !slices.Equal(adds, []string{"go"}) || a.Prompt != "starship" {
		t.Errorf("order %v pick %q adds %v prompt %q", order, pick, adds, a.Prompt)
	}
	if c == nil || len(c.items) == 0 || !slices.Contains(c.picks, "go") {
		t.Errorf("choices: %+v", c)
	}
	// Customize… after git was asked, then more on the board: git isn't
	// asked again (here, asking would fail: no terminal).
	k.asked = []string{"gitid", "go"}
	c2, err := k.fromBoard(context.Background(), ui.BoardResult{Kind: ui.BoardApply, Adds: []string{"gitid", "go", "java"}}, true)
	if err != nil || !slices.Contains(c2.picks, "java") {
		t.Errorf("customize: %v, %v", c2, err)
	}
}

// Archify needs pages: it's in the plan (served, on Connection) without
// being picked itself.
func TestPlannedNeeds(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	has := planned(cat, &answers.Answers{Picks: []string{"archify"}})
	if !has("pages") || !has("archify") {
		t.Error("archify's pages isn't in the plan")
	}
	if planned(cat, &answers.Answers{Picks: []string{"zsh"}})("pages") {
		t.Error("pages in the plan without archify or pages")
	}
	if !planned(cat, &answers.Answers{Picks: []string{"pages", "no-such-item"}})("pages") {
		t.Error("unresolvable picks: not the picks")
	}
}

// Guided, shift+tab asks the last step that showed a prompt again (not a
// skipped one), and from the first goes back out; esc asks whether to
// quit, and Keep going asks the same step again.
func TestRunStepsGuided(t *testing.T) {
	shown := 0
	var order []string
	var replies []error
	step := func(name string, prompt bool) qstep {
		return qstep{func() bool { return true }, func() error {
			order = append(order, name)
			if prompt {
				shown++
			}
			if len(replies) == 0 {
				return nil
			}
			err := replies[0]
			replies = replies[1:]
			return err
		}}
	}
	var quit []string
	k := &asker{prompts: func() int { return shown }, choose: func(title string, opts []string, _ string) (string, error) {
		quit = append(quit, title)
		return opts[1], nil // Keep going
	}}
	steps := []qstep{step("a", true), step("skipped", false), step("b", true), step("c", true)}
	// a ok, skipped, b ok, c back → b again (not skipped), back → a, esc
	// (kept going) → a, then all through.
	replies = []error{nil, nil, nil, ui.ErrBack, ui.ErrBack, ui.ErrQuit}
	if err := k.runSteps(steps, true); err != nil {
		t.Fatal(err)
	}
	if want := "a skipped b c b a a skipped b c"; strings.Join(order, " ") != want || len(quit) != 1 || quit[0] != "Quit setup?" {
		t.Errorf("order %v, want %s; quit asked %v", order, want, quit)
	}
	order, replies = nil, []error{ui.ErrBack}
	if err := k.runSteps(steps, true); !errors.Is(err, ui.ErrBack) {
		t.Errorf("back from the first: %v", err)
	}
	// Not guided (the board's questions): esc quits, nothing asked.
	quit, replies = nil, []error{ui.ErrQuit}
	if err := k.runSteps(steps, false); !errors.Is(err, ui.ErrQuit) || len(quit) != 0 {
		t.Errorf("unguided esc: %v, asked %v", err, quit)
	}
}

// The review is three blocks: Install, Configure (each counted, the
// always-on items one line), then the answers, whether the agents use
// the gateway too.
func TestReviewBlocks(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	a := &answers.Answers{User: "ada", TZ: "UTC", MCPListen: "vpn", MCPPort: 8080, WireAgents: &yes, DockerPorts: "local"}
	var out bytes.Buffer
	k := &asker{cat: cat.For("linux"), a: a, out: &out, installed: func(string) bool { return false }}
	c := k.boardChoices(ui.BoardResult{Adds: append(cat.Base(), "docker", "docker-ports", "mcpjungle-install", "mcpjungle", "claude")})
	if c.items, err = plan.Resolve(k.cat, c.picks, false); err != nil {
		t.Fatal(err)
	}
	k.review(c, "Install", "Quit")
	v := out.String()
	for _, want := range []string{"\nInstall (", "\nConfigure (", "always-on system default", "\nYour answers\n",
		"Docker ports: reached from this machine only", "MCP gateway: port 8080, reached from this machine + VPNs", "MCP gateway in coding agents: yes"} {
		if !strings.Contains(v, want) {
			t.Errorf("review lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "Always:") {
		t.Errorf("the always-on items are listed:\n%s", v)
	}
}

// The git question says GitHub fills it in only when the plan logs in.
func TestGitDesc(t *testing.T) {
	if !strings.Contains(gitDesc(true), "GitHub") || strings.Contains(gitDesc(false), "GitHub") {
		t.Errorf("%q / %q", gitDesc(true), gitDesc(false))
	}
}

func TestFirstRunBackAtStartConfirms(t *testing.T) {
	cat, err := catalog.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	k := &asker{cat: cat, a: &answers.Answers{}, pickChoices: func([]*ui.Question) (*choiceRun, error) { return nil, ui.ErrBack },
		choose: func(_ string, _ []string, def string) (string, error) {
			if def != "Keep going" {
				t.Error("default should preserve work")
			}
			return "Quit", nil
		}}
	_, _, _, err = k.firstRun(context.Background())
	if !errors.Is(err, ui.ErrQuit) {
		t.Fatal(err)
	}
}
