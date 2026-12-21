package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/mattn/go-runewidth"
)

// Search, from the home: typing there opens it with what was typed. It
// finds what to do (actions), the MCP servers there are and the ones to
// add, the skills, the tools and the settings, in groups in that order;
// enter goes where it's done. Last, the tools' own search (mise's
// registry too).

// found is one of the search's results: its group, what it's called, a
// note (its state), the words it's found by, and what enter does.
type found struct {
	group, label, note, words string
	do                        func() tea.Cmd
}

// searchGroups are the groups, in their order.
var searchGroups = []string{"Actions", "Accounts", "MCP servers", "Add an MCP server", "Skills", "Tools", "Settings"}

// perGroup is how many results a group shows at most.
const perGroup = 6

type searchOrigin struct {
	screen    string
	sel, need int
}

func (m *Menu) closeSearch() tea.Cmd {
	from := m.searchFrom
	m.query = nil
	if from.screen == NetTab || from.screen == LocalTab {
		return m.quit(MenuResult{Kind: MenuConnection, ID: from.screen})
	}
	m.screen, m.sel, m.need = cmpOr(from.screen, "home"), from.sel, from.need
	return nil
}

// openSearch opens the search with q typed.
func (m *Menu) openSearch(q string) {
	if why := m.unapplied(); why != "" {
		m.toast = why
		return
	}
	if m.screen != "search" {
		m.searchFrom = searchOrigin{m.screen, m.sel, m.need}
	}
	m.screen, m.sel, m.query, m.need = "search", 0, []rune(q), -1
}

// everything is what the search looks through.
func (m *Menu) everything() []found {
	var out []found
	act := func(label, note, words string, do func() tea.Cmd) {
		out = append(out, found{"Actions", label, note, label + " " + words, do})
	}
	for _, q := range m.quickActions() {
		id := q.id
		words := map[string]string{
			"qa:tools":    "install add tool package cli",
			"qa:mcp":      "mcp server integration agent new",
			"qa:mcpsetup": "mcp gateway mcpjungle install",
			"qa:aws":      "aws profile sso account login new",
			"qa:git":      "git github gitlab bitbucket ssh key identity account new",
			"qa:net":      "network vpn tailscale firewall ssh access port ports docker expose publish",
			"qa:updates":  "update upgrade newer check",
		}[id]
		act(strings.TrimPrefix(q.label, "+ "), q.note, words, func() tea.Cmd { return m.doQuick(id) })
	}
	if n := len(m.filter(newer)); n > 0 {
		act(fmt.Sprintf("Install %s", plural(n, "update", "updates")), "Tools › To do, each queued", "update upgrade newer",
			func() tea.Cmd { return m.quit(MenuResult{Kind: MenuUpdatesTab}) })
	}
	if slices.ContainsFunc(m.rows(), func(r menuRow) bool { return r.id == "accounts" }) {
		act("Manage AWS profiles", "Accounts: add, edit, delete or log in", "aws profile sso login account",
			func() tea.Cmd { m.open("accounts"); return nil })
		act("Manage Git accounts", "hosts, keys and identities", "git github gitlab ssh key identity account",
			func() tea.Cmd { m.open("accounts"); m.sel = len(m.info.AWS) + 1; return nil })
	}
	// Use the same row and action menu as Accounts, even for two
	// contexts with identical names in different kubeconfigs.
	for n, r := range m.accChoices() {
		if r.add() {
			continue
		}
		var label, note, words string
		switch r.kind {
		case "aws":
			a := m.info.AWS[r.n]
			label, note = a.Name, strings.TrimSpace("AWS "+a.Note+" "+ansi.Strip(accWord(a)))
			words = "aws profile account " + a.Detail
			for _, act := range m.profileActions(a) {
				words += " " + act.verb
			}
		case "git":
			label = "Git"
			if r.n < len(m.info.GitIDs) {
				_, label, _ = strings.Cut(m.info.GitIDs[r.n], ":")
			}
			note = ansi.Strip(m.info.GitRows[r.n])
			words = "git host account identity ssh edit delete"
		case "k8s":
			c := m.info.Kube[r.n]
			label, note = c.Name, "Kubernetes "+c.Note
			words = "k8s context " + c.Context + " " + c.State
		}
		out = append(out, found{"Accounts", label, note, strings.Join([]string{label, note, words}, " "), func() tea.Cmd {
			m.open("accounts")
			m.sel = n
			return m.accKey("enter", false, false, false)
		}})
	}
	if m.hasMCP() && m.hasAll() {
		if m.info.MCPAllOff {
			act("Turn all MCP servers on", "each as you left it", "mcp enable on servers",
				func() tea.Cmd { return m.switchAllAsk("on") })
		} else {
			act("Turn all MCP servers off", "agents see none of their tools", "mcp disable off servers",
				func() tea.Cmd { return m.switchAllAsk("off") })
		}
	}
	if len(m.info.Skills) > 0 {
		act("Turn skills on or off", "Skills: space on one, a applies", "skill disable enable off on",
			func() tea.Cmd { m.open("skills"); return nil })
	}
	if m.info.LastRun != nil {
		act("Last run", "how it went, and its log", "log history failed error run",
			func() tea.Cmd { m.open("lastrun"); return nil })
	}
	// The MCP servers there are: their state is found too ("token" finds
	// the ones that need one).
	for i, s := range m.mcpServers() {
		n := i
		words := strings.Join([]string{s.Name, s.Spec, s.About, mcpStateWords(s)}, " ")
		out = append(out, found{"MCP servers", s.Name, mcpWord(s), words, func() tea.Cmd {
			m.open("mcp")
			m.sel = n
			return m.key("enter")
		}})
	}
	if m.hasMCP() {
		for _, s := range m.info.MCPSpecs {
			name := s.Name
			title, about := specTitle(s)
			out = append(out, found{"Add an MCP server", "Add " + title, about, "mcp add " + s.Name + " " + title + " " + about, func() tea.Cmd {
				m.open("mcp")
				m.mcpSel, m.addQuery = m.lastRow(), nil
				m.screen, m.sel = "mcp:add", 0
				return m.pickSpec(name)
			}})
		}
	}
	for i, s := range m.info.Skills {
		n := i
		note := "on"
		if s.Off != "" {
			note = "off"
		}
		out = append(out, found{"Skills", s.Name, note, "skill " + s.Name + " " + note, func() tea.Cmd {
			m.open("skills")
			m.sel = n
			return m.key("enter")
		}})
	}
	for _, i := range m.items {
		if folded(m.items, i) {
			continue
		}
		id, note := i.ID, "not installed"
		if i.Picked {
			note = "installed"
		}
		out = append(out, found{"Tools", i.Label, note, i.Label + " " + i.ID + " " + i.About, func() tea.Cmd {
			return m.quit(MenuResult{Kind: MenuTools, Search: &id})
		}})
	}
	// Who can reach this machine's settings, each opened on its row.
	for i, s := range m.access() {
		n := i
		words := s.Label + " " + s.label(s.Value) + " network firewall access expose reach"
		if s.Key == "ports" {
			words += " docker container publish port ports"
		}
		out = append(out, found{"Settings", s.Label, s.label(s.Value), words, func() tea.Cmd {
			m.open("access")
			m.sel = n
			return nil
		}})
	}
	for i, r := range m.settingsRows() {
		n := i
		out = append(out, found{"Settings", r.label, r.note, r.label + " " + r.note + " settings", func() tea.Cmd {
			m.open("settings")
			m.sel = n
			return m.key("enter")
		}})
	}
	return out
}

// mcpStateWords are the words a server's state is found by.
func mcpStateWords(s *MCPServer) string {
	switch {
	case s.State == "secret":
		return "needs token credential key missing " + strings.Join(s.Keys, " ")
	case s.LoginOut != "":
		return "login expired sso"
	case s.State == "off":
		return "off disabled"
	case s.State == "failed":
		return "failed error"
	}
	return ""
}

// wordsOf are s's words, lowercase: what isn't a letter or a digit
// splits them.
func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r <= 127
	})
}

// matches says whether every word of q starts one of words.
func matches(q, words []string) bool {
	for _, w := range q {
		if !slices.ContainsFunc(words, func(x string) bool { return strings.HasPrefix(x, w) }) {
			return false
		}
	}
	return true
}

// results are what the query finds: every word of it starting one of a
// result's words, those whose label starts with it first, a group at a
// time; then the tools' own search.
func (m *Menu) results() []found {
	q := wordsOf(string(m.query))
	if len(q) == 0 {
		return slices.DeleteFunc(m.everything(), func(f found) bool { return f.group != "Actions" })
	}
	byGroup := map[string][]found{}
	for _, f := range m.everything() {
		if matches(q, wordsOf(f.words)) {
			byGroup[f.group] = append(byGroup[f.group], f)
		}
	}
	var out []found
	for _, g := range searchGroups {
		fs := byGroup[g]
		slices.SortStableFunc(fs, func(a, b found) int {
			pa, pb := strings.HasPrefix(strings.ToLower(a.label), q[0]), strings.HasPrefix(strings.ToLower(b.label), q[0])
			switch {
			case pa && !pb:
				return -1
			case pb && !pa:
				return 1
			}
			return 0
		})
		if g == "Accounts" && len(fs) > perGroup {
			out = append(out, fs[:perGroup]...)
			out = append(out, found{group: g, label: "All accounts", note: "Browse every profile, host and context", do: func() tea.Cmd { m.open("accounts"); return nil }})
		} else {
			out = append(out, fs[:min(len(fs), perGroup)]...)
		}
	}
	typed := strings.TrimSpace(string(m.query))
	return append(out, found{"", "Search all tools", fmt.Sprintf("%q in the catalog and mise's registry", typed), "", func() tea.Cmd {
		return m.quit(MenuResult{Kind: MenuTools, Search: &typed})
	}})
}

// searchKey is a key on the search: letters type, ↑↓ choose, enter goes,
// esc closes.
func (m *Menu) searchKey(msg tea.KeyMsg) tea.Cmd {
	rs := m.results()
	switch msg.Type {
	case tea.KeyCtrlC:
		return m.quit(MenuResult{Kind: MenuQuit})
	case tea.KeyEsc:
		return m.closeSearch()
	case tea.KeyUp, tea.KeyShiftTab:
		m.sel = max(0, m.sel-1)
	case tea.KeyDown, tea.KeyTab:
		m.sel = min(len(rs)-1, m.sel+1)
	case tea.KeyBackspace, tea.KeyCtrlH:
		if len(m.query) == 0 {
			return m.closeSearch()
		}
		m.query, m.sel = m.query[:len(m.query)-1], 0
	case tea.KeyRunes, tea.KeySpace:
		m.query, m.sel = append(m.query, msg.Runes...), 0
	case tea.KeyEnter:
		if m.sel < len(rs) {
			r := rs[m.sel]
			m.query = nil
			return r.do()
		}
	}
	return nil
}

// searchView is the search's lines.
func (m *Menu) searchView(w, room int) []string {
	top := 1
	rs := m.results()
	b := []string{fmt.Sprintf("  %s %s%s", muted.Render("Search ›"), string(m.query), accent.Render("▏")), ""}
	var lines []string
	var at []int // the result each line is, -1 none
	sel := 0
	group := "-"
	// The labels' column: the longest shown, 18 to 28 cells.
	col := 18
	for _, r := range rs {
		col = max(col, min(28, runewidth.StringWidth(r.label)))
	}
	for n, r := range rs {
		if r.group != group {
			if len(lines) > 0 {
				lines, at = append(lines, ""), append(at, -1)
			}
			if r.group != "" {
				lines, at = append(lines, "  "+muted.Render(r.group)), append(at, -1)
			}
			group = r.group
		}
		if n == m.sel {
			sel = len(lines)
		}
		note := r.note
		if lipgloss.Width(note) > max(10, w-col-14) {
			note = runewidth.Truncate(muted.Render(note), max(10, w-col-14), "…")
		} else if !strings.Contains(note, "\x1b") {
			note = muted.Render(note)
		}
		lines, at = append(lines, addLineW(n == m.sel, r.label, note, col)), append(at, n)
	}
	if len(m.query) > 0 && len(rs) == 1 {
		b = append(b, "     "+muted.Render(fmt.Sprintf("Nothing here matches %q.", string(m.query))), "")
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

// switchAllAsk asks before turning every MCP server on or off, as the
// All servers row does.
func (m *Menu) switchAllAsk(do string) tea.Cmd {
	m.open("mcp")
	m.sel = -1
	label := "Turn all servers " + do
	m.dialog = &Dialog{Title: label + "?", YN: true, Sel: 1, Opts: [][2]string{{label + " (y)", "yes"}, {"Cancel (n)", "no"}}, On: func(v string) tea.Cmd {
		if v == "yes" {
			return m.switchNow(MCPAct{Do: do})
		}
		return nil
	}}
	return nil
}
