package ui

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

const secretTok = "f00dfeedf00dfeed"

// testConn is the screen with Tailscale up (the session's way in), a
// WireGuard profile stopped, NetBird not set up, the local network; a
// Who can reach this machine setting; Local settings' rows (All of it, SSH, Claude
// Code, the clipboard once); a token; a key to add. acts records what
// it did.
func testConn(acts *[]string) *Connection {
	nets := []Network{
		{ID: "tailscale", Name: "Tailscale", State: "up", Addr: "100.64.1.7", DNS: "vm.tail1234.ts.net", Via: true},
		{ID: "netbird", Name: "NetBird", State: "login"},
		{ID: "wg:office", Name: "office", Kind: "WireGuard", State: "down", Boot: "on", File: "/etc/wireguard/office.conf"},
		{ID: "local", Name: "Local network", Kind: "eth0", State: "up", Addr: "192.168.0.5"},
	}
	c := NewConnection(ConnData{
		Networks: nets,
		Setups: []Setup{
			{ID: "script", What: "All of it", How: "sh yardo-vm.sh  ·  one script", Lines: []string{"sh yardo-vm.sh"}},
			{ID: "ssh", What: "SSH", How: "ssh vm", Lines: []string{"Host vm", "  HostName 100.64.1.7"}, Say: []string{"Add it to ~/.ssh/config."}},
			{ID: "mcp-claude", What: "Claude Code", How: "claude mcp add vm", Token: "~/.mcp/clients/laptop.token",
				Lines: []string{`claude mcp add --transport http vm http://100.64.1.7:8081/mcp --header "Authorization: Bearer <token>"`}},
			{ID: "clipboard", What: "iTerm2 clipboard", How: "iTerm2  ·  copies here reach your computer", Once: true, Lines: []string{"defaults write"}},
		},
		Tokens:   []Token{{Name: "laptop", File: "~/.mcp/clients/laptop.token"}},
		Gateway:  true,
		WayBack:  "ssh ada@192.168.0.5 (local network)",
		CopyHint: "iTerm2 needs it allowed.",
	}, []AddKey{{Pub: "ssh-ed25519 AAAA ada@vm", Where: []string{"github.com: add it at github.com/settings/keys"}}})
	c.Hooks(ConnHooks{
		Act: func(id, act string) error {
			*acts = append(*acts, fmt.Sprintf("%s %s", act, id))
			if id == "wg:office" && act == "start" {
				return errors.New("systemctl start wg-quick@office: Job failed.\nRTNETLINK answers: File exists")
			}
			return nil
		},
		Read:        func() []Network { return nets },
		NewToken:    func(name string) error { *acts = append(*acts, "token "+name); return nil },
		RevokeToken: func(name string) error { *acts = append(*acts, "revoke "+name); return nil },
		Tokens:      func() []Token { return []Token{{Name: "laptop", File: "~/.mcp/clients/laptop.token"}} },
		ReadToken:   func(string) (string, error) { return secretTok + "\n", nil },
		Copy:        func(s string) error { *acts = append(*acts, "copy "+s); return nil },
	})
	c.access = []*BoardSetting{{Key: "mcp", Label: "MCP gateway", Value: "vpn", Choices: [][2]string{{"127.0.0.1", "this machine only"}, {"vpn", "this machine and your VPNs"}}}}
	c.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return c
}

// ck presses keys on c, running what they start (in the background) to
// its end, as the program would.
func ck(c *Connection, keys ...string) {
	for _, k := range keys {
		msg := keyMsg(k)
		if k == "space" {
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
		}
		_, cmd := c.Update(msg)
		drain(c, cmd)
	}
}

// drain runs cmd and gives c what it says (not ticks: they'd wait).
func drain(c *Connection, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch m := cmd().(type) {
	case tea.BatchMsg:
		for _, x := range m {
			drain(c, x)
		}
	case connMsg:
		_, next := c.Update(m)
		if _, tick := m.(connRead); !tick {
			drain(c, next)
		}
	}
}

func onConnRow(c *Connection, kind string, n int) {
	switch kind {
	case "setup", "once", "token", "newtoken":
		c.Show(LocalTab)
	default:
		c.Show(NetTab)
	}
	for i, r := range c.rows() {
		if r.kind == kind && r.n == n {
			c.sel = i
		}
	}
}

// Network lists every network with its state, address and name, and the
// session's own; Who can reach this machine's settings; the keys to add. Local
// settings: All of it first, the rest, then Once per computer, then the
// tokens by name and file; its rows open to their lines; never a token.
// Neither says Laptop. At 80 columns too.
func TestConnectionView(t *testing.T) {
	var acts []string
	c := testConn(&acts)
	for _, w := range []int{120, 80} {
		c.Update(tea.WindowSizeMsg{Width: w, Height: 40})
		c.Show(NetTab)
		c.sel = 0
		v := ansi.Strip(c.View())
		for _, want := range []string{"Home › Network", "Networks", "Tailscale", "● connected", "100.64.1.7", "← this session",
			"NetBird", "not set up", "Enter sets it up", "office", "○ stopped", "WireGuard", "starts at boot", "Local network",
			"+ Add a WireGuard or OpenVPN profile", "Who can reach this machine", "MCP gateway", "‹ this machine and your VPNs ›", "Keys to add", "github.com", "space stop"} {
			if !strings.Contains(v, want) {
				t.Errorf("%d columns: Network lacks %q:\n%s", w, want, v)
			}
		}
		for _, gone := range []string{"Claude Code", "Gateway tokens", "Laptop", "laptop"} {
			if strings.Contains(v, gone) {
				t.Errorf("%d columns: Network has %q:\n%s", w, gone, v)
			}
		}
		c.Show(LocalTab)
		c.sel = 0
		l := ansi.Strip(c.View())
		for _, want := range []string{"Home › Connect", "To use this machine", "All of it", "sh yardo-vm.sh", "SSH", "Claude Code",
			"Once per computer", "iTerm2 clipboard", "Gateway tokens", "~/.mcp/clients/laptop.token", "c copy"} {
			if !strings.Contains(l, want) {
				t.Errorf("%d columns: Connect lacks %q:\n%s", w, want, l)
			}
		}
		for _, gone := range []string{"Networks", "Keys to add", "Laptop", "From your"} {
			if strings.Contains(l, gone) {
				t.Errorf("%d columns: Connect has %q:\n%s", w, gone, l)
			}
		}
		// In order: All of it, SSH, Claude Code, Once per computer, the clipboard, the tokens.
		at := -1
		for _, s := range []string{"All of it", "SSH ", "Claude Code", "Once per computer", "iTerm2 clipboard", "Gateway tokens"} {
			if n := strings.Index(l, s); n < at {
				t.Errorf("%d columns: %s out of order:\n%s", w, s, l)
			} else {
				at = n
			}
		}
		for _, v := range []string{v, l} {
			for _, l := range strings.Split(v, "\n") {
				if ansi.StringWidth(l) > w {
					t.Errorf("%d columns: a line is %d wide: %q", w, ansi.StringWidth(l), l)
				}
			}
		}
	}
	// Enter on a Who can reach this machine row opens its screen (the app's).
	onConnRow(c, "access", 0)
	ck(c, "enter")
	if c.toAccess != 0 {
		t.Errorf("access: %d", c.toAccess)
	}
	c.toAccess = -1
	// Each tab keeps its row.
	onConnRow(c, "key", 0)
	c.Show(LocalTab)
	c.Show(NetTab)
	if c.row().kind != "key" {
		t.Errorf("Network's row: %+v", c.row())
	}
	onConnRow(c, "setup", 2)
	v := ansi.Strip(c.View())
	if !strings.Contains(v, "Bearer <token>") || strings.Contains(v, secretTok) {
		t.Errorf("claude row:\n%s", v)
	}
	ck(c, "c")
	if len(acts) != 1 || !strings.Contains(acts[0], "Bearer "+secretTok) || strings.Contains(ansi.Strip(c.View()), secretTok) {
		t.Errorf("copy: %v\n%s", acts, c.View())
	}
	if v := ansi.Strip(c.View()); !strings.Contains(v, "Copied it") || !strings.Contains(v, "Nothing copied? iTerm2 needs it allowed.") {
		t.Errorf("copied:\n%s", v)
	}
}

// Space stops the network the session came by only after a warning that
// names the way back, no by default; another stops at once. A start that
// fails says why on its row.
func TestConnectionStartStop(t *testing.T) {
	var acts []string
	c := testConn(&acts)
	onConnRow(c, "net", 0)
	ck(c, "space")
	if c.dialog == nil || len(acts) != 0 {
		t.Fatalf("no warning: %v", acts)
	}
	v := ansi.Strip(c.View())
	for _, want := range []string{"Stop Tailscale?", "this ends this session", "ssh ada@192.168.0.5 (local network)", "› Keep it running"} {
		if !strings.Contains(v, want) {
			t.Errorf("warning lacks %q:\n%s", want, v)
		}
	}
	ck(c, "enter")
	if len(acts) != 0 {
		t.Errorf("no by default: %v", acts)
	}
	ck(c, "space", "y")
	if len(acts) != 1 || acts[0] != "stop tailscale" || !strings.Contains(c.Toast(), "Tailscale stopped (still logged in") {
		t.Errorf("stop: %v %q", acts, c.Toast())
	}
	acts = nil
	c.d.Networks[0].Via = false
	ck(c, "space")
	if c.dialog != nil || len(acts) != 1 {
		t.Errorf("not the way in: asked (%v)", acts)
	}
	acts = nil
	onConnRow(c, "net", 2)
	ck(c, "space")
	if len(acts) != 1 || acts[0] != "start wg:office" {
		t.Fatalf("start: %v", acts)
	}
	if v := ansi.Strip(c.View()); !strings.Contains(v, "▲ failed") || !strings.Contains(v, "✗ RTNETLINK answers: File exists") || !strings.Contains(v, "journalctl -u wg-quick@office") {
		t.Errorf("failed:\n%s", v)
	}
	ck(c, "b")
	if acts[len(acts)-1] != "noboot wg:office" {
		t.Errorf("b: %v", acts)
	}
	// Unsure where the session came from: every stop warns.
	c.d.Unsure = true
	onConnRow(c, "net", 0)
	ck(c, "space")
	if c.dialog == nil || !strings.Contains(ansi.Strip(c.View()), "can't tell which network") {
		t.Errorf("unsure:\n%s", c.View())
	}
}

// d asks first, saying what goes and what stays: Tailscale's machine in
// the admin console; a profile's file.
func TestConnectionRemove(t *testing.T) {
	var acts []string
	c := testConn(&acts)
	c.d.Networks[0].Via = false
	onConnRow(c, "net", 0)
	ck(c, "d")
	if v := ansi.Strip(c.View()); !strings.Contains(v, "Remove Tailscale?") || !strings.Contains(v, "admin console until you delete it there") {
		t.Errorf("tailscale:\n%s", v)
	}
	ck(c, "n")
	onConnRow(c, "net", 2)
	ck(c, "d")
	if v := ansi.Strip(c.View()); !strings.Contains(v, "deletes its file, /etc/wireguard/office.conf") {
		t.Errorf("profile:\n%s", v)
	}
	ck(c, "y")
	if len(acts) != 1 || acts[0] != "remove wg:office" {
		t.Errorf("remove: %v", acts)
	}
	// Logged in: enter opens management. Not set up: nothing to remove;
	// enter leaves to set it up.
	onConnRow(c, "net", 0)
	ck(c, "enter")
	if c.ended || c.dialog == nil {
		t.Errorf("enter on a connected Tailscale: %+v", c.result)
	}
	ck(c, "esc")
	onConnRow(c, "net", 1)
	ck(c, "d")
	if c.dialog != nil {
		t.Error("d on NetBird not set up asked")
	}
	ck(c, "enter")
	if !c.ended || c.result != (ConnResult{Do: "login", ID: "netbird"}) {
		t.Errorf("enter: %+v", c.result)
	}
	c.ended = false
	ck(c, "n")
	if c.result.Do != "profile" {
		t.Errorf("n: %+v", c.result)
	}
	// The local network isn't yardo's to stop.
	c.ended, acts = false, nil
	onConnRow(c, "net", 3)
	ck(c, "space")
	if len(acts) != 0 || !strings.Contains(c.Toast(), "isn't yardo's to stop") {
		t.Errorf("local: %v %q", acts, c.Toast())
	}
}

// Tailscale by link: the link on its row (c copies it), polled until
// the login is done.
func TestConnectionLink(t *testing.T) {
	var acts []string
	c := testConn(&acts)
	c.d.Networks[0] = Network{ID: "tailscale", Name: "Tailscale", State: "login"}
	reads := 0
	linkPoll = time.Millisecond
	c.h.Link = func() (string, error) { return "https://login.tailscale.com/a/abc123", nil }
	c.h.Read = func() []Network {
		reads++
		n := Network{ID: "tailscale", Name: "Tailscale", State: "login"}
		if reads > 1 {
			n.State, n.Addr = "up", "100.64.1.7"
		}
		return []Network{n}
	}
	c.LinkLogin()
	drain(c, c.Init())
	onConnRow(c, "net", 0)
	if v := ansi.Strip(c.View()); !strings.Contains(v, "Log in at https://login.tailscale.com/a/abc123") || !strings.Contains(v, "waiting for login") {
		t.Fatalf("link:\n%s", v)
	}
	ck(c, "c")
	if acts[len(acts)-1] != "copy https://login.tailscale.com/a/abc123" {
		t.Errorf("c: %v", acts)
	}
	for range 2 {
		_, cmd := c.Update(connTick{})
		drain(c, cmd)
	}
	if c.linking || c.d.Networks[0].State != "up" || !strings.Contains(c.Toast(), "Tailscale is connected") {
		t.Errorf("after the login: linking %v, %+v, %q", c.linking, c.d.Networks[0], c.Toast())
	}
	// Leaving stops the poll.
	c.linking = true
	ck(c, "q")
	if _, cmd := c.Update(connTick{}); c.linking || cmd != nil {
		t.Error("still polling after q")
	}
}

// Tokens: n names a new one, d revokes one (asked first); a key to add is
// dismissed with d.
func TestConnectionTokens(t *testing.T) {
	var acts []string
	c := testConn(&acts)
	onConnRow(c, "newtoken", 0)
	ck(c, "enter", "c", "i", " ", "!")
	if !c.Typing() || !strings.Contains(ansi.Strip(c.View()), "Name: ci▏") {
		t.Fatalf("naming:\n%s", c.View())
	}
	ck(c, "enter")
	if len(acts) != 1 || acts[0] != "token ci" || c.Typing() {
		t.Errorf("made: %v", acts)
	}
	onConnRow(c, "token", 0)
	ck(c, "d")
	if v := ansi.Strip(c.View()); !strings.Contains(v, "Revoke laptop's token?") {
		t.Errorf("revoke:\n%s", v)
	}
	ck(c, "y")
	if acts[len(acts)-1] != "revoke laptop" || !strings.Contains(c.Toast(), "revoked") {
		t.Errorf("revoked: %v %q", acts, c.Toast())
	}
	var dropped string
	c.h.DropKey = func(pub string) error { dropped = pub; return nil }
	onConnRow(c, "key", 0)
	ck(c, "d")
	if v := ansi.Strip(c.View()); dropped != "" || !strings.Contains(v, "Dismiss the github.com key?") {
		t.Errorf("not asked:\n%s", v)
	}
	ck(c, "y")
	if dropped != "ssh-ed25519 AAAA ada@vm" || len(c.keys) != 0 {
		t.Errorf("key: %q %v", dropped, c.keys)
	}
}

// OSC 52 puts the text on the terminal's clipboard; under tmux, wrapped.
func TestOSC52(t *testing.T) {
	b := base64.StdEncoding.EncodeToString([]byte("Host vm\n  HostName 1.2.3.4"))
	if got := OSC52("Host vm\n  HostName 1.2.3.4", false); got != fmt.Sprintf("\x1b]52;c;%s\a", b) {
		t.Errorf("plain: %q", got)
	}
	if got := OSC52("x", true); got != "\x1bPtmux;\x1b\x1b]52;c;eA==\a\x1b\\" {
		t.Errorf("tmux: %q", got)
	}
}

// Network and Connect open their tabs; q comes back home, onto
// the tab; the strip and 1–7 go between them, each keeping its row.
// Enter on Who can reach this machine opens the menu's screen, its q back on
// Network.
func TestAppConnection(t *testing.T) {
	a := testApp()
	a.Conn.d.Networks = []Network{{ID: "local", Name: "Local network", State: "up", Addr: "10.0.0.5"}}
	a.Conn.d.Setups = []Setup{{ID: "ssh", What: "SSH", How: "ssh vm  ·  ada@10.0.0.5"}}
	a.Menu.setups = a.Conn.d.Setups
	for _, row := range []string{NetTab, LocalTab} {
		goTo(a, row)
		v := ansi.Strip(a.View())
		if !a.onConn || a.Conn.tab != row || !strings.Contains(v, map[string]string{NetTab: "[Network]", LocalTab: "[Connect]"}[row]) ||
			!strings.Contains(v, map[string]string{NetTab: "Local network", LocalTab: "ada@10.0.0.5"}[row]) {
			t.Fatalf("%s: not on its tab:\n%s", row, v)
		}
		ak(a, "q")
		if a.onConn || a.Menu.screen != "home" || a.Menu.rows()[a.Menu.sel].id != row {
			t.Errorf("%s: q: on %s, row %s", row, a.Menu.screen, a.Menu.rows()[a.Menu.sel].id)
		}
	}
	// Between them by number, each its own.
	_, ids := a.Menu.navTabs()
	ak(a, fmt.Sprint(slices.Index(ids, NetTab)+1))
	ak(a, fmt.Sprint(slices.Index(ids, LocalTab)+1))
	if !a.onConn || a.Conn.tab != LocalTab || !strings.Contains(a.View(), "[Connect]") {
		t.Errorf("1–7:\n%s", a.View())
	}
	ak(a, fmt.Sprint(slices.Index(ids, NetTab)+1))
	a.Conn.focus("access")
	ak(a, "enter")
	if a.onConn || a.Menu.screen != "access" || !strings.Contains(ansi.Strip(a.View()), "[Network]") {
		t.Fatalf("access:\n%s", a.View())
	}
	ak(a, "q")
	if !a.onConn || a.Conn.tab != NetTab || a.Conn.row().kind != "access" {
		t.Errorf("q on access: conn %v, %s", a.onConn, a.Conn.tab)
	}
	ak(a, "q")
	// Leaving to type: the app ends with it.
	goTo(a, NetTab)
	a.Conn.focus("net")
	if cmd := ak(a, "n"); !isQuit(cmd) || a.result.Conn == nil || a.result.Conn.Do != "profile" {
		t.Errorf("n: %+v", a.result)
	}
}

func TestNetworkActionMenus(t *testing.T) {
	var acts []string
	c := testConn(&acts)
	onConnRow(c, "net", 0)
	ck(c, "enter", "enter")
	if len(acts) != 0 || c.dialog != nil {
		t.Fatal("default action should be safe")
	}
	ck(c, "enter", "up", "up", "enter")
	if c.dialog == nil || c.dialog.Title != "Stop Tailscale?" || !strings.Contains(c.View(), "this ends this session") {
		t.Fatal(c.View())
	}
	ck(c, "esc")
	onConnRow(c, "net", 2)
	ck(c, "enter", "up", "up", "enter")
	if !slices.Equal(acts, []string{"noboot wg:office"}) {
		t.Fatal(acts)
	}
	ck(c, "enter")
	c.d.Networks[2].State = "up"
	ck(c, "up", "up", "up", "enter")
	if len(acts) != 1 || !strings.Contains(c.toast, "changed") {
		t.Fatal("acted on stale selection", acts)
	}
	onConnRow(c, "token", 0)
	ck(c, "enter", "down", "enter")
	if c.dialog == nil || c.dialog.Title != "Revoke laptop's token?" {
		t.Fatal(c.View())
	}
	ck(c, "enter")
	if len(acts) != 1 {
		t.Fatal("unexpected revocation")
	}
}
