package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"

	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/tui"
)

// The MCP servers screens: the list (yardo's servers, then the ones found
// in ~/.mcp, then Add a server), one server's actions, the catalog to add
// from, and a new server's name (or a renamed one's). Deleting one asks
// in a dialog.

// Open shows screen first (the MCP servers), with toast; fromBoard: q
// on it goes back to the board.
func (m *Menu) Open(screen, toast string, fromBoard bool) *Menu {
	m.screen, m.toast, m.fromBoard = screen, toast, fromBoard
	m.sortMCP()
	m.normalize()
	return m
}

// FocusServer selects an instance by name after the refreshed list is sorted.
func (m *Menu) FocusServer(name string) {
	for i, s := range m.mcpServers() {
		if s.Name == name {
			m.sel = i
			return
		}
	}
}

func (m *Menu) hasMCP() bool {
	return slices.ContainsFunc(m.items, func(i *BoardItem) bool { return i.ID == "mcpjungle" && i.Picked })
}

// sortMCP puts the servers in the list's order, once (when the menu is
// made, or the list opened): yardo's, the held, then the found ones, each
// by name.
func (m *Menu) sortMCP() {
	m.info.MCP = slices.Clone(m.info.MCP)
	// yardo's, then the ones held for a decision, then the found ones.
	group := func(s MCPServer) int {
		switch {
		case s.Yardo:
			return 0
		case s.State == "held":
			return 1
		}
		return 2
	}
	slices.SortStableFunc(m.info.MCP, func(a, b MCPServer) int {
		if d := group(a) - group(b); d != 0 {
			return d
		}
		return strings.Compare(a.Name, b.Name)
	})
}

// mcpServers are the list's servers, in sortMCP's order.
func (m *Menu) mcpServers() []*MCPServer {
	out := make([]*MCPServer, len(m.info.MCP))
	for n := range m.info.MCP {
		out[n] = &m.info.MCP[n]
	}
	return out
}

func (m *Menu) mcpServer() *MCPServer {
	ss := m.mcpServers()
	if m.mcpSel < 0 || m.mcpSel >= len(ss) {
		return nil
	}
	return ss[m.mcpSel]
}

// Switcher turns servers off or on as acts say (an act's Entry ""
// is all of them), then says how the servers are now (and whether all are
// off), and what happened.
type Switcher func(acts []MCPAct) (servers []MCPServer, allOff bool, toast string, err error)

// Switching has the menu save the servers turned off and on itself, in
// the background, with f.
func (m *Menu) Switching(f Switcher) *Menu {
	m.switcher = f
	return m
}

// mcpSwitched is a save done: the servers as they are now.
type mcpSwitched struct {
	servers []MCPServer
	allOff  bool
	toast   string
	err     error
}

// switchNow keeps the last confirmed state visible until the gateway responds.
func (m *Menu) switchNow(act MCPAct) tea.Cmd {
	f := m.switcher
	if f == nil {
		m.toast = "MCP switching unavailable."
		return nil
	}
	m.switching = true
	m.toast = "Saving MCP changes…"
	return func() tea.Msg {
		servers, allOff, toast, err := f([]MCPAct{act})
		return mcpSwitched{servers, allOff, toast, err}
	}
}

// switched takes a save's outcome: the servers as they are now, or as
// they were before, when it failed.
func (m *Menu) switched(v mcpSwitched) {
	m.switching = false
	switch {
	case v.err != nil && v.servers == nil:
		m.toast = "✗ " + v.err.Error()
	case v.err != nil:
		m.info.MCP, m.info.MCPAllOff, m.toast = v.servers, v.allOff, "✗ "+v.err.Error()
	default:
		// Where they run from stays as it was read.
		from := map[string]MCPServer{}
		for _, s := range m.info.MCP {
			from[s.Name] = s
		}
		for n := range v.servers {
			f := from[v.servers[n].Name]
			v.servers[n].From, v.servers[n].Cached = f.From, f.Cached
		}

		m.info.MCP, m.info.MCPAllOff, m.toast = v.servers, v.allOff, v.toast
	}
	m.sortMCP()
	m.normalize()
}

// lastRow is the list's last row: Add a server.
func (m *Menu) lastRow() int { return len(m.mcpServers()) }

// hasAll says whether the list has its All servers row (above the
// servers, m.sel -1): there's a server of yardo's to turn off.
func (m *Menu) hasAll() bool {
	return slices.ContainsFunc(m.info.MCP, func(s MCPServer) bool { return s.Yardo })
}

// switchAct is space's act on the list's row sel (-1: All servers), or
// why there's none.
func (m *Menu) switchAct(sel int) (MCPAct, string) {
	if sel < 0 {
		if m.info.MCPAllOff {
			return MCPAct{Do: "on"}, ""
		}
		return MCPAct{Do: "off"}, ""
	}
	s := m.mcpServers()[sel]
	switch {
	case !s.Yardo:
		return MCPAct{}, ""
	case m.info.MCPAllOff:
		return MCPAct{}, "All servers are off: turn them on first (the All servers row)."
	case s.State == "off":
		return MCPAct{Do: "on", Entry: s.Entry}, ""
	}
	return MCPAct{Do: "off", Entry: s.Entry}, ""
}

func (m *Menu) isSpec(n string) bool {
	return slices.ContainsFunc(m.info.MCPSpecs, func(s MCPSpec) bool { return s.Name == n })
}

// taken are the names of the servers there are.
func (m *Menu) taken() []string {
	var out []string
	for _, s := range m.info.MCP {
		out = append(out, s.Name)
	}
	return out
}

// using are the servers of spec there are, by name.
func (m *Menu) using(spec string) []string {
	var out []string
	for _, s := range m.mcpServers() {
		if s.Spec == spec {
			out = append(out, s.Name)
		}
	}
	return out
}

// accountWord is what spec's servers sign in with, by name.
func accountWord(spec string) string {
	switch spec {
	case "aws":
		return "profile"
	case "k8s":
		return "context"
	}
	return "account"
}

// freeAccounts are spec's accounts (AWS profiles, Kubernetes contexts)
// that no server of it signs in with yet.
func (m *Menu) freeAccounts(spec string) []string {
	used := map[string]bool{}
	for _, s := range m.mcpServers() {
		if s.Spec == spec {
			used[s.Uses] = true
		}
	}
	var free []string
	if sp := m.specOf(spec); sp != nil {
		for _, a := range sp.Accounts {
			if !used[a] {
				free = append(free, a)
			}
		}
	}
	return free
}

// usesTable is what the servers of spec sign in with, and the accounts
// (AWS profiles, Kubernetes contexts) none of them does yet: what to
// tell another apart by when naming it. Nothing when spec has neither.
func (m *Menu) usesTable(spec string, w int) []string {
	what := accountWord(spec)
	var servers []*MCPServer
	for _, s := range m.mcpServers() {
		if s.Spec == spec {
			servers = append(servers, s)
		}
	}
	free := m.freeAccounts(spec)
	if len(servers) == 0 && len(free) == 0 {
		return nil
	}
	out := []string{""}
	if len(servers) > 0 {
		wide := len("server")
		for _, s := range servers {
			wide = max(wide, len(s.Name))
		}
		out = append(out, "  "+muted.Render(padTo("Server", wide+3)+strings.ToUpper(what[:1])+what[1:]))
		for _, s := range servers {
			uses := s.Uses
			if uses == "" {
				uses = muted.Render("—")
			}
			out = append(out, "  "+padTo(s.Name, wide+3)+uses)
		}
	}
	if len(free) > 0 {
		if len(servers) > 0 {
			out = append(out, "")
		}
		lead := fmt.Sprintf("No server uses these %ss yet: ", what)
		for _, l := range wrap(lead+strings.Join(free, ", "), w-4) {
			out = append(out, "  "+muted.Render(l))
		}
	}
	return out
}

// mcpAction is one of a server's actions: what it does, its label, a note.
type mcpAction struct{ id, label, note string }

func (m *Menu) mcpActions(s *MCPServer) []mcpAction {
	var out []mcpAction
	if s.State == "off" && s.Off == "tools-changed" {
		out = append(out, mcpAction{"recheck", "Check it again", "its tools changed since you approved it: their names and descriptions are checked"})
	}
	if s.Update != "" {
		out = append(out, mcpAction{"update", "Update it", fmt.Sprintf("to %s: checked first, this one stays until you approve it", shortRef(s.Update))})
	}
	if s.Yardo && (s.State == "failed" || s.State == "pending") && !m.info.MCPDown {
		out = append(out, mcpAction{"retry", "Try again", "registers it as its settings are now"})
	}
	switch {
	case !s.Yardo && s.State == "unlisted":
		out = append(out, mcpAction{"adopt", "Add to yardo's list", "and registers it"})
	case s.Yardo && m.info.MCPAllOff:
		// Back on with all of them, from the list.
	case s.Yardo && s.State == "off":
		out = append(out, mcpAction{"on", "Turn it on", "agents see its tools again; its settings are as they were"})
	case s.Yardo:
		out = append(out, mcpAction{"off", "Turn it off", "keeps its settings; agents stop seeing its tools"})
	}
	if s.Yardo {
		out = append(out, mcpAction{"edit", "Edit its settings", "each value and how to get it, then registers it"},
			mcpAction{"editfile", "Open its settings file", fmt.Sprintf("~/.mcp/%s/env in your editor, every option", s.Name)})
	} else {
		out = append(out, mcpAction{"edit", "Edit its settings", fmt.Sprintf("opens ~/.mcp/%s/env, then registers it", s.Name)})
	}
	if m.canRestart(s) {
		out = append(out, mcpAction{"restart", "Restart it", "afresh: its Docker containers removed, then registered again"})
	}
	if !m.info.MCPDown {
		if s.State != "nospec" && s.State != "retired" {
			out = append(out, mcpAction{"rename", "Rename it", "its settings move with it"})
		}
		out = append(out, mcpAction{"delete", "Delete it", "from the gateway, with its settings"})
	}
	return append(out, mcpAction{"back", "Back", ""})
}

// canRestart says whether s can be started afresh: yardo's, registered
// (or tried), and the gateway running.
func (m *Menu) canRestart(s *MCPServer) bool {
	return s.Yardo && !m.info.MCPDown && !m.info.MCPAllOff && !slices.Contains([]string{"off", "secret", "new", "nospec", "retired", "refused"}, s.State)
}

// orphansOf says whose the orphaned containers are: jira ×2, aws.
func (m *Menu) orphansOf() string {
	count := map[string]int{}
	var names []string
	for _, n := range m.info.MCPOrphans {
		if count[n] == 0 {
			names = append(names, n)
		}
		count[n]++
	}
	for i, n := range names {
		if count[n] > 1 {
			names[i] = fmt.Sprintf("%s ×%d", n, count[n])
		}
	}
	return strings.Join(names, ", ")
}

// mcpWord is how a server's state reads, styled.
func mcpWord(s *MCPServer) string {
	if s.LoginOut != "" && (s.State == "ok" || s.State == "failed" || s.State == "pending") {
		return yellow.Render(tui.Cur.Mark.Warn + " its AWS login ran out: " + s.LoginOut)
	}
	switch s.State {
	case "ok":
		return green.Render("● ready")
	case "secret":
		if len(s.Keys) > 2 {
			return accent.Render(fmt.Sprintf("○ needs %d values", len(s.Keys)))
		}
		return accent.Render("○ needs " + strings.Join(s.Keys, ", "))
	case "failed":
		return yellow.Render(tui.Cur.Mark.Warn + " didn't register: check its settings")
	case "held":
		return heldWord(s.Verdict)
	case "refused":
		if s.Detail == "unapproved" {
			return yellow.Render(tui.Cur.Mark.Warn + " refused: its spec changed since you approved it")
		}
		return yellow.Render(tui.Cur.Mark.Warn + " refused: its spec asks for " + s.Detail)
	case "pending":
		return accent.Render("○ not registered yet")
	case "nospec":
		return yellow.Render(tui.Cur.Mark.Warn + " no longer in the catalog")
	case "off":
		if s.Off == "all" {
			return muted.Render("○ off with all")
		}
		if s.Off == "tools-changed" {
			return yellow.Render(tui.Cur.Mark.Warn + " off: its tools changed since you approved it")
		}
		return muted.Render("○ off")
	case "unlisted":
		return muted.Render("· not on yardo's list")
	case "byhand":
		return green.Render("● on, added by hand")
	case "new":
		return muted.Render("· not set up yet: applies next")
	case "retired":
		return yellow.Render(fmt.Sprintf("%s retired: add %s instead", tui.Cur.Mark.Warn, s.Instead))
	}
	return muted.Render("· not checked")
}

func mcpType(s *MCPServer) string {
	if s.Spec == "" {
		return "own spec"
	}
	return s.Spec
}

// fromLine is where s runs from, and which of its image is here.
func fromLine(s *MCPServer) string {
	if s.Cached == "" {
		return "from " + s.From
	}
	return fmt.Sprintf("from %s · %s", s.From, s.Cached)
}

// examples names a few servers to add, and how many more there are.
func (m *Menu) examples() string {
	n := len(m.info.MCPSpecs)
	if n <= 3 {
		return "GitHub, Jira, Grafana"
	}
	return fmt.Sprintf("GitHub, Jira, Grafana and %d more", n-3)
}

func (m *Menu) mcpKey(k string, up, down, left, right bool) tea.Cmd {
	switch m.screen {
	case "mcp":
		n := len(m.mcpServers()) // the Add row is n, All servers -1
		top := 0
		if m.hasAll() {
			top = -1
		}
		switch {
		case k == "esc" || k == "q":
			if m.fromBoard {
				return m.quit(MenuResult{Kind: MenuTools})
			}
			m.back()
		case k == "c" && len(m.info.MCPOrphans) > 0:
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "cleanup"}})
		case up:
			m.sel = max(top, m.sel-1)
		case down:
			m.sel = min(m.lastRow(), m.sel+1)
		case k == " " || (k == "enter" && m.sel < 0):
			if m.sel >= n || m.switching {
				return nil
			}
			act, why := m.switchAct(m.sel)
			if why != "" {
				m.toast = why
			}
			if act.Do != "" {
				if act.Entry == "" {
					label := "Turn all servers " + act.Do
					m.dialog = &Dialog{Title: label + "?", YN: true, Sel: 1, Opts: [][2]string{{label + " (y)", "yes"}, {"Cancel (n)", "no"}}, On: func(v string) tea.Cmd {
						if v == "yes" {
							return m.switchNow(act)
						}
						return nil
					}}
					return nil
				}
				return m.switchNow(act)
			}
		case k == "r" && m.sel < 0:
			if m.info.MCPDown || m.info.MCPAllOff {
				m.toast = "Nothing to restart: the gateway is stopped, or all servers are off."
				return nil
			}
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "restart"}})
		case k == "r" && m.sel < n:
			s := m.mcpServers()[m.sel]
			if !m.canRestart(s) {
				m.toast = fmt.Sprintf("Nothing to restart: %s isn't running here.", s.Name)
				return nil
			}
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "restart", Entry: s.Entry}})
		case m.sel < 0:
		case k == "e" && m.sel < n:
			s := m.mcpServers()[m.sel]
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "edit", Entry: s.Entry}})
		case k == "d" && m.sel < n:
			// Delete, asked first (Keep it chosen); q comes back here.
			if !slices.ContainsFunc(m.mcpActions(m.mcpServers()[m.sel]), func(a mcpAction) bool { return a.id == "delete" }) {
				m.toast = "The gateway is stopped: start it first (Fix), then delete."
				return nil
			}
			m.mcpSel = m.sel
			m.askDelete(m.mcpServers()[m.sel])
		case k == "n" || (k == "enter" && m.sel == n):
			m.mcpSel = n
			m.screen, m.sel, m.addQuery = "mcp:add", m.addSel, nil
		case k == "enter" && m.mcpServers()[m.sel].State == "held":
			m.mcpSel = m.sel
			return m.openReview("mcp", m.mcpServers()[m.sel].Name)
		case k == "enter":
			m.mcpSel = m.sel
			m.screen, m.sel, m.serverFrom = "mcp:server", 0, ""
		}
	case "mcp:server":
		s := m.mcpServer()
		if s == nil {
			m.screen, m.sel = "mcp", 0
			return nil
		}
		as := m.mcpActions(s)
		has := func(id string) bool { return slices.ContainsFunc(as, func(a mcpAction) bool { return a.id == id }) }
		switch {
		case k == "esc" || k == "q":
			m.leaveServer()
		case k == "d" && has("delete"):
			m.askDelete(s)
		case k == "e":
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "edit", Entry: s.Entry}})
		case k == "r" && has("restart"):
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "restart", Entry: s.Entry}})
		case k == " " && !m.switching:
			act, why := m.switchAct(m.mcpSel)
			if why != "" {
				m.toast = why
			}
			if act.Do != "" {
				return m.switchNow(act)
			}
		case up:
			m.sel = max(0, m.sel-1)
		case down:
			m.sel = min(len(as)-1, m.sel+1)
		case k == "enter":
			switch as[m.sel].id {
			case "back":
				m.leaveServer()
			case "rename":
				m.screen, m.nameFor, m.renaming, m.name, m.nameErr = "mcp:name", s.Entry, true, []rune(s.Name), ""
			case "delete":
				m.askDelete(s)
			case "off", "on":
				cmd := m.switchNow(MCPAct{Do: as[m.sel].id, Entry: s.Entry})
				m.leaveServer()
				return cmd
			default:
				return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: as[m.sel].id, Entry: s.Entry}})
			}
		}
	case "mcp:spec":
		return m.specKey(k, up, down)
	}
	return nil
}

// leaveServer goes back from a server's screen to where it was opened
// from: its spec's screen, or the list.
func (m *Menu) leaveServer() {
	if m.serverFrom == "mcp:spec" && len(m.using(m.specFor)) > 0 {
		m.screen, m.sel = "mcp:spec", max(0, slices.Index(m.using(m.specFor), m.mcpServer().Name))
		return
	}
	m.screen, m.sel = "mcp", m.mcpSel
}

// askDelete asks before deleting s (Keep it chosen first).
func (m *Menu) askDelete(s *MCPServer) {
	entry := s.Entry
	m.dialog = &Dialog{Title: fmt.Sprintf("Delete %s?", s.Name), YN: true, Sel: 1,
		Lines: []string{fmt.Sprintf("It leaves the gateway, and ~/.mcp/%s (its settings and keys) is deleted.", s.Name), "This can't be undone."},
		Opts:  [][2]string{{"Delete (y)", "yes"}, {"Keep it (n)", "no"}},
		On: func(v string) tea.Cmd {
			if v != "yes" {
				return nil
			}
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "delete", Entry: entry}})
		}}
}

// nameKey types the name: every key is text but enter, esc, backspace.
func (m *Menu) nameKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyCtrlC:
		return m.quit(MenuResult{Kind: MenuQuit})
	case tea.KeyEsc:
		switch {
		case m.renaming:
			m.screen = "mcp:server"
		case len(m.using(m.nameFor)) > 0:
			m.screen, m.specFor, m.sel = "mcp:spec", m.nameFor, len(m.using(m.nameFor))
		default:
			m.screen, m.sel = "mcp:add", m.addSel
		}
	case tea.KeyBackspace, tea.KeyCtrlH:
		if len(m.name) > 0 {
			m.name = m.name[:len(m.name)-1]
		}
		m.nameErr = ""
	case tea.KeyRunes:
		m.name = append(m.name, msg.Runes...)
		m.nameErr = ""
	case tea.KeyEnter:
		entry, err := m.nameEntry()
		if err != nil {
			m.nameErr = sentence(err.Error())
			return nil
		}
		if m.renaming {
			return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "rename", Entry: m.nameFor, To: entry}})
		}
		return m.quit(MenuResult{Kind: MenuMCP, MCP: MCPAct{Do: "add", Entry: entry}})
	}
	return nil
}

// nameEntry is the entry the name typed makes, or why it can't.
func (m *Menu) nameEntry() (string, error) {
	if m.renaming {
		isSpec := m.isSpec
		if s := m.mcpServer(); s != nil && s.Spec == "" {
			// Its own spec, even named after a catalog one: any name.
			isSpec = func(n string) bool { return n != s.Entry && m.isSpec(n) }
		}
		return mcp.RenameEntry(m.nameFor, string(m.name), isSpec, m.taken())
	}
	return mcp.EntryFor(m.nameFor, string(m.name), m.isSpec, m.taken())
}

// sentence is msg with a capital and a full stop.
func sentence(msg string) string {
	if msg == "" {
		return ""
	}
	return fmt.Sprintf("%s%s.", strings.ToUpper(msg[:1]), msg[1:])
}

// window keeps line sel of lines in view, at most n of them: a line at
// an edge with more cut off past it says how many (↑ above, ↓ below).
// at is the line of lines each one shown is (-1: one that says more).
func window(lines []string, sel, n int) (shown []string, at []int) {
	start, end := windowStart(len(lines), sel, n), len(lines)
	if n > 0 {
		end = min(end, start+n)
	}
	for i := start; i < end; i++ {
		shown, at = append(shown, lines[i]), append(at, i)
	}
	if n < 3 {
		return shown, at
	}
	if start > 0 && sel != start {
		shown[0], at[0] = muted.Render(fmt.Sprintf("     ↑ %d more", start+1)), -1
	}
	if end < len(lines) && sel != end-1 {
		shown[len(shown)-1], at[len(at)-1] = muted.Render(fmt.Sprintf("     ↓ %d more", len(lines)-end+1)), -1
	}
	return shown, at
}

// windowStart is the first of l lines window shows, keeping sel in view.
func windowStart(l, sel, n int) int {
	if l <= n || n <= 0 {
		return 0
	}
	return min(max(0, sel-n/2), l-n)
}

// mcpAbout is how many lines the MCP servers screen keeps for the chosen
// server's details.
const mcpAbout = 3

// mcpPath is where an MCP screen is, from the home.
func (m *Menu) mcpPath() string {
	switch m.screen {
	case "mcp:server":
		if s := m.mcpServer(); s != nil {
			return "MCP servers › " + s.Name
		}
	case "mcp:add":
		return "MCP servers › Add a server"
	case "mcp:spec":
		return "MCP servers › Add a server › " + m.specTitleOf(m.specFor)
	case "mcp:name":
		if m.renaming {
			_, n, _ := mcp.Instance(m.nameFor)
			return "MCP servers › Rename " + n
		}
		return "MCP servers › Add " + m.nameFor
	}
	return "MCP servers"
}

// mcpKeys are an MCP screen's keys.
func (m *Menu) mcpKeys() []Key {
	switch m.screen {
	case "mcp:server":
		keys := []Key{{Key: "↑↓", What: "choose"}, {Key: "enter", What: "do it"}}
		if s := m.mcpServer(); s != nil && s.Yardo {
			keys = append(keys, Key{Key: "space", What: "on/off"})
		}
		return append(keys, Key{Key: "e", What: "edit"}, Key{Key: "d", What: "delete"})
	case "mcp:add":
		esc := "back"
		if len(m.addQuery) > 0 {
			esc = "clear"
		}
		return []Key{{Key: "type", What: "search", Keep: true}, {Key: "↑↓", What: "choose"}, {Key: "enter", What: "next", Keep: true}, {Key: "esc", What: esc, Keep: true}}
	case "mcp:spec":
		return []Key{{Key: "↑↓", What: "choose"}, {Key: "enter", What: "open"}, {Key: "n", What: "add another"}}
	case "mcp:name":
		return []Key{{Key: "enter", What: map[bool]string{true: "rename", false: "add"}[m.renaming]}, {Key: "esc", What: "back"}}
	}
	keys := []Key{{Key: "↑↓", What: "choose"}, {Key: "space", What: "on/off"},
		{Key: "enter", What: "open"}, {Key: "e", What: "edit its settings"}, {Key: "r", What: "restart"}, {Key: "d", What: "delete"}, {Key: "n", What: "add"}}
	if len(m.info.MCPOrphans) > 0 {
		// First, so a narrow footer keeps it.
		keys = slices.Insert(keys, 1, Key{Key: "c", What: "clean up", On: true})
	}
	return keys
}

// mcpView is the MCP screens' lines; room is how many lines the screen
// has for them. Its rows' hits are recorded from body line top.
func (m *Menu) mcpView(w, room int) []string {
	top := 1 // under the body's blank first line
	var b []string
	add := func(s ...string) { b = append(b, s...) }
	switch m.screen {
	case "mcp":
		ss := m.mcpServers()
		if m.info.MCPDown {
			add("  "+yellow.Render(tui.Cur.Mark.Warn+"  The gateway is stopped: fix it from Home first."), "")
		}
		if n := len(m.info.MCPOrphans); n > 0 {
			// A click on it cleans up, as c does.
			m.hits = append(m.hits, Hit{Y0: top + len(b), Y1: top + len(b), Key: "c"})
			add(fmt.Sprintf("  %s%s  %s", yellow.Render(tui.Cur.Mark.Warn+"  "+plural(n, "orphaned container", "orphaned containers")), muted.Render(fmt.Sprintf(" (%s): the gateway lost them, they still run.", m.orphansOf())), accentBd.Render("c cleans up")), "")
		}
		if len(ss) == 0 {
			add("  No MCP servers yet. Each one gives your coding agents tools:", fmt.Sprintf("  %s.", m.examples()), "")
		}
		var lines []string
		var rowOf []int
		row := func(n int, l string) {
			for len(rowOf) < len(lines) {
				rowOf = append(rowOf, -2)
			}
			rowOf = append(rowOf, n)
			lines = append(lines, l)
		}
		selLine := 0
		if m.hasAll() {
			on, all := 0, 0
			for _, s := range ss {
				if s.Yardo {
					all++
					if s.State != "off" {
						on++
					}
				}
			}
			word := green.Render("● on") + muted.Render(fmt.Sprintf(" · %d of %d", on, all))
			if m.info.MCPAllOff {
				word = accent.Render("○ off") + muted.Render(" · space turns them back on")
			}
			if m.sel < 0 {
				row(-1, fmt.Sprintf("  %s  %s", rowOn.Render(padTo(" › All servers", 21)), word))
			} else {
				row(-1, fmt.Sprintf("     %s  %s", padTo("All servers", 18), word))
			}
			lines = append(lines, "")
		}
		heading := false
		for n, s := range ss {
			if !s.Yardo && s.State != "held" && !heading {
				heading = true
				lines = append(lines, "", "     "+muted.Render("Also in ~/.mcp (not on yardo's list)"))
			}
			cols := fmt.Sprintf("%s  %s", padTo(mcpType(s), 13), mcpWord(s))
			name := padTo(s.Name, 18)
			if s.Yardo && m.info.MCPAllOff {
				// Dimmed: all are off; these come back with them.
				cols, name = fmt.Sprintf("%s  %s", muted.Render(padTo(mcpType(s), 13)), mcpWord(s)), muted.Render(name)
			}
			if s.State == "held" && s.Held != "" {
				cols += muted.Render("  " + s.Held)
			}
			if n == m.sel {
				selLine = len(lines)
				row(n, fmt.Sprintf("  %s  %s", rowOn.Render(padTo(" › "+s.Name, 21)), cols))
			} else {
				row(n, fmt.Sprintf("     %s  %s", name, cols))
			}
		}
		lines = append(lines, "")
		if m.sel == len(ss) {
			selLine = len(lines)
			row(len(ss), fmt.Sprintf("  %s  %s", rowOn.Render(padTo(" › + Add a server", 21)), muted.Render(m.examples())))
		} else {
			row(len(ss), fmt.Sprintf("     %s  %s", padTo("+ Add a server", 18), muted.Render(m.examples())))
		}
		for len(rowOf) < len(lines) {
			rowOf = append(rowOf, -2)
		}
		// The chosen server's details, under the list, in lines that don't
		// change in number: the rows never move.
		var about []string
		if m.sel < 0 {
			about = []string{"Turns every server off at once (agents see none of their tools), and back on: each as you left it."}
		} else if m.sel < len(ss) {
			s := ss[m.sel]
			about = wrap(s.About, max(20, w-8))
			if len(about) > mcpAbout-1 {
				about = append(about[:mcpAbout-2], runewidth.Truncate(strings.Join(about[mcpAbout-2:], " "), max(20, w-8), "…"))
			}
			if s.From != "" {
				about = append(about, runewidth.Truncate(fromLine(s), max(20, w-8), "…"))
			}
		}
		for len(about) < mcpAbout {
			about = append(about, "")
		}
		for n, l := range about {
			if l != "" {
				about[n] = "     " + muted.Render(l)
			}
		}
		n := room - len(b) - 3 - mcpAbout
		shown, at := window(lines, selLine, n)
		for c, l := range shown {
			if at[c] >= 0 && rowOf[at[c]] > -2 {
				m.hit(top+len(b), 0, 0, m.selects(rowOf[at[c]]))
			}
			add(l)
		}
		add("")
		add(about...)
		add("", "  "+muted.Render("Agents reach their tools through the gateway as <name>__<tool>."))
		return b
	case "mcp:server":
		s := m.mcpServer()
		if s == nil { // normalize goes back to the list first
			return nil
		}
		// Its spec, unless its name says it: opensearch, not "a opensearch
		// server" again.
		what := "from the catalog"
		switch {
		case s.Spec == "":
			what = "with its own spec"
		case s.Spec != s.Name && strings.ContainsRune("aeio", rune(s.Spec[0])):
			what = fmt.Sprintf("an %s server", s.Spec)
		case s.Spec != s.Name:
			what = fmt.Sprintf("a %s server", s.Spec)
		}
		if !s.Yardo {
			what += ", found in ~/.mcp"
		}
		add(fmt.Sprintf("  %s%s", bold.Render(s.Name), muted.Render(" · "+what)))
		if s.About != "" {
			add("  " + s.About)
		}
		if s.Note != "" {
			for _, l := range wrap(s.Note, w-4) {
				add("  " + l)
			}
		}
		if s.Login != "" {
			for _, l := range wrap(s.Login, w-4) {
				add("  " + muted.Render(l))
			}
		}
		if s.From != "" {
			add("  " + muted.Render(fromLine(s)))
		}
		add("  " + mcpWord(s))
		if s.Detail != "" {
			for _, l := range wrap(s.Detail, w-6) {
				add("    " + yellow.Render(l))
			}
		}
		add("  "+muted.Render(fmt.Sprintf("Settings in ~/.mcp/%s/env · tools show as %s__<tool>", s.Name, s.Name)), "")
		as := m.mcpActions(s)
		for n, a := range as {
			m.hit(top+len(b), 0, 0, m.selects(n))
			if n == m.sel {
				add(fmt.Sprintf("  %s  %s", rowOn.Render(padTo(" › "+a.label, 24)), muted.Render(a.note)))
			} else {
				add(fmt.Sprintf("     %s  %s", padTo(a.label, 21), muted.Render(a.note)))
			}
		}
		return b
	case "mcp:add":
		return m.addView(w, room, top)
	case "mcp:spec":
		return m.specView()
	case "mcp:name":
		add("  "+bold.Render("Name it"), fmt.Sprintf("  %s%s%s", accentBd.Render("› "), string(m.name), accent.Render("_")))
		if entry, err := m.nameEntry(); err == nil {
			_, n, _ := mcp.Instance(entry)
			add("    " + muted.Render(fmt.Sprintf("→ %s · its tools show as %s__<tool>, its settings go in ~/.mcp/%s", n, n, n)))
		} else {
			add("")
		}
		add("")
		if m.nameErr != "" {
			add("  " + yellow.Render(m.nameErr))
		} else if s := m.suggest(m.nameFor); !m.renaming && s != "" && string(m.name) == s {
			add("  " + muted.Render(fmt.Sprintf("Named after %s, which no %s server uses yet: keep it, or type another name.", s, m.nameFor)))
		} else if !m.renaming && len(m.using(m.nameFor)) > 0 {
			add("  " + muted.Render(fmt.Sprintf("There's a %s already: give this one a name such as work or prod.", m.nameFor)))
		} else if !m.renaming {
			add("  " + muted.Render(fmt.Sprintf("Enter keeps %s; another name, such as work, makes it %s-work.", m.nameFor, m.nameFor)))
		}
		if !m.renaming {
			add(m.usesTable(m.nameFor, w)...)
		}
		return b
	}
	return nil
}
