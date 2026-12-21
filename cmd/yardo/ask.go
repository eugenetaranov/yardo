package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os/exec"
	"os/user"
	"slices"
	"strings"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/creds"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/paths"
	"github.com/eugenetaranov/yardo/internal/plan"
	"github.com/eugenetaranov/yardo/internal/profile"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// choices is what one interactive run picked and typed.
type choices struct {
	picks, miseExtra, mcpServers []string
	// dropped are saved picks unticked this time: no longer re-applied.
	dropped []string
	items   []*catalog.Item
	secrets *creds.Secrets
}

// asker runs the prompts. Its hooks are seams for tests.
type asker struct {
	cat *catalog.Catalog
	// promptSet: the choices picked the prompt already.
	promptSet bool
	a         *answers.Answers
	share     string
	out       io.Writer
	// installed reports whether a tool is on the user's PATH.
	installed func(tool string) bool
	// profile: the answers already hold the profiles' picks; review them
	// instead of opening the picker. dropped are the picks they dropped.
	profile bool
	dropped []string
	// port is the MCPJungle port the user would get.
	port func() int
	// listenSet: the board set the gateway's access (don't ask it again).
	listenSet bool
	// portsSet: the board set where containers' ports are reached from.
	portsSet bool
	// edit, mcpSync and cleanup are seams: opening a server's env now
	// (false: it has none yet), mcp-sync (rename, remove) run as its
	// owner, and removing the orphaned MCP containers (how many).
	edit    func(name string) (bool, error)
	mcpSync func(args ...string) error
	cleanup func() (int, error)
	// MCP defaults when starting from Accounts. The user still confirms the choice.
	mcpAccount, mcpKubeconfig string
	// awsPick, kubePick and mcpEnv are seams too: askAWS's and askKube's
	// picks (ok false: its settings open instead), and setting keys in a
	// server's env.
	awsPick  func(name string) (awsChoice, bool, error)
	kubePick func(name string) (kubeChoice, bool, error)
	mcpEnv   func(name string, kv [][2]string) error
	// form and envRead stand in for a server's settings form (ui.Form)
	// and reading its env file.
	form    func(title, intro string, fields []*ui.Field) error
	envRead func(name string) ([]byte, error)
	// choose, password and home are seams for the git hosts' key pages:
	// ui.Choose, ui.Password, and the user's home (homeOf).
	choose   func(title string, opts []string, sel string) (string, error)
	password func(title, placeholder string) (string, error)
	// text and many stand in for typing a line and picking several.
	text func(title, desc string) (string, error)
	many func(title string, opts, picked []string) ([]string, error)
	// held stands in for a held add-on's Review screen (ui.ReviewScreen).
	held func(by ui.Reviewer, kind, name string) (ui.ReviewEnd, error)
	home string
	// asked are the first run's choices whose questions were asked (before
	// its review), and secrets what they typed: Customize… then asks only
	// what the board adds.
	asked   []string
	secrets *creds.Secrets
	// pickChoices and reviewOf are seams: the choices screen, and the
	// review's answer (askChoices and review).
	pickChoices func(qs []*ui.Question) (*choiceRun, error)
	reviewOf    func(c *choices, options ...string) string
	// prompts stands in for ui.Asked: how many prompts were shown.
	prompts func() int
}

// pickFirst asks the first run's choices.
func (k *asker) pickFirst(qs []*ui.Question, preset *string) (*choiceRun, error) {
	if k.pickChoices != nil {
		return k.pickChoices(qs)
	}
	return askChoices(k.cat, k.a, qs, preset)
}

// reviewer shows the review and asks which of options.
func (k *asker) reviewer(c *choices, options ...string) (string, error) {
	if k.reviewOf != nil {
		return k.reviewOf(c, options...), nil
	}
	return k.reviewAsk(c, options...)
}

// ask is a run with profiles: their picks, reviewed, and what they can't
// hold asked. (Without profiles, the board picks: see fromBoard.)
func (k *asker) ask(ctx context.Context) (*choices, error) {
	c, err := k.fromProfile(ctx)
	if err != nil || c == nil {
		return c, err
	}
	if k.review(c, "Install", "Quit") != "Install" {
		return nil, ui.ErrQuit
	}
	return c, nil
}

// fromBoard turns what the board queued into this run's choices, then
// asks what the new items need: on a first run, all of it, but what the
// first review's choices (k.asked) were asked already.
func (k *asker) fromBoard(ctx context.Context, res ui.BoardResult, first bool) (*choices, error) {
	saved := append(slices.Clone(k.a.Picks), k.asked...)
	c := k.boardChoices(res)
	if len(k.asked) > 0 {
		first = false
	}
	if err := k.questions(ctx, c, first, saved); err != nil {
		return nil, err
	}
	if k.secrets != nil {
		c.secrets.Merge(k.secrets)
	}
	return c, nil
}

// firstRun is a first run's questions, all before its review: the
// choices (one screen), every question they need, then the review, which
// says what they set. pick is the review's answer: Install (c is ready
// to run, nothing more to ask), Customize… (the board, with adds queued)
// or Quit. Every prompt is guided: shift+tab goes back one (from the
// first question, to the choices, their ticks kept), as does Esc. Ctrl+C asks whether to
// quit.
func (k *asker) firstRun(ctx context.Context) (c *choices, adds []string, pick string, err error) {
	defer ui.SetupDraft()()
	preset := standardSetup
	qs := choiceQuestions(k.cat, k.a)
	for {
		r, err := k.pickFirst(qs, &preset)
		if errors.Is(err, ui.ErrBack) || errors.Is(err, ui.ErrQuit) {
			if k.quitSetup() {
				return nil, nil, "", ui.ErrQuit
			}
			continue
		} else if err != nil {
			return nil, nil, "", err
		}
		k.a.Prompt, k.promptSet = r.prompt, true
		c = k.boardChoices(ui.BoardResult{Adds: r.adds})
		fmt.Fprintln(k.out, "2 of 3 · A few questions")
		steps, err := k.questionSteps(c, true, nil)
		if err != nil {
			return nil, nil, "", err
		}
		steps = append(steps, qstep{func() bool { return true }, func() (err error) {
			fmt.Fprintln(k.out, "3 of 3 · Review")
			pick, err = k.reviewer(c, "Install", "Customize…", "Quit")
			return err
		}})
		err = k.runSteps(steps, true)
		if errors.Is(err, ui.ErrBack) {
			continue
		}
		if err != nil {
			return nil, nil, "", err
		}
		return c, slices.Clone(c.picks), pick, nil
	}
}

// quitSetup asks whether the user meant to quit the first run: true quits.
func (k *asker) quitSetup() bool {
	defer ui.Guided(ui.Guided(false))
	const quit = "Quit"
	if k.choose != nil {
		ch, err := k.choose("Quit setup?", []string{quit, "Keep going"}, "Keep going")
		return err == nil && ch == quit
	}
	ch, err := ui.ChooseNote("Quit setup?", "Nothing has been installed.", []string{quit, "Keep going"}, "Keep going")
	return err == nil && ch == quit
}

// boardChoices are this run's choices from what the board queued (picks
// added and removed, extra mise tools, access settings), nothing asked.
func (k *asker) boardChoices(res ui.BoardResult) *choices {
	saved := slices.Clone(k.a.Picks)
	picks := slices.DeleteFunc(slices.Clone(saved), func(id string) bool { return slices.Contains(res.Forgets, id) })
	extras := slices.DeleteFunc(slices.Clone(k.a.MiseExtra), func(t string) bool { return slices.Contains(res.Forgets, "mise:"+t) })
	var dropped []string
	for _, id := range res.Forgets {
		if !strings.HasPrefix(id, "mise:") {
			dropped = append(dropped, id)
		}
	}
	for _, id := range res.Adds {
		if t, ok := strings.CutPrefix(id, "mise:"); ok {
			extras = append(extras, t)
		} else {
			picks = append(picks, id)
		}
	}
	for key, v := range res.Settings {
		switch key {
		case "mcp":
			k.a.MCPListen = v
			k.listenSet = true
		case "ports":
			// The setting is the docker-ports pick: everywhere drops it (its
			// question, asked for a pick with no answer, would set it back),
			// VPN or local picks it.
			k.a.DockerPorts = strings.TrimPrefix(v, "all")
			k.portsSet = true
			if k.a.DockerPorts == "" {
				if slices.Contains(picks, "docker-ports") {
					picks = slices.DeleteFunc(picks, func(id string) bool { return id == "docker-ports" })
					dropped = append(dropped, "docker-ports")
				}
			} else if !slices.Contains(picks, "docker-ports") {
				picks = append(picks, "docker-ports")
			}
		case "accent":
			k.a.Accent = v
		case "theme":
			k.a.Theme = v
		case "sshnew":
			k.a.SSHAcceptNew = map[string]string{"on": "on"}[v]
		}
	}
	return &choices{secrets: creds.New(), picks: picks, miseExtra: extras, dropped: dropped}
}

// change asks the question for key (see changes) again, for an item
// already set up; the secrets are what it typed (an MCP server's keys).
func (k *asker) change(ctx context.Context, key string) (*creds.Secrets, error) {
	c := &choices{secrets: creds.New(), picks: k.a.Picks, miseExtra: k.a.MiseExtra}
	var err error
	switch key {
	case "git":
		err = k.askGit(planned(k.cat, k.a)("github"))
	case "prompt":
		err = k.askPrompt()
	case "dotfiles":
		err = k.askDotfiles()
	case "key:github", "key:gitlab", "key:bitbucket":
		err = k.askGitKey(c, strings.TrimPrefix(key, "key:"))
	default:
		err = fmt.Errorf("nothing to change for %q", key)
	}
	return c.secrets, err
}

// qstep is one of questions': asked when when says so.
type qstep struct {
	when func() bool
	ask  func() error
}

// questions asks every text prompt in one place, for c's picks: what's
// new since saved (all of it on a first run), plus what every plan needs.
func (k *asker) questions(ctx context.Context, c *choices, first bool, saved []string) error {
	steps, err := k.questionSteps(c, first, saved)
	if err != nil {
		return err
	}
	return k.runSteps(steps, false)
}

// runSteps asks steps in order. Guided, shift+tab asks the last one that
// showed a prompt again (ErrBack from the first), and Ctrl+C asks whether to
// quit, then asks the same one again.
func (k *asker) runSteps(qs []qstep, guided bool) error {
	count := k.prompts
	if count == nil {
		count = ui.Asked
	}
	var shown []int
	again := -1 // gone back to: asked whatever its when says
	for i := 0; i < len(qs); {
		n := count()
		var err error
		if i == again || qs[i].when() {
			err = qs[i].ask()
		}
		switch {
		case guided && errors.Is(err, ui.ErrBack):
			if len(shown) == 0 {
				return err
			}
			i, again = shown[len(shown)-1], shown[len(shown)-1]
			shown = shown[:len(shown)-1]
			continue
		case guided && errors.Is(err, ui.ErrQuit):
			if k.quitSetup() {
				return err
			}
			continue
		case err != nil:
			return err
		}
		if count() != n {
			shown = append(shown, i)
		}
		i++
	}
	return nil
}

// questionSteps are questions', for c's picks.
func (k *asker) questionSteps(c *choices, first bool, saved []string) ([]qstep, error) {
	var err error
	if c.items, err = plan.Resolve(k.cat, c.picks, len(c.miseExtra) > 0); err != nil {
		return nil, err
	}
	// Questions are for what's new: picks re-applied keep their answers.
	has := planHas(c.items)
	isNew := has
	if !first {
		var added []string
		for _, id := range c.picks {
			if !slices.Contains(saved, id) {
				added = append(added, id)
			}
		}
		newItems, err := plan.Resolve(k.cat, added, false)
		if err != nil {
			return nil, err
		}
		isNew = planHas(newItems)
	}
	askZone := has("tzlocale") && k.a.TZ == ""

	on := func(id string) func() bool { return func() bool { return isNew(id) } }
	qs := []qstep{
		{on("gitid"), func() error { return k.askGitName(has("github")) }},
		{on("gitid"), func() error { return k.askGitEmail(has("github")) }},
		{func() bool { return isNew("zsh") && !k.promptSet }, k.askPrompt},
		// Every plan has tzlocale: asked once.
		{func() bool { return askZone }, k.askTZ},
		{func() bool { return isNew("mcpjungle-install") && !k.listenSet }, k.askMCPListen},
		{func() bool {
			return has("mcpjungle-install") && k.a.MCPListen == "public" && (isNew("mcpjungle-install") && !k.listenSet || !steps.ValidDomain(k.a.MCPDomain))
		}, k.askMCPDomain},
		{func() bool {
			return (isNew("docker-ports") && !k.portsSet) || (has("docker-ports") && k.a.DockerPorts == "")
		}, func() error {
			if err := k.askDockerPorts(); err != nil {
				return err
			}
			// Everywhere is no limit: the item goes, as on the board (and
			// comes back when asked again).
			c.picks = slices.DeleteFunc(c.picks, func(id string) bool { return id == "docker-ports" })
			if k.a.DockerPorts != "" {
				c.picks = append(c.picks, "docker-ports")
			}
			items, err := plan.Resolve(k.cat, c.picks, len(c.miseExtra) > 0)
			c.items = slices.DeleteFunc(items, func(it *catalog.Item) bool { return it.ID == "docker-ports" && k.a.DockerPorts == "" })
			return err
		}},
		// The servers themselves are the menu's (MCP servers), not asked here.
		{func() bool { return has("mcpjungle") && (isNew("mcpjungle") || k.a.WireAgents == nil) }, func() error { return k.askWire(has) }},
		{on("dotfiles"), k.askDotfiles},
	}
	qs = append(qs, k.secretSteps(c, isNew)...)
	// Each new git host's key (after the GitLab host).
	for _, id := range answers.GitProviders {
		qs = append(qs, qstep{on(id), func() error { return k.askGitKey(c, id) }})
	}
	return qs, nil
}

// fromProfile plans the profiles' picks (already in the answers) and asks
// only what a profile can't hold: secrets, and settings it left unset.
func (k *asker) fromProfile(ctx context.Context) (*choices, error) {
	a := k.a
	c := &choices{secrets: creds.New(), miseExtra: a.MiseExtra, mcpServers: a.MCPServers}
	var err error
	if c.items, err = plan.Resolve(k.cat, a.Picks, len(a.MiseExtra) > 0); err != nil {
		return nil, err
	}
	if len(c.items) == 0 {
		fmt.Fprintln(k.out, "The profiles pick nothing.")
		return nil, nil
	}
	has := planHas(c.items)
	if has("gitid") && a.Git.Name+a.Git.Email == "" {
		if err := k.askGit(has("github")); err != nil {
			return nil, err
		}
	}
	if has("tzlocale") && a.TZ == "" {
		if err := k.askTZ(); err != nil {
			return nil, err
		}
	}
	return c, k.runSteps(k.secretSteps(c, has), false)
}

// uiTabs are the picker's tabs: a group's tabs become one tab, named
// after the group, with them as its sections.
func uiTabs(tabs []catalog.Tab) []ui.Tab {
	var out []ui.Tab
	for _, t := range tabs {
		if t.Group == "" {
			out = append(out, ui.Tab{ID: t.ID, Title: t.Title})
			continue
		}
		i := slices.IndexFunc(out, func(u ui.Tab) bool { return u.ID == "group:"+t.Group })
		if i < 0 {
			out = append(out, ui.Tab{ID: "group:" + t.Group, Title: t.Group})
			i = len(out) - 1
		}
		out[i].Sections = append(out[i].Sections, ui.Tab{ID: t.ID, Title: t.Title})
	}
	return out
}

// planned reports whether an id is in a's plan: picked, or needed by a
// pick (archify brings pages); just the picks when they don't resolve.
func planned(cat *catalog.Catalog, a *answers.Answers) func(string) bool {
	items, err := plan.Resolve(cat, a.Picks, len(a.MiseExtra) > 0)
	if err != nil {
		return func(id string) bool { return slices.Contains(a.Picks, id) }
	}
	return planHas(items)
}

// planHas reports whether an id is in the plan.
func planHas(items []*catalog.Item) func(string) bool {
	picks := fmt.Sprintf(" %s ", strings.Join(plan.IDs(items), " "))
	return func(id string) bool { return strings.Contains(picks, fmt.Sprintf(" %s ", id)) }
}

// askUser asks which user to set up, offering to create a missing one.
func askUser(def string) (string, error) {
	u, err := ui.Input("Set up for which user?", "", def)
	if err != nil {
		return "", err
	}
	if _, err := user.Lookup(u); err != nil {
		if !profile.ValidUser(u) {
			return "", fmt.Errorf("user %q does not exist", u)
		}
		yes, err := ui.Confirm(fmt.Sprintf("User %s does not exist. Create it?", u), "Like the VM's first user: passwordless sudo and the same groups.", false)
		if err != nil {
			return "", err
		}
		if !yes {
			return "", fmt.Errorf("user %q does not exist", u)
		}
	}
	return u, nil
}

// Each credential gets its own navigation step. Only submit a password
// once the user advances, so going back cannot erase their previous answer.
func (k *asker) secretSteps(c *choices, has func(string) bool) []qstep {
	always := func() bool { return true }
	var qs []qstep
	if has("gitlab") {
		qs = append(qs, qstep{always, k.askGitLab})
	}
	for _, it := range k.cat.Items {
		if !has(it.ID) {
			continue
		}
		for _, step := range it.Steps {
			if step.Type != "cred" {
				continue
			}
			for _, key := range step.Keys {
				if key.When != "" && !has(key.When) && !k.installed(key.When) {
					continue
				}
				qs = append(qs, qstep{always, func() error {
					fmt.Fprintf(k.out, "\n%s · Leave empty to fill in later.\n", it.Label)
					id := it.ID + " " + key.Name
					v, err := ui.SetupPassword(id, key.Prompt, "")
					if err == nil {
						c.secrets.Cred[id] = v
					}
					return err
				}})
			}
		}
	}
	if has("tailscale") {
		qs = append(qs, qstep{func() bool { return exec.Command("tailscale", "status").Run() != nil }, func() error {
			v, err := ui.SetupPassword("tailscale", "Tailscale auth key (empty to run sudo tailscale up later)", "tskey-auth-…")
			if err == nil {
				c.secrets.TSAuthKey = v
			}
			return err
		}})
	}
	if has("netbird") {
		qs = append(qs, qstep{func() bool { return !netbirdConnected() }, func() error {
			v, err := ui.SetupPassword("netbird", "NetBird setup key (empty to run sudo netbird up later)", "")
			if err == nil {
				c.secrets.NBSetupKey = v
				if v == "" {
					c.secrets.NBManagementURL = ""
				}
			}
			return err
		}}, qstep{func() bool { return c.secrets.NBSetupKey != "" }, func() error {
			v, err := ui.Input("NetBird management URL", "Empty for NetBird's cloud, or enter your self-hosted URL.", c.secrets.NBManagementURL)
			if err == nil {
				c.secrets.NBManagementURL = v
			}
			return err
		}})
	}
	return qs
}

// netbirdConnected reports whether NetBird is logged in to its management
// server already.
func netbirdConnected() bool {
	out, err := exec.Command("netbird", "status").Output()
	return err == nil && strings.Contains(string(out), "Management: Connected")
}

func (k *asker) gitConfig(key string) string {
	out, _ := steps.UserCmd(k.a.User, "git", "config", "--global", key).Output()
	return strings.TrimSpace(string(out))
}

// askGit asks the git identity; github: the plan has the GitHub login,
// which fills in what's left empty.
func (k *asker) askGit(github bool) error {
	if err := k.askGitName(github); err != nil {
		return err
	}
	return k.askGitEmail(github)
}

func gitDesc(github bool) string {
	if github {
		return "Leave empty to take it from your GitHub account after the gh login."
	}
	return "Used for your commits."
}

func (k *asker) askGitName(github bool) error {
	v, err := ui.Input("Git user.name", gitDesc(github), cmp.Or(k.gitConfig("user.name"), k.a.Git.Name))
	if err == nil {
		k.a.Git.Name = v
	}
	return err
}

func (k *asker) askGitEmail(github bool) error {
	v, err := ui.Input("Git user.email", gitDesc(github), cmp.Or(k.gitConfig("user.email"), k.a.Git.Email))
	if err == nil {
		k.a.Git.Email = v
	}
	return err
}

func (k *asker) askTZ() error {
	cur := k.a.TZ
	if cur == "" {
		out, _ := exec.Command("timedatectl", "show", "-p", "Timezone", "--value").Output()
		cur = strings.TrimSpace(string(out))
	}
	if cur == "" {
		cur = "Etc/UTC"
	}
	zones, _ := exec.Command("timedatectl", "list-timezones").Output()
	for {
		tz, err := ui.Input("Timezone (e.g. Europe/Berlin, America/New_York)", "", cur)
		if err != nil {
			return err
		}
		if len(zones) == 0 || strings.Contains("\n"+string(zones), fmt.Sprintf("\n%s\n", tz)) {
			k.a.TZ = tz
			return nil
		}
		fmt.Fprintf(k.out, "Unknown timezone %q.\n", tz)
		cur = tz
	}
}

// askPrompt asks which zsh prompt to set up.
func (k *asker) askPrompt() error {
	p10k, starship := promptP10k, promptStarship
	cur := p10k
	if k.a.Prompt == "starship" {
		cur = starship
	}
	ch, err := ui.Choose("zsh prompt", []string{p10k, starship}, cur)
	if err != nil {
		return err
	}
	k.a.Prompt = "p10k"
	if ch == starship {
		k.a.Prompt = "starship"
	}
	return nil
}

// askDotfiles asks for the dotfiles repo.
func (k *asker) askDotfiles() error {
	cur := k.a.Dotfiles
	for {
		v, err := ui.Input("Dotfiles repo (e.g. https://github.com/you/dotfiles or git@github.com:you/dotfiles)", "A private repo over SSH needs a key the VM can use (or ssh -A).", cur)
		if err != nil {
			return err
		}
		if err := answers.CheckRepo(v); err != nil {
			fmt.Fprintln(k.out, err)
			cur = v
			continue
		}
		k.a.Dotfiles = v
		return nil
	}
}

// askMCPListen asks where the gateway listens (its unit binds it).
func (k *asker) askMCPListen() error {
	one := ui.Reach["127.0.0.1"]
	vpn := ui.Reach["vpn"]
	pub := ui.Reach["public"]
	all := ui.Reach["0.0.0.0"]
	sel := map[string]string{"vpn": vpn, "tailscale": vpn, "public": pub, "0.0.0.0": all}[k.a.MCPListen]
	if sel == "" {
		sel = one
	}
	l, err := ui.ChooseNote("MCP gateway and ~/pages: who can reach them?",
		"Beyond this machine, clients need a token. VPNs: Tailscale, NetBird, WireGuard, OpenVPN. Plain HTTP: trusted networks only.",
		[]string{one, vpn, pub, all}, sel)
	if err != nil {
		return err
	}
	k.a.MCPListen = map[string]string{one: "127.0.0.1", vpn: "vpn", pub: "public", all: "0.0.0.0"}[l]
	return nil
}

// askMCPDomain asks the gateway's domain name, for "public".
func (k *asker) askMCPDomain() error {
	for {
		d, err := ui.Input("The MCP gateway's domain name (e.g. mcp.example.com)", "Its DNS must point at this machine, with TCP 80 and 443 open, for the certificate.", k.a.MCPDomain)
		if err != nil {
			return err
		}
		if d = strings.ToLower(strings.TrimSpace(d)); steps.ValidDomain(d) {
			k.a.MCPDomain = d
			return nil
		}
		fmt.Fprintf(k.out, "Not a domain name: %q\n", d)
	}
}

// askDockerPorts asks where containers' published ports can be reached
// from, besides this machine.
func (k *asker) askDockerPorts() error {
	all, vpn, local := ui.Reach["all"], ui.Reach["vpn"], ui.Reach["local"]
	sel := map[string]string{"vpn": vpn, "local": local}[k.a.DockerPorts]
	if sel == "" {
		sel = vpn
	}
	ch, err := ui.ChooseNote("Docker ports (docker run -p): who can reach them?",
		"Docker opens them to every network by default. VPNs: Tailscale, NetBird, WireGuard, OpenVPN. Change it later: Network › Who can reach this machine.",
		[]string{all, vpn, local}, sel)
	if err != nil {
		return err
	}
	k.a.DockerPorts = map[string]string{vpn: "vpn", local: "local"}[ch]
	return nil
}

// askWire asks whether to add the gateway to the coding agents (those in
// the plan or installed).
func (k *asker) askWire(has func(string) bool) error {
	agents := []string{"claude", "codex", "gemini", "opencode", "goose"}
	if !slices.ContainsFunc(agents, func(a string) bool { return has(a) || k.installed(a) }) {
		return nil
	}
	def := k.a.WireAgents == nil || *k.a.WireAgents
	yes, err := ui.Confirm(fmt.Sprintf("Add the MCPJungle gateway to %s's coding agents?", k.a.User),
		"Claude Code, Codex, Gemini CLI, OpenCode and Goose (those installed) can then use every MCP server registered in MCPJungle.", def)
	if err != nil {
		return err
	}
	k.a.WireAgents = &yes
	return nil
}

// askGitLab asks for the GitLab host (gitlab.com or your own).
func (k *asker) askGitLab() error {
	cur := k.a.GitLabHost()
	for {
		v, err := ui.Input("GitLab host (gitlab.com, or your own GitLab's host name)", "", cur)
		if err != nil {
			return err
		}
		v = strings.TrimSpace(v)
		if answers.ValidHost(v) {
			k.a.GitLab.Host = v
			if v == "gitlab.com" {
				k.a.GitLab.Host = ""
			}
			break
		}
		fmt.Fprintf(k.out, "Not a host name: %q\n", v)
		cur = v
	}
	return nil
}

// review shows the plan and what the profiles dropped, and asks which of
// options (Install first); esc is Quit.
func (k *asker) review(c *choices, options ...string) string {
	ch, err := k.reviewAsk(c, options...)
	if err != nil {
		return "Quit"
	}
	return ch
}

// reviewAsk is review, its prompt's error returned (back, quit).
func (k *asker) reviewAsk(c *choices, options ...string) (string, error) {
	if _, err := user.Lookup(k.a.User); err != nil {
		fmt.Fprintf(k.out, "\nFor user: %s (new account)\n", k.a.User)
	} else {
		fmt.Fprintf(k.out, "\nFor user: %s\n", k.a.User)
	}
	// Installing first, then configuring: the order the run takes.
	for _, conf := range []bool{false, true} {
		var picked []string
		always := 0
		for _, it := range c.items {
			switch {
			case it.Hidden() || (it.Configure() || it.Last) != conf:
			case it.Always:
				always++
			case conf && beforeApt(it):
				picked = append(picked, it.Label+" — applied first")
			default:
				picked = append(picked, it.Label)
			}
		}
		if !conf && len(c.miseExtra) > 0 {
			picked = append(picked, "Extra mise tools: "+strings.Join(c.miseExtra, " "))
		}
		fmt.Fprintf(k.out, "\n%s (%d)\n", map[bool]string{false: "Install", true: "Configure"}[conf], len(picked)+always)
		for _, l := range picked {
			fmt.Fprintf(k.out, "  ✓ %s\n", l)
		}
		if always > 0 {
			fmt.Fprintf(k.out, "  + %d always-on system default%s (see Tools › System)\n", always, map[bool]string{true: "s"}[always > 1])
		}
		if len(picked)+always == 0 {
			fmt.Fprintln(k.out, "  (nothing)")
		}
	}
	if lines := k.answered(c); len(lines) > 0 {
		fmt.Fprintln(k.out, "\nYour answers")
		for _, l := range lines {
			fmt.Fprintf(k.out, "  %s\n", l)
		}
	}
	listDropped(k.out, k.cat, k.dropped)
	note := ""
	if slices.Contains(options, "Customize…") {
		note = "Customize… opens the full tool list with these ticked."
	}
	return ui.ChooseNote("Install now?", note, options, options[0])
}

// answered are the review's lines for the answers c's questions took:
// the prompt, the timezone, git, Docker's ports, the gateway's address
// and whether the agents use it, the dotfiles repo, the git hosts' keys, and which keys were given (the
// names, never the values).
func (k *asker) answered(c *choices) []string {
	a, has := k.a, planHas(c.items)
	var out []string
	if has("zsh") {
		out = append(out, fmt.Sprintf("Prompt: %s%s", map[string]string{"starship": "Starship"}[a.Prompt], map[bool]string{true: "Powerlevel10k"}[a.Prompt != "starship"]))
	}
	if a.TZ != "" {
		out = append(out, "Timezone: "+a.TZ)
	}
	if a.Git.Name+a.Git.Email != "" {
		out = append(out, fmt.Sprintf("Git: %s <%s>", a.Git.Name, a.Git.Email))
	}
	// Everywhere drops the item, Docker stays.
	if has("docker-ports") || has("docker") && k.cat.Item("docker-ports") != nil {
		out = append(out, "Docker ports: reached from "+ui.Reach[a.DockerPorts])
	}
	if has("mcpjungle-install") {
		port := a.MCPPort
		if port == 0 && k.port != nil {
			port = k.port()
		}
		who := cmp.Or(ui.Reach[a.MCPListen], ui.Reach["local"])
		if a.MCPListen == "public" {
			who = "the internet, at " + a.MCPDomain
		}
		l := fmt.Sprintf("MCP gateway: port %d, reached from %s", port, who)
		if len(a.MCPServers) > 0 {
			l += " · servers: " + strings.Join(mcpNames(a.MCPServers), " ")
		}
		out = append(out, l)
	}
	if has("mcpjungle") && a.WireAgents != nil {
		out = append(out, "MCP gateway in coding agents: "+map[bool]string{true: "yes", false: "no"}[*a.WireAgents])
	}
	if a.Dotfiles != "" && has("dotfiles") {
		out = append(out, "Dotfiles: "+a.Dotfiles)
	}
	var hosts []string
	for _, id := range answers.GitProviders {
		g := a.GitHostOf(id)
		if !has(id) || g == nil || g.Key == "" {
			continue
		}
		key := g.Key
		if key == answers.NoKey {
			key = "no key here (your laptop's agent, or HTTPS)"
		}
		hosts = append(hosts, fmt.Sprintf("%s: %s", map[string]string{"github": "GitHub", "gitlab": "GitLab", "bitbucket": "Bitbucket"}[id], key))
	}
	if len(hosts) > 0 {
		out = append(out, "Git hosts' keys: "+strings.Join(hosts, " · "))
	}
	if c.secrets != nil {
		var given []string
		for _, k := range slices.Sorted(maps.Keys(c.secrets.Cred)) {
			if c.secrets.Cred[k] != "" {
				_, name, _ := strings.Cut(k, " ")
				given = append(given, name)
			}
		}
		for _, x := range []struct{ name, v string }{{"Tailscale auth key", c.secrets.TSAuthKey}, {"NetBird setup key", c.secrets.NBSetupKey}, {"GitHub token", c.secrets.GHToken}} {
			if x.v != "" {
				given = append(given, x.name)
			}
		}
		if len(given) > 0 {
			out = append(out, fmt.Sprintf("Keys given: %s (kept out of yardo's files)", strings.Join(given, ", ")))
		}
	}
	return out
}

// beforeApt reports whether the item is applied before anything installs
// (the CA bundle), wherever its phase puts it.
func beforeApt(it *catalog.Item) bool {
	for _, s := range it.Steps {
		if st, err := steps.New(it.ID, s); err == nil {
			if b, ok := st.(steps.BeforeApt); ok && b.BeforeApt() {
				return true
			}
		}
	}
	return false
}

func homeOf(name string) string { return paths.HomeOf(goos, name) }

// mcpNames are the picked servers' names (grafana:prod is grafana-prod).
func mcpNames(entries []string) []string {
	var out []string
	for _, entry := range entries {
		if _, n, err := mcp.Instance(entry); err == nil {
			out = append(out, n)
		}
	}
	return out
}
