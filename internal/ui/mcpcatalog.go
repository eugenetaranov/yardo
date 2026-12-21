package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/eugenetaranov/yardo/internal/mcp"
)

// The catalog to add a server from: typing filters it; with nothing typed,
// the popular ones first. A server of a spec already there shows them
// (screen mcp:spec) before adding another, named after an account not
// used yet.

// popular are the catalog's servers listed first, in this order.
var popular = []string{"github", "aws", "k8s", "jira", "grafana", "linear", "slack"}

// specTitle splits a spec's description, "GitHub: repositories…", into
// its title and the rest; one with no title is named after the spec.
func specTitle(s MCPSpec) (title, about string) {
	if t, rest, ok := strings.Cut(s.About, ": "); ok && t != "" && runewidth.StringWidth(t) <= 16 {
		return t, sentenceCase(rest)
	}
	return s.Name, s.About
}

func sentenceCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// addRow is a row of the catalog: a heading, a spec, or (spec nil, head
// "") Custom.
type addRow struct {
	head string
	spec *MCPSpec
}

func (r addRow) custom() bool { return r.head == "" && r.spec == nil }

// addRows are the catalog's rows for the query typed: with none, the
// popular then the rest under headings; with one, those matching it, best
// first. Custom is always last.
func (m *Menu) addRows() []addRow {
	specs := m.info.MCPSpecs
	var out []addRow
	q := strings.ToLower(strings.TrimSpace(string(m.addQuery)))
	if q == "" {
		var top, rest []addRow
		for n := range specs {
			if slices.Contains(popular, specs[n].Name) {
				top = append(top, addRow{spec: &specs[n]})
			} else {
				rest = append(rest, addRow{spec: &specs[n]})
			}
		}
		slices.SortStableFunc(top, func(a, b addRow) int {
			return slices.Index(popular, a.spec.Name) - slices.Index(popular, b.spec.Name)
		})
		if len(top) > 0 && len(rest) > 0 {
			out = append(out, addRow{head: "Popular"})
			out = append(out, top...)
			out = append(out, addRow{head: "More integrations"})
		} else {
			out = append(out, top...)
		}
		out = append(out, rest...)
		return append(out, addRow{})
	}
	type hit struct {
		row   addRow
		score int
	}
	var hits []hit
	for n := range specs {
		if sc := specScore(specs[n], q); sc >= 0 {
			hits = append(hits, hit{addRow{spec: &specs[n]}, sc})
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return a.score - b.score })
	for _, h := range hits {
		out = append(out, h.row)
	}
	return append(out, addRow{})
}

// specScore is how well q matches s: 0 its name or title, 1 their start,
// 2 a word of them, 3 within them, 4 its description; -1 not at all.
func specScore(s MCPSpec, q string) int {
	title, about := specTitle(s)
	names := []string{strings.ToLower(s.Name), strings.ToLower(title)}
	best := -1
	better := func(sc int) {
		if best < 0 || sc < best {
			best = sc
		}
	}
	for _, n := range names {
		switch {
		case n == q:
			better(0)
		case strings.HasPrefix(n, q):
			better(1)
		case strings.Contains(" "+strings.NewReplacer("-", " ", "_", " ").Replace(n), " "+q):
			better(2)
		case strings.Contains(n, q):
			better(3)
		}
	}
	if best < 0 && strings.Contains(strings.ToLower(about), q) {
		best = 4
	}
	return best
}

// addChoices are the rows the cursor goes to (not the headings).
func (m *Menu) addChoices() []addRow {
	return slices.DeleteFunc(m.addRows(), func(r addRow) bool { return r.head != "" })
}

// addKey is a key on the catalog: letters type the query, ↑↓ choose,
// enter goes on, esc clears the query, then goes back.
func (m *Menu) addKey(msg tea.KeyMsg) tea.Cmd {
	rows := m.addChoices()
	switch msg.Type {
	case tea.KeyCtrlC:
		return m.quit(MenuResult{Kind: MenuQuit})
	case tea.KeyEsc:
		if len(m.addQuery) > 0 {
			m.addQuery, m.sel = nil, 0
			return nil
		}
		m.addSel = m.sel
		m.screen, m.sel = "mcp", m.lastRow()
	case tea.KeyUp, tea.KeyShiftTab:
		m.sel = max(0, m.sel-1)
	case tea.KeyDown, tea.KeyTab:
		m.sel = min(len(rows)-1, m.sel+1)
	case tea.KeyBackspace, tea.KeyCtrlH:
		if len(m.addQuery) > 0 {
			m.addQuery, m.sel = m.addQuery[:len(m.addQuery)-1], 0
		}
	case tea.KeyRunes, tea.KeySpace:
		if msg.Type == tea.KeySpace && len(m.addQuery) == 0 {
			return nil
		}
		m.addQuery, m.sel = append(m.addQuery, msg.Runes...), 0
	case tea.KeyEnter:
		if m.sel >= len(rows) {
			return nil
		}
		m.addSel = m.sel
		r := rows[m.sel]
		if r.custom() {
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "elsewhere"}})
		}
		return m.pickSpec(r.spec.Name)
	}
	return nil
}

// pickSpec goes on with spec: its first server is added, named after it;
// with servers of it there, those, and adding another.
func (m *Menu) pickSpec(spec string) tea.Cmd {
	m.specFor = spec
	if len(m.using(spec)) > 0 {
		m.screen, m.sel = "mcp:spec", len(m.using(spec))
		return nil
	}
	if !slices.Contains(m.taken(), spec) {
		return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "add", Entry: spec}})
	}
	m.askName(spec)
	return nil
}

// askName opens the name of another server of spec, an account not used
// yet put in.
func (m *Menu) askName(spec string) {
	m.screen, m.nameFor, m.renaming, m.nameErr = "mcp:name", spec, false, ""
	m.name = []rune(m.suggest(spec))
}

// suggest is the name for another server of spec: the first of its
// accounts no server is named after yet; "" when there's none.
func (m *Menu) suggest(spec string) string {
	s := m.specOf(spec)
	if s == nil {
		return ""
	}
	for _, a := range s.Accounts {
		l := mcp.Label(a)
		if l == "" {
			continue
		}
		if _, err := mcp.EntryFor(spec, l, m.isSpec, m.taken()); err == nil {
			return l
		}
	}
	return ""
}

func (m *Menu) specOf(name string) *MCPSpec {
	for n := range m.info.MCPSpecs {
		if m.info.MCPSpecs[n].Name == name {
			return &m.info.MCPSpecs[n]
		}
	}
	return nil
}

// specKey is a key on a spec's screen: its servers, then Add another.
func (m *Menu) specKey(k string, up, down bool) tea.Cmd {
	names := m.using(m.specFor)
	switch {
	case k == "esc" || k == "q":
		m.screen, m.sel = "mcp:add", m.addSel
	case up:
		m.sel = max(0, m.sel-1)
	case down:
		m.sel = min(len(names), m.sel+1)
	case k == "n" || k == "enter" && m.sel == len(names):
		m.askName(m.specFor)
	case k == "enter":
		m.mcpSel = slices.IndexFunc(m.mcpServers(), func(s *MCPServer) bool { return s.Name == names[m.sel] })
		m.screen, m.sel, m.serverFrom = "mcp:server", 0, "mcp:spec"
	}
	return nil
}

// specTitleOf is spec's title, as the catalog shows it.
func (m *Menu) specTitleOf(spec string) string {
	if s := m.specOf(spec); s != nil {
		t, _ := specTitle(*s)
		return t
	}
	return spec
}

// addView is the catalog's lines.
func (m *Menu) addView(w, room, top int) []string {
	var b []string
	add := func(s ...string) { b = append(b, s...) }
	rows := m.addRows()
	count := ""
	if len(m.addQuery) > 0 {
		count = muted.Render("   " + plural(len(rows)-1, "match", "matches"))
	}
	add(fmt.Sprintf("  %s %s%s%s", muted.Render("Search ›"), string(m.addQuery), accent.Render("▏"), count), "")
	var lines []string
	selLine, choice := 0, -1
	var choiceAt []int // the choice each line is, -1 none
	if len(rows) == 1 && len(m.addQuery) > 0 {
		lines, choiceAt = append(lines, "     "+muted.Render(fmt.Sprintf("No integration matches %q: Custom adds one of your own.", string(m.addQuery))), ""), append(choiceAt, -1, -1)
	}
	for _, r := range rows {
		if r.head != "" {
			if len(lines) > 0 {
				lines, choiceAt = append(lines, ""), append(choiceAt, -1)
			}
			lines, choiceAt = append(lines, "  "+muted.Render(r.head)), append(choiceAt, -1)
			continue
		}
		choice++
		on := choice == m.sel
		if on {
			selLine = len(lines)
		}
		if r.custom() {
			lines, choiceAt = append(lines, ""), append(choiceAt, -1)
			if on {
				selLine = len(lines)
			}
			note := muted.Render("a Docker image (yours built here too), an https URL or a spec file: held and checked first")
			lines, choiceAt = append(lines, m.addLine(on, "+ Custom server", note)), append(choiceAt, choice)
			continue
		}
		title, about := specTitle(*r.spec)
		have := ""
		if n := len(m.using(r.spec.Name)); n > 0 {
			have = "  " + green.Render(fmt.Sprintf("✓ %d", n))
		}
		about = muted.Render(runewidth.Truncate(about, max(10, w-30-lipgloss.Width(have)), "…"))
		lines, choiceAt = append(lines, m.addLine(on, title, about+have)), append(choiceAt, choice)
	}
	shown, at := window(lines, selLine, room-6)
	for c, l := range shown {
		if at[c] >= 0 && choiceAt[at[c]] >= 0 {
			m.hit(top+len(b), 0, 0, m.selects(choiceAt[at[c]]))
		}
		add(l)
	}
	add("", "  "+muted.Render("Adding one again makes another: a second Jira, another AWS account."))
	return b
}

func (m *Menu) addLine(on bool, label, note string) string { return addLineW(on, label, note, 18) }

// addLineW is addLine with its label col cells wide.
func addLineW(on bool, label, note string, col int) string {
	if on {
		return fmt.Sprintf("  %s  %s", rowOn.Render(padTo(" › "+label, col+3)), note)
	}
	return fmt.Sprintf("     %s  %s", padTo(label, col), note)
}

// specView is a spec's screen: its servers, then Add another.
func (m *Menu) specView() []string {
	top := 1
	title := m.specTitleOf(m.specFor)
	b := []string{"  " + muted.Render("Your "+title+" servers")}
	byName := map[string]*MCPServer{}
	for _, s := range m.mcpServers() {
		byName[s.Name] = s
	}
	names := m.using(m.specFor)
	for n, name := range names {
		word := ""
		if s := byName[name]; s != nil {
			word = mcpWord(s)
			if s.Uses != "" {
				word += "  " + muted.Render(s.Uses)
			}
		}
		m.hit(top+len(b), 0, 0, m.selects(n))
		b = append(b, m.addLine(n == m.sel, name, word))
	}
	b = append(b, "")
	m.hit(top+len(b), 0, 0, m.selects(len(names)))
	note := ""
	if s := m.suggest(m.specFor); s != "" {
		_, n, _ := mcp.Instance(m.specFor + ":" + s)
		note = muted.Render("as " + n)
	}
	b = append(b, m.addLine(m.sel == len(names), "+ Add another", note))
	if free := m.freeAccounts(m.specFor); len(free) > 0 {
		b = append(b, "", "  "+muted.Render(fmt.Sprintf("No server uses these %ss yet: %s", accountWord(m.specFor), strings.Join(free, ", "))))
	}
	return b
}
