package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Quick actions are the home's everyday things to do, under Needs you:
// the same cursor goes through both. Which there are depends on the
// machine: Add MCP server once the gateway is there (else Set up MCP
// servers), Add AWS profile with the AWS CLI, Add Git account with the
// Git tab, Configure network with the Network tab.

// quickActions are the home's quick actions, in their order.
func (m *Menu) quickActions() []menuRow {
	out := []menuRow{{id: "qa:tools", label: "+ Install tools", note: "add tools from the catalog: search, tick, apply"}}
	has := func(id string) bool { return slices.ContainsFunc(m.rows(), func(r menuRow) bool { return r.id == id }) }
	switch {
	case m.hasMCP():
		out = append(out, menuRow{id: "qa:mcp", label: "+ Add MCP server", note: "GitHub, Jira, AWS and more, for your coding agents"})
	case slices.ContainsFunc(m.items, func(i *BoardItem) bool { return i.ID == "mcpjungle" }):
		out = append(out, menuRow{id: "qa:mcpsetup", label: "Set up MCP servers", note: "the gateway your coding agents reach their tools through"})
	}
	if slices.ContainsFunc(m.settingsRows(), func(r menuRow) bool { return r.id == "aws" }) {
		out = append(out, menuRow{id: "qa:aws", label: "+ Add AWS profile", note: "an SSO login, a role or keys, for the AWS CLI"})
	}
	if has("accounts") {
		out = append(out, menuRow{id: "qa:git", label: "+ Add Git account", note: "a host, its SSH key and your name on it"})
	}
	if has(NetTab) {
		out = append(out, menuRow{id: "qa:net", label: "Who can reach this machine", note: "Docker ports, the MCP gateway, VPNs"})
	}
	return append(out, menuRow{id: "qa:updates", label: "Check for updates", note: "in the background: what's newer shows here"})
}

// homeList is what the home's cursor goes through: Needs you, then the
// quick actions.
func (m *Menu) homeList() []menuRow { return append(m.needList(), m.quickActions()...) }

// doQuick does quick action id.
func (m *Menu) doQuick(id string) tea.Cmd {
	switch id {
	case "qa:tools":
		return m.quit(MenuResult{Kind: MenuTools})
	case "qa:mcpsetup":
		q := "mcpjungle"
		return m.quit(MenuResult{Kind: MenuTools, Search: &q})
	case "qa:mcp":
		m.open("mcp")
		m.mcpSel = m.lastRow()
		m.screen, m.sel, m.addQuery, m.need = "mcp:add", 0, nil, -1
	case "qa:aws":
		return m.quit(MenuResult{Kind: MenuAWS, ID: "add"})
	case "qa:git":
		return m.quit(MenuResult{Kind: MenuGit, ID: "n"})
	case "qa:net":
		return m.quit(MenuResult{Kind: MenuConnection, ID: NetTab + ":access"})
	case "qa:updates":
		return m.checkUpdates()
	}
	return nil
}

// quickCols is how many quick actions go to a line, w wide.
func quickCols(w int) int {
	switch {
	case w >= homeWide:
		return 3
	case w >= 60:
		return 2
	}
	return 1
}

// quickBox is the Quick actions panel, w wide, at body line y; the
// cursor's (m.need past Needs you's) in the accent colour.
func (m *Menu) quickBox(w, y int) []string {
	qs, at := m.quickActions(), len(m.needList())
	cols := quickCols(w)
	iw := max(4, w-4)
	cw := (iw - 2*(cols-1)) / cols
	var out []string
	for l := 0; l*cols < len(qs); l++ {
		var cs []string
		for c := 0; c < cols && l*cols+c < len(qs); c++ {
			n := l*cols + c
			x := 2 + c*(cw+2)
			label := qs[n].label
			if !strings.HasPrefix(label, "+ ") {
				label = "  " + label // its words under the others'
			}
			m.hit(y+1+len(out), x, x+cw, func() { m.need = at + n })
			if at+n == m.need {
				cs = append(cs, rowOn.Render(padTo("› "+label, cw)))
			} else {
				cs = append(cs, padTo("  "+label, cw))
			}
		}
		out = append(out, strings.Join(cs, "  "))
	}
	right := ""
	if m.need >= at {
		right = "enter does it"
	}
	return box("Quick actions", right, out, w, len(out), m.need >= at)
}

// quickNote is what the quick action under the cursor does, for the
// home's first line ("" when the cursor isn't on one).
func (m *Menu) quickNote() string {
	ns, hs := m.needList(), m.homeList()
	if m.need < len(ns) || m.need >= len(hs) {
		return ""
	}
	r := hs[m.need]
	return fmt.Sprintf("%s: %s", strings.TrimPrefix(r.label, "+ "), r.note)
}
