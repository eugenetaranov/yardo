package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/eugenetaranov/yardo/internal/mcp"
)

// The Accounts tab: what this machine signs in with, by kind: AWS
// profiles (an SSO one with its login), Git accounts, Kubernetes
// contexts, each kind with a row to add one. MCP servers are named after
// and pick from these.

// Account is an AWS profile or a Kubernetes context on the Accounts tab.
type Account struct {
	Name string
	// Note is how it signs in, or where it is: "SSO · eu-west-1",
	// "~/.kube/config".
	Note string
	// State is ok (signed in, or nothing to sign in to), expired (an SSO
	// login that ran out or never was), or current (the kubeconfig's
	// current context).
	State               string
	SSO                 bool   // the profile or its source uses SSO
	Detail              string // AWS account and role, when known
	Context, Kubeconfig string // full context name and file, including for duplicate names
}

// accRow is a row of the Accounts tab: a kind's heading, one of its
// accounts (n), or its add row (n -1).
type accRow struct {
	kind, head string
	n          int
}

func (r accRow) add() bool { return r.head == "" && r.n < 0 }

// accRows are the tab's rows, headings and all.
func (m *Menu) accRows() []accRow {
	var out []accRow
	section := func(kind, head string, n int, canAdd bool) {
		out = append(out, accRow{kind: kind, head: head})
		for i := range n {
			out = append(out, accRow{kind: kind, n: i})
		}
		if canAdd {
			out = append(out, accRow{kind: kind, n: -1})
		}
	}
	section("aws", "AWS", len(m.info.AWS), true)
	section("git", "Git", len(m.info.GitRows), true)
	section("k8s", "Kubernetes", len(m.info.Kube), m.canFindEKS())
	return out
}

// accChoices are the rows the cursor goes to.
func (m *Menu) accChoices() []accRow {
	return slices.DeleteFunc(m.accRows(), func(r accRow) bool { return r.head != "" })
}

// accKey is a key on the Accounts tab.
func (m *Menu) accKey(k string, up, down, back bool) tea.Cmd {
	rs := m.accChoices()
	if len(rs) == 0 {
		if back {
			m.back()
		}
		return nil
	}
	r := rs[clamp(m.sel, 0, len(rs)-1)]
	switch {
	case back:
		m.back()
	case up:
		m.sel = max(0, m.sel-1)
	case down:
		m.sel = min(len(rs)-1, m.sel+1)
	case k == "n" || k == "enter" && r.add():
		return m.addAccount(r.kind)
	case r.add():
		return nil
	case r.kind == "aws":
		a := m.info.AWS[r.n]
		run := func(verb string) tea.Cmd {
			if verb == "mcp" {
				return m.accountServer("aws", a)
			}
			return m.quit(MenuResult{Kind: MenuAWS, Change: verb, ID: a.Name})
		}
		actions := m.profileActions(a)
		if k == "enter" {
			d := &Dialog{Title: "AWS · " + a.Name, On: run}
			if a.Detail != "" {
				d.Lines = []string{a.Detail}
			}
			for _, act := range actions {
				d.Opts = append(d.Opts, [2]string{act.label, act.verb})
			}
			d.Opts = append(d.Opts, [2]string{"Back", ""})
			m.dialog = d
			return nil
		}
		for _, act := range actions {
			if act.key == k || k == " " && act.key == "x" {
				return run(act.verb)
			}
		}
		if k == "e" && a.State == "disabled" {
			m.toast = "Enable this profile before editing it."
		}
	case r.kind == "git":
		if r.n >= len(m.info.GitIDs) {
			m.toast = "Refresh Accounts to manage this host."
			return nil
		}
		id := m.info.GitIDs[r.n]
		run := func(action string) tea.Cmd { return m.quit(MenuResult{Kind: MenuGit, ID: id, Change: action}) }
		shared := strings.HasPrefix(id, "shared:")
		switch k {
		case "enter":
			opts := [][2]string{{"Test SSH connection", "test"}}
			if !shared {
				opts = append(opts, [2]string{"Edit account", "edit"}, [2]string{"Replace SSH key", "key"})
			}
			opts = append(opts, [2]string{"Delete account…", "delete"}, [2]string{"Back", ""})
			m.dialog = &Dialog{Title: "Git · " + strings.TrimPrefix(id, "provider:"), Opts: opts, On: run}
		case "d":
			return run("delete")
		case "e":
			if !shared {
				return run("edit")
			}
			m.toast = "This host uses a shared key. Add a custom account to give it its own identity."
		}
	case r.kind == "k8s" && (k == "enter" || k == "m"):
		c := m.info.Kube[r.n]
		if k == "m" {
			return m.accountServer("k8s", c)
		}
		d := &Dialog{Title: "Kubernetes · " + c.Name, Lines: []string{c.Context, c.Kubeconfig}}
		if m.isSpec("k8s") {
			d.Opts = append(d.Opts, [2]string{"Add MCP server…", "mcp"})
		} else {
			d.Opts = append(d.Opts, [2]string{"Set up MCP in Tools", "setup"})
		}
		d.Opts = append(d.Opts, [2]string{"Back", ""})
		d.On = func(action string) tea.Cmd {
			if action == "setup" {
				return m.doQuick("qa:mcpsetup")
			}
			return m.accountServer("k8s", c)
		}
		m.dialog = d
	}
	return nil
}

// addAccount adds an account of kind.
func (m *Menu) addAccount(kind string) tea.Cmd {
	switch kind {
	case "aws":
		return m.quit(MenuResult{Kind: MenuAWS, ID: "add"})
	case "git":
		return m.quit(MenuResult{Kind: MenuGit, ID: "n"})
	case "k8s":
		if !m.canFindEKS() {
			m.toast = "Copy a kubeconfig into ~/.kube, or add an AWS profile to find your EKS clusters."
			return nil
		}
		return m.quit(MenuResult{Kind: MenuKube, ID: "eks"})
	}
	return nil
}

// accWord is an account's state, styled.
func accWord(a Account) string {
	switch a.State {
	case "expired":
		return accent.Render("○ login expired")
	case "disabled":
		return muted.Render("○ disabled")
	case "current":
		return green.Render("● current")
	}
	if a.SSO {
		return green.Render("● SSO session valid")
	}
	return ""
}

// accountsView is the tab's lines.
func (m *Menu) accountsView(w, room int) []string {
	top := 1
	b := []string{"  " + muted.Render("What this machine signs in with. MCP servers are named after these and use them."), ""}
	counts := map[string]string{
		"aws": plural(len(m.info.AWS), "profile", "profiles"),
		"git": plural(len(m.info.GitRows), "account", "accounts"),
		"k8s": plural(len(m.info.Kube), "context", "contexts"),
	}
	adds := map[string]string{"aws": "+ Add profile", "git": "+ Add account", "k8s": "+ Find EKS"}
	addNotes := map[string]string{"aws": "an SSO login, a role or keys", "git": "GitHub, GitLab, Bitbucket or your own", "k8s": "kubeconfigs for the EKS clusters your AWS profiles reach"}
	var lines []string
	var at []int
	sel, choice := 0, -1
	for _, r := range m.accRows() {
		if r.head != "" {
			if len(lines) > 0 {
				lines, at = append(lines, ""), append(at, -1)
			}
			lines, at = append(lines, fmt.Sprintf("  %s  %s", bold.Render(padTo(r.head, 20)), muted.Render(counts[r.kind]))), append(at, -1)
			if r.kind == "k8s" && len(m.info.Kube) == 0 && !m.canFindEKS() {
				lines, at = append(lines, "     "+muted.Render("None in ~/.kube. Copy a kubeconfig there, or add an AWS profile to find EKS clusters.")), append(at, -1)
			}
			continue
		}
		choice++
		on := choice == m.sel
		if on {
			sel = len(lines)
		}
		var label, note string
		switch {
		case r.add():
			label, note = adds[r.kind], muted.Render(addNotes[r.kind])
		case r.kind == "git":
			l := ansi.Truncate(m.info.GitRows[r.n], max(10, w-6), "…")
			if on {
				lines, at = append(lines, "  "+rowOn.Render(" › "+ansi.Strip(l))), append(at, choice)
			} else {
				lines, at = append(lines, "     "+l), append(at, choice)
			}
			continue
		case r.kind == "aws":
			a := m.info.AWS[r.n]
			label, note = a.Name, muted.Render(a.Note)+"  "+accWord(a)
		default:
			a := m.info.Kube[r.n]
			label, note = a.Name, muted.Render(a.Note)
			if a.State == "current" {
				note += "  " + accWord(a)
			}
		}
		lines, at = append(lines, m.addLine(on, label, note)), append(at, choice)
	}
	shown, ats := window(lines, sel, room-4)
	for c, l := range shown {
		if ats[c] >= 0 && at[ats[c]] >= 0 {
			m.hit(top+len(b), 0, 0, m.selects(at[ats[c]]))
		}
		b = append(b, l)
	}
	return b
}

// accountsKeys are the tab's keys.
func (m *Menu) accountsKeys() []Key {
	keys := []Key{{Key: "↑↓", What: "choose"}, {Key: "enter", What: "manage", Keep: true}, {Key: "n", What: "add"}}
	rs := m.accChoices()
	if m.sel < 0 || m.sel >= len(rs) || rs[m.sel].add() {
		return []Key{{Key: "↑↓", What: "choose"}, {Key: "enter", What: "add"}}
	}
	r := rs[m.sel]
	if r.kind == "aws" {
		for _, act := range m.profileActions(m.info.AWS[r.n]) {
			keys = append(keys, Key{Key: act.key, What: act.verb})
		}
	}
	if r.kind == "git" {
		if r.n < len(m.info.GitIDs) && !strings.HasPrefix(m.info.GitIDs[r.n], "shared:") {
			keys = append(keys, Key{Key: "e", What: "edit"})
		}
		keys = append(keys, Key{Key: "d", What: "delete"})
	}
	return keys
}

// accountsNote is the Accounts tab's note on the home: how many of each,
// and what needs you.
func (m *Menu) accountsNote() string {
	var parts []string
	if n := len(m.info.AWS); n > 0 {
		s := plural(n, "AWS profile", "AWS profiles")
		if x := len(slices.DeleteFunc(slices.Clone(m.info.AWS), func(a Account) bool { return a.State != "expired" })); x > 0 {
			s += fmt.Sprintf(" (%d logged out)", x)
		}
		parts = append(parts, s)
	}
	if m.info.Git != "" {
		parts = append(parts, "Git: "+m.info.Git)
	} else if n := len(m.info.GitRows); n > 0 {
		parts = append(parts, plural(n, "Git account", "Git accounts"))
	}
	if n := len(m.info.Kube); n > 0 {
		parts = append(parts, plural(n, "Kubernetes context", "Kubernetes contexts"))
	}
	if len(parts) == 0 {
		return "AWS profiles, Git accounts (GitHub, GitLab, Bitbucket, your own) and Kubernetes contexts"
	}
	return strings.Join(parts, " · ")
}

func (m *Menu) canFindEKS() bool {
	return slices.ContainsFunc(m.info.AWS, func(a Account) bool { return a.State != "disabled" && a.State != "external" })
}

type profileAction struct{ key, verb, label string }

func (m *Menu) profileActions(a Account) []profileAction {
	var actions []profileAction
	if a.State == "disabled" {
		actions = append(actions, profileAction{"x", "enable", "Enable local profile…"})
	} else {
		if a.SSO || a.State == "expired" {
			actions = append(actions, profileAction{"s", "login", "Log in with SSO"})
		}
		actions = append(actions, profileAction{"e", "edit", "Edit profile"}, profileAction{"w", "identity", "Check identity"}, profileAction{"x", "disable", "Disable local profile…"})
	}
	if a.State != "disabled" && a.State != "external" && m.isSpec("aws") {
		actions = append(actions, profileAction{"m", "mcp", "Add MCP server…"})
	}
	return append(actions, profileAction{"d", "delete", "Delete local profile…"})
}

// Pass the exact account to the picker independently of the editable server name.
func (m *Menu) accountServer(spec string, a Account) tea.Cmd {
	if !m.isSpec(spec) {
		return m.doQuick("qa:mcpsetup")
	}
	entry := func(text string) (string, error) { return mcp.EntryFor(spec, text, m.isSpec, m.taken()) }
	label := mcp.Label(a.Name)
	if label == "" {
		label = "work"
	}
	name := spec + "-" + label
	for i := 2; ; i++ {
		if _, err := entry(name); err == nil {
			break
		}
		suffix := fmt.Sprintf("-%d", i)
		name = spec + "-" + strings.TrimRight(label[:min(len(label), 24-len(suffix))], "-") + suffix
	}
	m.dialog = &Dialog{Title: "Add MCP server for " + a.Name, Input: true, Ask: "Server name", Typed: []rune(name), Enter: "configure",
		Lines: []string{"Confirm the account and permissions in the next step."},
		Bad: func(v string) string {
			if _, err := entry(v); err != nil {
				return err.Error()
			}
			return ""
		},
		On: func(v string) tea.Cmd {
			e, err := entry(v)
			if err != nil {
				m.toast = err.Error()
				return nil
			}
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "add", Entry: e}, Account: a})
		}}
	return nil
}
