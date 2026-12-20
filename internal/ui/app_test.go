package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// testApp is the app on testMenu's items and testBoard's tabs.
func testApp() *App {
	m, b := testMenu(true), testBoard(false)
	d := AppData{Info: m.info, Sub: m.sub, Items: b.items, Settings: m.settings, Checked: true, Tabs: rawTabs(b)}
	a := NewApp(d, nil)
	a.Update(tea.WindowSizeMsg{Width: 110, Height: 40})
	return a
}

// rawTabs are b's tabs as the catalog has them, without Installed.
func rawTabs(b *Board) []Tab {
	var out []Tab
	for _, t := range b.tabs {
		if t.ID != InstalledTab {
			out = append(out, t)
		}
	}
	return out
}

// ak sends keys to the app, as press2 names them.
func ak(a *App, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "shift+tab":
			msg = tea.KeyMsg{Type: tea.KeyShiftTab}
		case "pgdown":
			msg = tea.KeyMsg{Type: tea.KeyPgDown}
		case "ctrl+c":
			msg = tea.KeyMsg{Type: tea.KeyCtrlC}
		default:
			msg = keyMsg(k)
		}
		_, cmd = a.Update(msg)
	}
	return cmd
}

// isQuit: cmd ends the program.
func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// onHome moves the home's cursor onto row id.
func onHome(a *App, id string) {
	a.Menu.need = -1
	for n, r := range a.Menu.rows() {
		if r.id == id {
			a.Menu.sel = n
		}
	}
}

// goTo opens the tab along the top with id, as a click on it does.
func goTo(a *App, id string) tea.Cmd { return a.goTab(id) }

// onNeedA moves the home's cursor onto Needs you's row id.
func onNeedA(a *App, id string) {
	a.Menu.need = slices.IndexFunc(a.Menu.needList(), func(r menuRow) bool { return r.id == id })
}

// Enter on Tools, then q: one program, the home back, no result.
func TestAppHop(t *testing.T) {
	a := testApp()
	if isQuit(goTo(a, "tools")) || !a.onBoard || !strings.Contains(ansi.Strip(a.View()), "[Tools 3 ✗]") {
		t.Fatalf("enter on Tools:\n%s", a.View())
	}
	if cmd := ak(a, "q"); isQuit(cmd) || a.onBoard || a.result.Board != nil || a.result.Quit {
		t.Fatalf("q on Tools: left %v, result %+v", isQuit(cmd), a.result)
	}
	if v := a.View(); !strings.Contains(v, "─ Machine ") || !strings.Contains(v, tabOn.Render("[Home]")) {
		t.Errorf("not the home:\n%s", v)
	}
}

// The tabs along the top, on every screen: 1 to 7 jump to them (not
// while typing, or in a question), a click opens one; the body starts
// under them, its clicks too.
func TestAppNav(t *testing.T) {
	a := testApp()
	lines := func() []string { return strings.Split(ansi.Strip(a.View()), "\n") }
	if l := lines(); !strings.Contains(l[1], "Tools") || !strings.Contains(l[1], "Network") || !strings.Contains(l[1], "Settings") || !strings.HasPrefix(strings.TrimSpace(l[2]), "───") {
		t.Fatalf("no tabs along the top:\n%s", strings.Join(l, "\n"))
	}
	n := func(id string) string {
		_, ids := a.Menu.navTabs()
		return fmt.Sprint(slices.Index(ids, id) + 1)
	}
	ak(a, n("settings"))
	if a.Menu.screen != "settings" || !strings.Contains(lines()[1], "[Settings]") {
		t.Fatalf("%s: on %s:\n%s", n("settings"), a.Menu.screen, a.View())
	}
	ak(a, n(NetTab))
	a.Conn.focus("access")
	ak(a, "enter") // Who can reach this machine: Home › Network › Who can reach this machine
	if l := lines(); !strings.Contains(l[0], "Network › Who can reach this machine") || strings.Contains(l[0], "Home") || !strings.Contains(l[1], "[Network]") {
		t.Errorf("a screen under a tab says where:\n%s", strings.Join(l[:2], "\n"))
	}
	ak(a, n("tools"))
	if !a.onBoard {
		t.Fatalf("%s: not on Tools:\n%s", n("tools"), a.View())
	}
	// Typing a search: the digit is the search's.
	ak(a, "/", n(NetTab))
	if !a.onBoard || a.Board.search == nil || *a.Board.search != n(NetTab) {
		t.Fatalf("typing: %v", a.onBoard)
	}
	ak(a, "esc", n(NetTab))
	if !a.onConn || a.Conn.tab != NetTab {
		t.Fatalf("%s: not on Network:\n%s", n(NetTab), a.View())
	}
	// A click on a tab along the top opens it.
	a.View()
	s := a.nav["tools"]
	a.Update(tea.MouseMsg{X: s.x0 + 1, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if !a.onBoard || a.onConn {
		t.Fatalf("click on Tools: board %v", a.onBoard)
	}
	// In a question, digits and ←→ are its own, its footer without the tabs.
	ak(a, "q")
	goTo(a, "tools")
	ak(a, "tab", "tab", "tab", "space", "q", "q")
	if a.dialog == nil {
		t.Fatalf("no question:\n%s", a.View())
	}
	ak(a, n("settings"), "right")
	if a.dialog == nil || a.Menu.screen != "home" || a.onBoard {
		t.Errorf("a digit or → left the question")
	}
	if l := lines(); strings.Contains(l[len(l)-1], "←→ tabs") {
		t.Errorf("tabs under a question: %q", l[len(l)-1])
	}
}

// ←→ (h l) on a tab's own screen go along the tabs, round at the ends,
// the footer saying so; on the board tab is its own lists; deeper, and
// in a search, ←→ are the screen's.
func TestAppArrows(t *testing.T) {
	a := testApp()
	_, ids := a.Menu.navTabs()
	foot := func() string {
		ls := strings.Split(ansi.Strip(a.View()), "\n")
		return ls[len(ls)-1]
	}
	if !strings.HasPrefix(foot(), " ←→ tabs") {
		t.Errorf("home's footer: %q", foot())
	}
	ak(a, "right")
	if !a.onBoard || !strings.HasPrefix(foot(), " ←→ tabs") || !strings.Contains(foot(), "tab next list") {
		t.Fatalf("→ from Home: board %v, %q", a.onBoard, foot())
	}
	tab := a.Board.tabID
	ak(a, "tab")
	if !a.onBoard || a.Board.tabID == tab {
		t.Errorf("tab on Tools: board %v, tab %s", a.onBoard, a.Board.tabID)
	}
	ak(a, "l")
	if a.onBoard || a.onConn || a.Menu.screen != "accounts" {
		t.Fatalf("l from Tools: on %s", a.Menu.screen)
	}
	ak(a, "l")
	if !a.onConn || a.Conn.tab != NetTab {
		t.Fatalf("l from Accounts: on %s", a.Conn.tab)
	}
	ak(a, "h", "h", "left", "left") // Network › Git › Tools › Home › the last
	if a.onBoard || a.onConn || a.Menu.screen != ids[len(ids)-1] {
		t.Errorf("← past Home: on %s (want %s)", a.Menu.screen, ids[len(ids)-1])
	}
	ak(a, "right")
	if a.Menu.screen != "home" {
		t.Errorf("→ past the last: on %s", a.Menu.screen)
	}
	// Deeper: ←→ pick a choice.
	ak(a, "left", "enter") // Settings: Accent colour
	if a.Menu.screen != "look" {
		t.Fatalf("enter on Accent colour: on %s", a.Menu.screen)
	}
	ak(a, "right")
	if a.Menu.screen != "look" || a.Menu.pick["accent"] != "green" || strings.Contains(foot(), "←→ tabs") {
		t.Errorf("→ on look: on %s, %q, %q", a.Menu.screen, a.Menu.pick["accent"], foot())
	}
	// A search on the board, typed or done: ←→ stay.
	ak(a, "esc", "esc")
	goTo(a, "tools")
	ak(a, "/", "n", "right")
	if !a.onBoard || a.Board.search == nil || !a.Board.typing {
		t.Fatalf("→ typing a search: board %v", a.onBoard)
	}
	ak(a, "enter", "right")
	if !a.onBoard || a.Board.search == nil || a.Board.typing {
		t.Errorf("→ in a search: board %v, typing %v", a.onBoard, a.Board.typing)
	}
}

// The tabs scroll to keep the selected one in view, saying some are
// hidden; only those shown are clicked. The selected one is in brackets,
// which show without colour.
func TestTabStrip(t *testing.T) {
	var tabs []tabItem
	for _, s := range []string{"Updates 3", "Tools 12", "MCP servers 5", "Skills", "Connection", "Settings", "Last run"} {
		tabs = append(tabs, tabItem{label: s})
	}
	l, spots := tabStrip(tabs, 0, 200)
	if strings.Contains(l, "‹") || strings.Contains(l, "›") || len(spots) != len(tabs) || !strings.Contains(ansi.Strip(l), "[Updates 3]") {
		t.Errorf("wide: %q %v", l, spots)
	}
	for sel := range tabs {
		l, spots := tabStrip(tabs, sel, 50)
		p := ansi.Strip(l)
		if ansi.StringWidth(l) > 50 || !strings.Contains(p, "["+tabs[sel].label+"]") {
			t.Errorf("%d: %q", sel, p)
		}
		if spots[0].n > 0 != strings.Contains(p, "‹") || spots[len(spots)-1].n < len(tabs)-1 != strings.HasSuffix(p, "›") {
			t.Errorf("%d: arrows: %q %v", sel, p, spots)
		}
		for _, s := range spots {
			if got := strings.TrimSpace(strings.Trim(string([]rune(p)[s.x0:s.x1]), "[]")); got != tabs[s.n].label {
				t.Errorf("%d: spot %v is %q", sel, s, got)
			}
		}
	}
}

// The header cuts the host and user, not the path, and says no empty
// one; a toast is coloured by its mark, in the look's marks.
func TestAppHeaderToast(t *testing.T) {
	h := ansi.Strip(header(HomeInfo{Host: "a-very-long-host-name.example.internal", User: "someone"}, "Settings › Who can reach this machine", 60))
	if !strings.HasSuffix(h, "Settings › Who can reach this machine ") || !strings.Contains(h, "…") || ansi.StringWidth(h) > 60 {
		t.Errorf("cut: %q", h)
	}
	if h := ansi.Strip(header(HomeInfo{}, "Home", 60)); strings.Contains(h, "·") {
		t.Errorf("empty host and user: %q", h)
	}
	t.Cleanup(func() { SetLook("classic", "#D97757") })
	SetLook("bridge", "")
	if got := ansi.Strip(toastLine("✗ it failed", 60)); got != " ✕ it failed" {
		t.Errorf("bridge's ✗: %q", got)
	}
	if got := toastLine("Saving…", 60); got != " Saving…" {
		t.Errorf("plain: %q", got)
	}
}

// esc always leaves a question; q picks its Q (quit) when it has one,
// which its footer says.
func TestDialogKeys(t *testing.T) {
	picked := ""
	d := &Dialog{Title: "Quit?", YN: true, Q: "yes", Opts: [][2]string{{"Quit without it (y)", "yes"}, {"Stay (n)", "no"}}, On: func(v string) tea.Cmd { picked = v; return nil }}
	keys := dialogKeys(d)
	if !slices.Contains(keys, Key{Key: "q", What: "quit without it", Keep: true}) || !slices.Contains(keys, Key{Key: "esc", What: "cancel", Keep: true}) {
		t.Errorf("keys: %v", keys)
	}
	p := d
	dialogKey(&p, "esc")
	if p != nil || picked != "" {
		t.Errorf("esc picked %q", picked)
	}
	p = d
	dialogKey(&p, "q")
	if picked != "yes" {
		t.Errorf("q picked %q", picked)
	}
	// The frame is closed, the options' labels at one place.
	ls := dialogLines(&Dialog{Title: "T", Lines: []string{"a line"}, Opts: [][2]string{{"One", "1"}, {"Two", "2"}}}, 60, 0, nil)
	for _, l := range ls {
		if ansi.StringWidth(l) != 59 {
			t.Errorf("width %d: %q", ansi.StringWidth(l), ansi.Strip(l))
		}
	}
	col := func(l, s string) int {
		p := ansi.Strip(l)
		return ansi.StringWidth(p[:strings.Index(p, s)])
	}
	if a, b := col(ls[2], "One"), col(ls[3], "Two"); a != b || !strings.HasSuffix(ansi.Strip(ls[1]), "│") {
		t.Errorf("labels at %d and %d:\n%s", a, b, ansi.Strip(strings.Join(ls, "\n")))
	}
}

// The board's queue stays across a hop home and back, its footer says
// so; q on the home asks once, then quits.
func TestAppQueueKept(t *testing.T) {
	a := testApp()
	goTo(a, "tools")
	ak(a, "tab", "tab", "tab", "space") // System: WireGuard
	if a.Board.queued() != 1 {
		t.Fatalf("not queued:\n%s", a.View())
	}
	tab := a.Board.tabID
	ak(a, "q")
	goTo(a, "tools")
	if a.Board.queued() != 1 || a.Board.tabID != tab || !strings.Contains(ansi.Strip(a.View()), "a apply 1") {
		t.Errorf("back on Tools: queued %d, tab %s (was %s)", a.Board.queued(), a.Board.tabID, tab)
	}
	ak(a, "q")
	if cmd := ak(a, "q"); isQuit(cmd) || a.dialog == nil || !strings.Contains(a.View(), "1 change isn't applied") {
		t.Fatalf("q with a queue:\n%s", a.View())
	}
	if cmd := ak(a, "q"); !isQuit(cmd) || !a.result.Quit {
		t.Errorf("q again: %+v", a.result)
	}
}

// Reload keeps the tab, the cursors and the queue but what the run did.
func TestAppReload(t *testing.T) {
	a := testApp()
	goTo(a, "tools")
	ak(a, "tab", "tab", "tab", "space") // System: WireGuard
	tab := a.Board.tabID
	reload := func(installed bool) {
		m, b := testMenu(true), testBoard(false)
		b.items[3].Picked = installed
		a.Reload(AppData{Info: m.info, Items: b.items, Tabs: rawTabs(b), Checked: true})
	}
	reload(false) // a run of something else
	if a.Board.tabID != tab || a.Board.items[3].Pending != "add" {
		t.Errorf("reload: tab %s, wg %q", a.Board.tabID, a.Board.items[3].Pending)
	}
	reload(true) // the run installed it
	if a.Board.items[3].Pending != "" {
		t.Errorf("reload after installing: wg %q", a.Board.items[3].Pending)
	}
}

// Typing on the home searches everything, live; its last row is the
// tools' own search, the board's filter.
func TestAppTypeOnHome(t *testing.T) {
	a := testApp()
	ak(a, "d")
	if a.onBoard || a.Menu.screen != "search" || string(a.Menu.query) != "d" {
		t.Fatalf("d: on %s, %q", a.Menu.screen, string(a.Menu.query))
	}
	ak(a, "o")
	if v := ansi.Strip(a.View()); string(a.Menu.query) != "do" || !strings.Contains(v, "Search › do") || !strings.Contains(v, "Docker Engine") {
		t.Errorf("do:\n%s", v)
	}
	for range len(a.Menu.results()) - 1 {
		ak(a, "down")
	}
	ak(a, "enter")
	if !a.onBoard || a.Board.search == nil || *a.Board.search != "do" {
		t.Errorf("the tools' search: board %v, %v", a.onBoard, a.Board.search)
	}
}

// The header's path and the footer, which keeps its keys while the
// board says something.
func TestAppChrome(t *testing.T) {
	a := testApp()
	goTo(a, "tools")
	ak(a, "tab", "tab") // DevOps
	if v := ansi.Strip(a.View()); strings.Contains(strings.Split(v, "\n")[0], "Tools") || !strings.Contains(v, "[DevOps") || !strings.Contains(v, "[Tools") {
		t.Errorf("header:\n%s", v)
	}
	ak(a, "a")
	v := a.View()
	ls := strings.Split(v, "\n")
	if !strings.Contains(ls[len(ls)-2], "Nothing queued") || !strings.Contains(ls[len(ls)-1], "? keys") || !strings.Contains(ls[len(ls)-1], "esc home") {
		t.Errorf("flash took the footer:\n%s", v)
	}
	if strings.Contains(v, " >[") {
		t.Errorf("a > pointer:\n%s", v)
	}
}

// One dialog: d on a tool and on an MCP server open the same frame,
// with y and n in the footer (the board's question before applying says
// what y does, and n goes back).
func TestAppDialog(t *testing.T) {
	a := testApp()
	a.Board.items[0].Removable = true
	goTo(a, "tools")
	ak(a, "tab", "tab", "d") // DevOps: Docker
	v := a.View()
	if !strings.Contains(v, "╭ Uninstall 1 tool?") || !strings.Contains(v, "y uninstall") || !strings.Contains(v, "n back") {
		t.Fatalf("uninstall:\n%s", v)
	}
	ak(a, "q")
	if a.Board.dialog != nil {
		t.Error("q didn't close it")
	}
	m := mcpMenu()
	m.openTab("mcp")
	mk(m, "d")
	v2 := m.View()
	if !strings.Contains(v2, "╭ Delete github?") || !strings.Contains(v2, "y yes") || !strings.Contains(v2, "n no") {
		t.Errorf("delete:\n%s", v2)
	}
}

// G goes to the last row, scrolled into view; PgDn a screenful.
func TestAppPaging(t *testing.T) {
	a := testApp()
	for n := range 40 {
		a.Board.items = append(a.Board.items, &BoardItem{ID: fmt.Sprintf("x%s%s", string(rune('a'+n%26)), string(rune('a'+n/26))), Label: fmt.Sprintf("Tool %s%s", string(rune('A'+n%26)), string(rune('A'+n/26))), Tab: "iac", Picked: true, State: "ok"})
	}
	goTo(a, "tools")
	ak(a, "G")
	rs := a.Board.rows()
	c, _ := a.Board.selected(rs)
	if c != len(rs)-1 || !strings.Contains(a.View(), "› [✓] Tool NB") {
		t.Errorf("G: on %d of %d\n%s", c, len(rs), a.View())
	}
	ak(a, "g")
	if c, _ := a.Board.selected(a.Board.rows()); c != 0 {
		t.Errorf("g: on %d", c)
	}
	ak(a, "pgdown")
	if c, _ := a.Board.selected(a.Board.rows()); c < 10 {
		t.Errorf("pgdown: on %d", c)
	}
}

// ? lists the screen's keys, then everyone's; q goes back, same row.
func TestAppKeys(t *testing.T) {
	a := testApp()
	goTo(a, "tools")
	ak(a, "down")
	c, _ := a.Board.selected(a.Board.rows())
	ak(a, "?")
	v := a.View()
	for _, want := range []string{"This screen", "space", "apply the queue", "uninstall the row", "search", "←→ h l", "Every screen", "PgUp PgDn", "Tools › Keys"} {
		if !strings.Contains(v, want) {
			t.Errorf("keys lack %q:\n%s", want, v)
		}
	}
	ak(a, "q")
	if c2, _ := a.Board.selected(a.Board.rows()); a.keys || !a.onBoard || c2 != c {
		t.Errorf("q: keys %v, board %v, row %d (was %d)", a.keys, a.onBoard, c2, c)
	}
}

// The mouse: a click on a tab opens it; on a row selects it, twice opens;
// on a footer key presses it; the wheel on the home moves in Needs you.
func TestAppMouse(t *testing.T) {
	a := testApp()
	at := time.Unix(1000, 0)
	a.now = func() time.Time { return at }
	click := func(x, y int) {
		a.View()
		a.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	}
	find := func(s string) (int, int) {
		for y, l := range strings.Split(ansi.Strip(a.View()), "\n") {
			if x := strings.Index(l, s); x >= 0 {
				return len([]rune(l[:x])), y
			}
		}
		t.Fatalf("no %q:\n%s", s, a.View())
		return 0, 0
	}
	goTo(a, "tools")
	x, y := find(" System ")
	click(x+2, y)
	if a.Board.tabID != "group:System" {
		t.Errorf("tab click: on %s", a.Board.tabID)
	}
	x, y = find("WireGuard server")
	click(x, y)
	if _, r := a.Board.selected(a.Board.rows()); r == nil || r.item.ID != "wg" || r.item.Pending != "" {
		t.Fatalf("row click: %+v", r)
	}
	at = at.Add(100 * time.Millisecond)
	click(x, y)
	if a.Board.dialog == nil {
		t.Fatalf("double-click didn't open the row:\n%s", a.View())
	}
	ak(a, "enter") // Install
	if a.Board.items[3].Pending != "add" {
		t.Errorf("install from its panel: %q", a.Board.items[3].Pending)
	}
	x, y = find("? keys")
	click(x, y)
	if !a.keys {
		t.Errorf("footer ? click:\n%s", a.View())
	}
	ak(a, "q", "q")
	// The wheel on the home: along Needs you and the quick actions; out
	// of them, no cursor to move.
	a.Menu.info.Dash = Dashboard{}
	onNeedA(a, "fix:docker")
	a.Update(tea.MouseMsg{X: 5, Y: 5, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if a.Menu.need != 3 {
		t.Errorf("wheel didn't move: %d", a.Menu.need)
	}
	onHome(a, "tools")
	a.Update(tea.MouseMsg{X: 5, Y: 5, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if a.Menu.need != -1 || a.Menu.rows()[a.Menu.sel].id != "tools" {
		t.Errorf("wheel off Needs you: need %d, on %s", a.Menu.need, a.Menu.rows()[a.Menu.sel].id)
	}
}

// testUpdates is the app with three tools that have newer versions; one
// (Go) is pinned when pinned.
func testUpdates(pinned bool) *App {
	a := testApp()
	for _, i := range a.Board.items {
		switch i.ID {
		case "docker":
			i.State, i.Updates, i.Source = "ok", []string{"docker-ce 27.1 → 27.2"}, "apt docker-ce"
		case "keys":
			i.State, i.Updates, i.Source = "ok", []string{"gh 2.60 → 2.62"}, "mise use -g gh"
		case "terraform":
			i.Pinned, i.Source = pinned, "mise use -g terraform"
		}
	}
	return a
}

// The home's Install N updates opens Tools on the To do tab with every
// update queued: a then y updates them all; space leaves one out; q goes
// home with the queue kept.
func TestAppUpdates(t *testing.T) {
	a := testUpdates(false)
	onNeedA(a, "updates")
	ak(a, "enter")
	v := ansi.Strip(a.View())
	if !a.onBoard || a.Board.tabID != UpdatesTab || !strings.Contains(v, "To do 3") {
		t.Fatalf("enter on Install 3 updates:\n%s", v)
	}
	for _, want := range []string{"[↑]", "will update: terraform 1.9.8 → 1.10.1 · mise", "docker-ce 27.1 → 27.2 · apt", "Queued (3): ↑ 3 updates", "a apply 3"} {
		if !strings.Contains(v, want) {
			t.Errorf("tab lacks %q:\n%s", want, v)
		}
	}
	if cmd := ak(a, "a", "y"); !isQuit(cmd) || a.result.Board == nil || a.result.Board.Kind != BoardApply ||
		strings.Join(a.result.Board.Updates, " ") != "docker terraform keys" || len(a.result.Board.Uninstalls) != 0 {
		t.Fatalf("result %+v", a.result.Board)
	}
	// Leave one out.
	a = testUpdates(false)
	onNeedA(a, "updates")
	ak(a, "enter", "space", "a", "y")
	if got := strings.Join(a.result.Board.Updates, " "); got != "terraform keys" {
		t.Errorf("updates %q", got)
	}
	// q: home, the queue kept.
	a = testUpdates(false)
	onNeedA(a, "updates")
	ak(a, "enter", "q")
	if a.onBoard || a.Board.queued() != 3 {
		t.Errorf("q: on board %v, queued %d", a.onBoard, a.Board.queued())
	}
	// u, from the home or Network: the same selection as Enter.
	for _, from := range []string{"home", "network"} {
		a = testUpdates(false)
		a.Open(from)
		ak(a, "u")
		if !a.onBoard || a.Board.tabID != UpdatesTab || a.Board.queued() != 3 {
			t.Errorf("u from %s: board %v, tab %s, queued %d", from, a.onBoard, a.Board.tabID, a.Board.queued())
		}
	}
	// One left out stays out when Updates opens again.
	a = testUpdates(false)
	onNeedA(a, "updates")
	ak(a, "enter", "space", "q")
	a.Open("home")
	ak(a, "u")
	if a.Board.queued() != 2 || a.Board.items[0].Pending != "" {
		t.Errorf("reopened: queued %d, docker %q", a.Board.queued(), a.Board.items[0].Pending)
	}
}

// A fix or a value in Needs you opens Tools' Updates tab on its tool's
// row, nothing queued; the keys open Network on them.
func TestAppNeedsYou(t *testing.T) {
	a := testApp()
	onNeedA(a, "key:keys:OPENAI_API_KEY")
	ak(a, "enter")
	if _, r := a.Board.selected(a.Board.rows()); !a.onBoard || a.Board.tabID != UpdatesTab || r == nil || r.item.ID != "keys" || a.Board.queued() != 0 {
		t.Fatalf("a value: board %v, tab %s, row %+v", a.onBoard, a.Board.tabID, r)
	}
	ak(a, "q")
	a.Conn.keys = []AddKey{{Pub: "ssh-ed25519 AAAA", Where: []string{"github.com: Settings › SSH keys"}}}
	a.Menu.info.Keys = a.Conn.keys
	onNeedA(a, "keys")
	ak(a, "enter")
	if !a.onConn || a.Conn.tab != NetTab || a.Conn.row().kind != "key" {
		t.Fatalf("keys: conn %v, %s", a.onConn, a.Conn.tab)
	}
	// Dismissed there, gone from Needs you.
	ak(a, "d", "y", "q")
	if slices.ContainsFunc(a.Menu.needList(), func(r menuRow) bool { return r.id == "keys" }) {
		t.Errorf("a dismissed key still needs you")
	}
}

// Space on another tab still uninstalls; arriving by tab queues nothing.
func TestAppUpdatesByTab(t *testing.T) {
	a := testUpdates(false)
	a.Board.items[1].Removable = true
	goTo(a, "tools")
	ak(a, "tab")
	if a.Board.tabID != UpdatesTab || a.Board.queued() != 0 {
		t.Fatalf("tab %s, queued %d", a.Board.tabID, a.Board.queued())
	}
	ak(a, "tab", "down", "space") // DevOps: Terraform
	if a.Board.items[1].Pending != "uninstall" {
		t.Errorf("space on DevOps: %q", a.Board.items[1].Pending)
	}
}

// A pinned tool says so, and space only says why.
func TestAppUpdatesPinned(t *testing.T) {
	a := testUpdates(true)
	onNeedA(a, "updates")
	ak(a, "enter")
	if a.Board.queued() != 2 || a.Board.items[1].Pending != "" {
		t.Fatalf("queued %d, terraform %q", a.Board.queued(), a.Board.items[1].Pending)
	}
	if v := ansi.Strip(a.View()); !strings.Contains(v, "pinned by your profile") {
		t.Errorf("no pinned note:\n%s", v)
	}
	ak(a, "down", "space")
	if a.Board.items[1].Pending != "" || !strings.Contains(a.View(), "pinned by your profile: it stays") {
		t.Errorf("space on pinned: %q\n%s", a.Board.items[1].Pending, a.View())
	}
}

// While a check runs, the tab says so; when it's done, it fills in; with
// nothing newer, the fixes stay, and with nothing to fix either, it goes
// and Installed is up. u on the tab checks again.
func TestAppUpdatesCheck(t *testing.T) {
	a := testApp()
	done := make(chan struct{})
	started := 0
	a.Menu.Checker(func() func() UpdatesMsg {
		started++
		return func() UpdatesMsg {
			<-done
			return UpdatesMsg{ByID: map[string][]string{"terraform": {"terraform 1.9.8 → 1.11.0"}, "keys": {"gh 2.60 → 2.62"}}, At: "09:05"}
		}
	})
	goTo(a, "tools")
	ak(a, "tab")
	if a.Board.tabID != UpdatesTab {
		t.Fatalf("tab %s", a.Board.tabID)
	}
	ak(a, "u")
	if started != 1 || !strings.Contains(a.View(), "Checking for updates…") {
		t.Fatalf("u: started %d\n%s", started, a.View())
	}
	close(done)
	a.Update(a.Menu.wait())
	v := ansi.Strip(a.View())
	if a.Board.tabID != UpdatesTab || !strings.Contains(v, "terraform 1.9.8 → 1.11.0") || !strings.Contains(v, "gh 2.60 → 2.62") {
		t.Fatalf("filled in:\n%s", v)
	}
	a.Update(UpdatesMsg{ByID: map[string][]string{}, At: "09:10"})
	if v := ansi.Strip(a.View()); a.Board.tabID != UpdatesTab || !strings.Contains(v, "No updates: everything is current.") || !strings.Contains(v, "stopped: docker isn't running") {
		t.Errorf("nothing newer, Docker to fix: tab %s\n%s", a.Board.tabID, v)
	}
	a.Board.items[0].State, a.Board.items[4].State = "ok", "ok"
	if a.View(); a.Board.tabID != InstalledTab {
		t.Errorf("nothing at all: tab %s", a.Board.tabID)
	}
}

// To do holds the fixes too, all queued from the home: a applies them
// with the updates, in one run, after review.
func TestAppFixes(t *testing.T) {
	a := testUpdates(false)
	a.Board.items[0].State = "drifted"
	onNeedA(a, "updates")
	ak(a, "enter")
	if a.Board.tabID != UpdatesTab || a.Board.items[0].Pending != "fix" {
		t.Fatalf("tab %s, docker %q", a.Board.tabID, a.Board.items[0].Pending)
	}
	if v := ansi.Strip(a.View()); !strings.Contains(v, "[~]") || !strings.Contains(v, "will repair: edited by hand") {
		t.Errorf("the fix:\n%s", v)
	}
	ak(a, "a", "y")
	r := a.result.Board
	if r == nil || r.Kind != BoardApply || strings.Join(r.Fixes, " ") != "docker" || len(r.Updates) == 0 {
		t.Errorf("a: %+v", r)
	}
}

// Reload keeps a queued update only while the tool still has one.
func TestAppReloadUpdates(t *testing.T) {
	a := testUpdates(false)
	onNeedA(a, "updates")
	ak(a, "enter")
	reload := func(updated bool) {
		b := testBoard(false)
		if updated {
			b.items[1].Updates = nil
		}
		a.Reload(AppData{Info: a.Menu.info, Items: b.items, Tabs: rawTabs(b), Checked: true})
	}
	reload(false)
	if a.Board.items[1].Pending != "update" {
		t.Errorf("reload: terraform %q", a.Board.items[1].Pending)
	}
	reload(true)
	if a.Board.items[1].Pending != "" {
		t.Errorf("reload after updating: terraform %q", a.Board.items[1].Pending)
	}
}

// Seven tabs at most, in the strip's order, fitting 80 columns; 7 is
// Settings. The footer's back is esc, but on the home, where q quits.
func TestAppSevenTabs(t *testing.T) {
	a := testApp()
	a.Menu.items = append(a.Menu.items, &BoardItem{ID: "mcpjungle", Picked: true, State: "ok"})
	a.Menu.setups = []Setup{{ID: "ssh", What: "SSH", How: "ssh vm"}}
	a.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	_, ids := a.Menu.navTabs()
	if s := strings.Join(ids, " "); s != "home tools accounts agents net local settings" {
		t.Fatalf("tabs: %s", s)
	}
	ls := strings.Split(ansi.Strip(a.View()), "\n")
	if !strings.Contains(ls[1], "Home") || !strings.Contains(ls[1], "Settings") || strings.Contains(ls[1], "›") {
		t.Errorf("the strip at 80 columns: %q", ls[1])
	}
	if !strings.HasSuffix(strings.TrimRight(ls[len(ls)-1], " "), "q quit") {
		t.Errorf("home's footer: %q", ls[len(ls)-1])
	}
	ak(a, "7")
	ls = strings.Split(ansi.Strip(a.View()), "\n")
	if a.Menu.screen != "settings" || !strings.HasSuffix(strings.TrimRight(ls[len(ls)-1], " "), "esc back") {
		t.Errorf("7: on %s, %q", a.Menu.screen, ls[len(ls)-1])
	}
	a.Menu.info.Mac = true
	if _, ids := a.Menu.navTabs(); slices.Contains(ids, NetTab) {
		t.Errorf("Network on a Mac: %v", ids)
	}
}
