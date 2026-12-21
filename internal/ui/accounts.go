package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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
	State string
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
	section("k8s", "Kubernetes", len(m.info.Kube), len(m.info.AWS) > 0)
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
	case k == "enter" && r.kind == "aws" && m.info.AWS[r.n].State == "expired":
		return m.quit(MenuResult{Kind: MenuAWS, ID: "login:" + m.info.AWS[r.n].Name})
	case (k == "enter" || k == "e" || k == "d") && r.kind == "aws":
		return m.quit(MenuResult{Kind: MenuAWS})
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
	case k == "enter" && r.kind == "k8s":
		c := m.info.Kube[r.n]
		m.toast = fmt.Sprintf("%s is in %s: a Kubernetes MCP server picks it (Agents › MCP servers › Add › Kubernetes).", c.Name, c.Note)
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
		if len(m.info.AWS) == 0 {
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
		return accent.Render("○ login expired: enter logs in")
	case "current":
		return green.Render("● current")
	}
	return green.Render("●")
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
			if r.kind == "k8s" && len(m.info.Kube) == 0 && len(m.info.AWS) == 0 {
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
