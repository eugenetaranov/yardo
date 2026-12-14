package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Quick actions follow the machine: Add MCP server once the gateway is
// there; each goes where it's done.
func TestMenuQuickActions(t *testing.T) {
	ids := func(m *Menu) []string {
		var out []string
		for _, r := range m.quickActions() {
			out = append(out, r.id)
		}
		return out
	}
	m := testMenu(true)
	if got := ids(m); slices.Contains(got, "qa:mcp") || got[0] != "qa:tools" || got[len(got)-1] != "qa:updates" {
		t.Errorf("no gateway: %v", got)
	}
	m = mcpMenu()
	if got := ids(m); !slices.Contains(got, "qa:mcp") {
		t.Errorf("with the gateway: %v", got)
	}
	// Enter on Add MCP server: the catalog, searching.
	m.need = len(m.needList()) + slices.Index(ids(m), "qa:mcp")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "› + Add MCP server") || !strings.Contains(v, "Add MCP server: GitHub, Jira, AWS") {
		t.Errorf("on it:\n%s", v)
	}
	mk(m, "enter")
	if m.screen != "mcp:add" || !m.Typing() {
		t.Errorf("enter: on %s", m.screen)
	}
	// Install tools: Tools, no search.
	m = mcpMenu()
	m.need = len(m.needList())
	mk(m, "enter")
	if m.result.Kind != MenuTools || m.result.Search != nil {
		t.Errorf("install tools: %+v", m.result)
	}
}
