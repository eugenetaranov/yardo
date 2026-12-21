package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func press(m tea.Model, keys ...string) tea.Model {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "bs":
			msg = tea.KeyMsg{Type: tea.KeyBackspace}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m, _ = m.Update(msg)
	}
	return m
}

func TestListActions(t *testing.T) {
	acts := []Action{{"enter", "switch"}, {"n", "new"}, {"d", "delete"}}
	base := listModel{title: "AWS profiles", rows: []string{"default · SSO", "prod · SSO", "ci · keys"}, actions: acts}

	if m := press(base, "down", "down", "down", "up", "enter").(listModel); m.picked != "enter" || m.row != 1 {
		t.Errorf("enter: %q %d", m.picked, m.row)
	}
	if m := press(base, "j", "d").(listModel); m.picked != "d" || m.row != 1 {
		t.Errorf("d: %q %d", m.picked, m.row)
	}
	// / filters; keys typed then are the filter's, not actions.
	m := press(base, "/", "k", "e", "y", "s").(listModel)
	if m.picked != "" || m.filter != "keys" || !strings.Contains(m.View(), "ci · keys") || strings.Contains(m.View(), "prod · SSO") {
		t.Errorf("filter %q picked %q:\n%s", m.filter, m.picked, m.View())
	}
	if m := press(m, "enter").(listModel); m.row != 2 {
		t.Errorf("filtered enter: row %d", m.row)
	}
	if m := press(m, "esc").(listModel); m.filter != "" || m.picked != "" {
		t.Errorf("esc clears the filter first: %+v", m)
	}
	if m := press(base, "esc").(listModel); m.picked != "" {
		t.Errorf("esc quits: %q", m.picked)
	}
	// An empty list: n still adds, enter does nothing.
	empty := listModel{title: "AWS profiles", actions: acts}
	if m := press(empty, "enter").(listModel); m.picked != "" {
		t.Error("enter on nothing")
	}
	if m := press(empty, "n").(listModel); m.picked != "n" || m.row != -1 {
		t.Errorf("n on nothing: %q %d", m.picked, m.row)
	}
	if v := base.View(); !strings.Contains(v, "enter switch · n new · d delete") {
		t.Errorf("keys line:\n%s", v)
	}
}

func TestFilteredGitKeyAction(t *testing.T) {
	base := listModel{rows: []string{"one", "two"}, actions: []Action{{"k", "key"}}}
	m := press(base, "/", "two", "é", "bs").(listModel)
	if m.filter != "two" || !strings.Contains(m.View(), "tab for actions") {
		t.Fatal(m.View())
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if got := press(next, "k").(listModel); got.row != 1 || got.picked != "k" {
		t.Fatalf("wrong filtered action: %+v", got)
	}
}
