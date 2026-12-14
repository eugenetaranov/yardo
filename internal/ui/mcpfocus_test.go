package ui

import "testing"

func TestFocusAddedInstance(t *testing.T) {
	m := mcpMenu().Open("mcp", "", false)
	m.FocusServer("jira-work")
	if m.mcpServers()[m.sel].Name != "jira-work" {
		t.Fatal(m.sel)
	}
	m.FocusServer("missing")
	if m.mcpServers()[m.sel].Name != "jira-work" {
		t.Fatal(m.sel)
	}
}
