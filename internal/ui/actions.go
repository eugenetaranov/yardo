package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/eugenetaranov/yardo/internal/tui"
)

// Action is a key a list's rows answer to, and what it does.
type Action struct{ Key, Label string }

// listModel is a list of rows to act on: up/down (or k/j) moves, typing
// a filter narrows it (/ starts one), enter or an action's key picks.
type listModel struct {
	title, note string
	rows        []string
	actions     []Action
	cursor      int
	filter      string
	filtering   bool
	picked      string // the action key, "" when cancelled
	row         int
}

// shown are the rows' indexes the filter keeps.
func (m listModel) shown() []int {
	var out []int
	f := strings.ToLower(m.filter)
	for i, r := range m.rows {
		if f == "" || strings.Contains(strings.ToLower(r), f) {
			out = append(out, i)
		}
	}
	return out
}

func (m listModel) Init() tea.Cmd { return nil }

func (m listModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	shown := m.shown()
	pick := func(key string) (tea.Model, tea.Cmd) {
		m.picked, m.row = key, -1
		if m.cursor < len(shown) {
			m.row = shown[m.cursor]
		}
		return m, tea.Quit
	}
	switch k.Type {
	case tea.KeyCtrlC:
		return m, tea.Quit
	case tea.KeyEsc:
		if m.filtering || m.filter != "" {
			m.filtering, m.filter, m.cursor = false, "", 0
			return m, nil
		}
		return m, tea.Quit
	case tea.KeyUp:
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	case tea.KeyDown:
		if m.cursor < len(shown)-1 {
			m.cursor++
		}
		return m, nil
	case tea.KeyEnter:
		if len(shown) == 0 {
			return m, nil
		}
		return pick("enter")
	case tea.KeyTab:
		m.filtering = false
		return m, nil
	case tea.KeySpace:
		if m.filtering {
			m.filter += " "
			m.cursor = 0
		}
		return m, nil
	case tea.KeyBackspace:
		if m.filtering && m.filter != "" {
			runes := []rune(m.filter)
			m.filter = string(runes[:len(runes)-1])
			m.cursor = 0
		}
		return m, nil
	case tea.KeyRunes:
		s := string(k.Runes)
		if m.filtering {
			m.filter += s
			m.cursor = 0
			return m, nil
		}
		for _, a := range m.actions {
			if a.Key == s && (len(shown) > 0 || a.Key == "n") {
				return pick(s)
			}
		}
		switch s {
		case "/":
			m.filtering = true
			return m, nil
		case "k":
			if m.cursor > 0 {
				m.cursor--
			}
			return m, nil
		case "j":
			if m.cursor < len(shown)-1 {
				m.cursor++
			}
			return m, nil
		case "q":
			return m, tea.Quit
		}

	}
	return m, nil
}

func (m listModel) View() string {
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(tui.Accent).Bold(true).Render(tui.Title(m.title)) + "\n")
	if m.note != "" {
		b.WriteString(tui.Subtitle(m.note) + "\n")
	}
	b.WriteString("\n")
	shown := m.shown()
	if len(shown) == 0 {
		b.WriteString(tui.Muted("  nothing here") + "\n")
	}
	sel := lipgloss.NewStyle().Foreground(tui.Accent)
	for i, r := range shown {
		if i == m.cursor {
			b.WriteString(sel.Render("> "+m.rows[r]) + "\n")
		} else {
			b.WriteString("  " + m.rows[r] + "\n")
		}
	}
	b.WriteString("\n")
	if m.filtering {
		b.WriteString(tui.Subtitle("filter: "+m.filter+"_  (tab for actions · esc clears)") + "\n")
		return b.String()
	}
	if m.filter != "" {
		b.WriteString(tui.Subtitle("filter: "+m.filter+"  (esc clears)") + "\n")
	}
	keys := []string{"↑/↓ move", "/ filter"}
	for _, a := range m.actions {
		keys = append(keys, a.Key+" "+a.Label)
	}
	if m.filter == "" {
		keys = append(keys, "esc quit")
	}
	b.WriteString(tui.Subtitle(strings.Join(keys, " · ")) + "\n")
	return b.String()
}

// ListActions shows rows to act on, with what each key does (an action
// with Key "enter" is enter's). It returns the key pressed and the row it
// was on (-1 with no row, as n on an empty list); key "" when the user
// quit.
func ListActions(title, note string, rows []string, actions []Action) (key string, row int, err error) {
	m, err := tea.NewProgram(listModel{title: title, note: note, rows: rows, actions: actions}).Run()
	if err != nil {
		return "", -1, err
	}
	lm := m.(listModel)
	return lm.picked, lm.row, nil
}
