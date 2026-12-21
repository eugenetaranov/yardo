package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The search finds actions, servers by their state, servers to add, and
// tools, a group at a time; enter goes where it's done.
func TestMenuSearch(t *testing.T) {
	labels := func(m *Menu) string {
		var out []string
		for _, r := range m.results() {
			out = append(out, r.group+": "+r.label)
		}
		return strings.Join(out, "\n")
	}
	m := mcpMenu()
	m.openSearch("aws")
	got := labels(m)
	for _, want := range []string{"Actions: Add AWS profile", "Actions: Manage AWS profiles", "Add an MCP server: Add AWS", `: Search all tools`} {
		if !strings.Contains(got, want) {
			t.Errorf("aws lacks %q:\n%s", want, got)
		}
	}
	if strings.Index(got, "Actions:") > strings.Index(got, "Add an MCP server:") {
		t.Errorf("not actions first:\n%s", got)
	}
	// "token": the servers that need one.
	m.openSearch("token")
	if got := labels(m); !strings.Contains(got, "MCP servers: jira\n") || strings.Contains(got, "jira-work") {
		t.Errorf("token:\n%s", got)
	}
	// "disable": turning things off.
	m.openSearch("disable")
	if got := labels(m); !strings.Contains(got, "Turn all MCP servers off") {
		t.Errorf("disable:\n%s", got)
	}
	// Two words: both must be there.
	m.openSearch("add git")
	if got := labels(m); !strings.Contains(got, "Add Git account") || strings.Contains(got, "Add AWS profile") {
		t.Errorf("add git:\n%s", got)
	}
	// Enter on a server opens it.
	m.openSearch("opensearch")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "MCP servers") || !strings.Contains(v, "› opensearch") {
		t.Fatalf("view:\n%s", v)
	}
	mk(m, "enter")
	if m.screen != "mcp:server" || m.mcpServer().Name != "opensearch" {
		t.Errorf("enter: on %s", m.screen)
	}
	// Enter on Add AWS (none yet): added under its own name.
	m = mcpMenu()
	m.openSearch("add aws mcp")
	for n, r := range m.results() {
		if r.label == "Add AWS" {
			m.sel = n
		}
	}
	mk(m, "enter")
	if m.result.Kind != MenuMCP || m.result.MCP != (MCPAct{Do: "add", Entry: "aws"}) {
		t.Errorf("add aws: %+v", m.result)
	}
}

func TestSearchOpensSelectedAccount(t *testing.T) {
	for _, tc := range []struct{ query, title string }{
		{"aws expired prod", "AWS · prod"},
		{"disable prod", "AWS · prod"},
		{"git company", "Git · custom:company"},
		{"context staging", "Kubernetes · staging"},
	} {
		m := mcpMenu()
		m.info.AWS = []Account{{Name: "dev"}, {Name: "prod", State: "expired"}}
		m.info.GitIDs = []string{"custom:company"}
		m.info.GitRows = []string{"company"}
		m.info.Kube = []Account{{Name: "staging"}}
		m.openSearch(tc.query)
		mk(m, "enter")
		if m.screen != "accounts" || m.dialog == nil || m.dialog.Title != tc.title || m.ended {
			t.Errorf("%s: %s", tc.query, m.View())
		}
	}
}

func TestSearchRestoresOriginAndGuardsDrafts(t *testing.T) {
	a := testApp()
	a.Menu.open("accounts")
	ak(a, "down", "/", "query", "esc")
	if a.Menu.screen != "accounts" || a.Menu.sel != 1 {
		t.Fatal(a.View())
	}
	goTo(a, NetTab)
	ak(a, "/")
	if a.onConn || a.Menu.screen != "search" {
		t.Fatal(a.View())
	}
	ak(a, "esc")
	if !a.onConn || a.Conn.tab != NetTab {
		t.Fatal(a.View())
	}
	a.onConn = false
	a.Menu.open("access")
	ak(a, "right", "/")
	if a.Menu.screen != "access" || !strings.Contains(a.Menu.toast, "Apply first") {
		t.Fatal(a.View())
	}
}

func TestSearchHeldServerUsesReview(t *testing.T) {
	m := mcpMenu()
	m.info.MCP = append(m.info.MCP, MCPServer{Name: "pending-mcp", State: "held"})
	m.sortMCP()
	m.openSearch("pending-mcp")
	mk(m, "enter")
	if !m.ended || m.result.MCP.Do != "review" || m.result.MCP.Entry != "pending-mcp" {
		t.Fatal(m.View())
	}
}
