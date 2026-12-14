package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Esc goes back, never quits: on a board with nowhere to go back to, only
// q does.
func TestNavEscNeverQuits(t *testing.T) {
	b := testBoard(true)
	press2(b, "esc")
	if b.ended {
		t.Errorf("esc quit the board")
	}
	press2(b, "q", "q") // the first says what's queued
	if !b.ended {
		t.Errorf("q didn't quit")
	}
}

// A server's own screen takes the list's keys: d deletes (asked), space
// turns it off, e edits.
func TestNavServerKeys(t *testing.T) {
	open := func() *Menu {
		m, _ := switchMenu(nil)
		mk(m, "enter") // github
		return m
	}
	m := open()
	mk(m, "d")
	if m.dialog == nil || !strings.Contains(ansi.Strip(m.View()), "Delete github?") {
		t.Errorf("d:\n%s", m.View())
	}
	m = open()
	if _, cmd := m.Update(keyMsg("space")); cmd == nil || !m.switching || m.screen != "mcp:server" {
		t.Errorf("space: switching %v, on %s", m.switching, m.screen)
	}
	m = open()
	mk(m, "e")
	if m.result.MCP != (MCPAct{Do: "edit", Entry: "github"}) {
		t.Errorf("e: %+v", m.result)
	}
}

// d on the Skills list deletes the skill under the cursor, asked first.
func TestNavSkillDelete(t *testing.T) {
	m, _ := skillsMenu()
	for m.sel < 0 {
		mk(m, "down")
	}
	mk(m, "d")
	if m.dialog == nil || !strings.Contains(ansi.Strip(m.View()), "Delete archify?") {
		t.Fatalf("d:\n%s", m.View())
	}
	mk(m, "y")
	if m.result.MCP != (MCPAct{Do: "delete", Entry: "archify"}) {
		t.Errorf("y: %+v", m.result)
	}
}

// / searches from any screen; a tab, or u, doesn't leave a change not
// applied behind.
func TestNavSlashAndUnapplied(t *testing.T) {
	m := testMenu(true)
	m.open("settings")
	mk(m, "/")
	if m.screen != "search" {
		t.Errorf("/ on Settings: on %s", m.screen)
	}
	a := testApp()
	a.Menu.open("access")
	ak(a, "right")
	if len(a.Menu.changed()) == 0 {
		t.Fatal("no change made")
	}
	goTo(a, "tools")
	if a.onBoard || a.Menu.screen != "access" || !strings.Contains(a.Menu.toast, "Apply first") {
		t.Errorf("tab with a change: board %v, on %s, %q", a.onBoard, a.Menu.screen, a.Menu.toast)
	}
}
