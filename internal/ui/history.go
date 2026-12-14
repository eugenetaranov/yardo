package ui

import (
	"fmt"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

type historyView struct {
	filter, draft      string
	editing, comparing bool
	page               int
	lines              []string
}

func (m *Menu) loadHistory() {
	h := &m.history
	var err error
	m.sel = 0
	if h.comparing && m.info.Compare != nil {
		h.lines, err = m.info.Compare()
	} else if m.info.History != nil {
		h.lines, err = m.info.History(h.filter, h.page)
	}
	if err != nil {
		h.lines = []string{err.Error()}
	} else if len(h.lines) == 0 {
		h.lines = []string{"No matching runs."}
	}
}

func (m *Menu) historyKey(k string, up, down, back bool) {
	h := &m.history
	if h.editing {
		switch k {
		case "enter":
			h.editing, h.filter, h.page = false, h.draft, 0
			m.loadHistory()
		case "esc":
			h.editing = false
		case "backspace":
			_, size := utf8.DecodeLastRuneInString(h.draft)
			h.draft = h.draft[:len(h.draft)-size]
		default:
			if utf8.RuneCountInString(k) == 1 {
				h.draft += k
			}
		}
		return
	}
	switch {
	case k == "c" || back && h.comparing:
		h.comparing = !h.comparing
		m.loadHistory()
	case back:
		m.back()
	case up:
		m.sel--
	case down:
		m.sel++
	case k == "/" && !h.comparing:
		h.editing, h.draft = true, ""
	case k == "]" && !h.comparing:
		h.page++
		m.loadHistory()
	case k == "[" && !h.comparing && h.page > 0:
		h.page--
		m.loadHistory()
	}
}

func (m *Menu) historyLines(w, room int) []string {
	h := m.history
	title := fmt.Sprintf("Runs · page %d", h.page+1)
	if h.filter != "" {
		title += " · " + h.filter
	}
	if h.editing {
		title = "Item ID: " + h.draft + "▏"
	}
	if h.comparing {
		title = "Changes since setup · c returns to history"
	}
	out := []string{title}
	for _, line := range h.lines[clamp(m.sel, 0, len(h.lines)):] {
		if len(out) >= room {
			break
		}
		out = append(out, ansi.Truncate(line, w, "…"))
	}
	return out
}
