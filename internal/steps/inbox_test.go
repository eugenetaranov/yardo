package steps

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

func TestInboxUnit(t *testing.T) {
	active := false
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "systemctl" && (c.Args[0] == "is-enabled" || c.Args[0] == "is-active") && !active {
			return nil, errors.New("inactive")
		}
		return nil, nil
	}}
	e := mcpEnv(t, x)
	e.Answers.MCPPort = 8081
	st := step(t, catalog.Step{Type: "go:inbox_unit"})
	if check(t, e, st) {
		t.Fatal("Check = true before anything is written")
	}
	apply(t, e, st)
	if got := read(t, e.Path(inboxUnit)); !strings.Contains(got, "ExecStart=/usr/local/bin/yardo inbox serve --dir ${INBOX_DIR} --listen 127.0.0.1:${INBOX_PORT}") || !strings.Contains(got, "User=%i") {
		t.Errorf("unit:\n%s", got)
	}
	if got := read(t, e.Path("/etc/yardo/inbox/ada.env")); got != "INBOX_DIR=/home/ada/inbox\nINBOX_PORT=10081\n" {
		t.Errorf("env = %q", got)
	}
	if got := read(t, e.Path("/etc/yardo/pages/ada.d/inbox.caddy")); !strings.Contains(got, "redir /inbox inbox/\nhandle_path /inbox/* {\n\treverse_proxy 127.0.0.1:10081\n}") {
		t.Errorf("snippet:\n%s", got)
	}
	if fi, err := os.Stat(e.Path("~/inbox")); err != nil || !fi.IsDir() {
		t.Errorf("~/inbox: %v", err)
	}
	cmds := strings.Join(x.commands(), "; ")
	for _, want := range []string{"systemctl restart yardo-inbox@ada", "systemctl try-restart yardo-pages@ada"} {
		if !strings.Contains(cmds, want) {
			t.Errorf("ran %s; want %s", cmds, want)
		}
	}
	active = true
	if !check(t, e, st) {
		t.Error("Check = false once applied")
	}
	// Applied again: nothing restarts.
	x.ran = nil
	apply(t, e, st)
	if cmds := strings.Join(x.commands(), "; "); strings.Contains(cmds, "restart") {
		t.Errorf("a second run restarted: %s", cmds)
	}
	put(t, e.Path("~/inbox/shot.png"), "png")
	p := &RemovePlan{}
	if err := st.(Undoer).PlanUndo(context.Background(), e, p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"/etc/yardo/inbox/ada.env", "/etc/yardo/pages/ada.d/inbox.caddy"} {
		if _, err := os.Stat(e.Path(f)); err == nil {
			t.Errorf("%s still there", f)
		}
	}
	if _, err := os.Stat(e.Path("~/inbox/shot.png")); err != nil {
		t.Error("removing took the user's files")
	}
	if cmds := strings.Join(x.commands(), "; "); !strings.Contains(cmds, "systemctl disable --now yardo-inbox@ada") {
		t.Errorf("ran %s", cmds)
	}
}

func TestInboxNotes(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "sh" && strings.HasSuffix(c.Args[1], " claude") {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	e := testEnv(t, x)
	put(t, e.Path("~/.claude/CLAUDE.md"), "# Mine\n\n"+pushing)
	st := step(t, catalog.Step{Type: "go:inbox_notes"})
	if check(t, e, st) {
		t.Fatal("Check = true before Apply")
	}
	apply(t, e, st)
	if got := read(t, e.Path("~/.claude/CLAUDE.md")); got != "# Mine\n\n"+pushing+"\n"+inboxNotes {
		t.Errorf("CLAUDE.md = %q", got)
	}
	if _, err := os.Stat(e.Path("~/.codex/AGENTS.md")); err == nil {
		t.Error("AGENTS.md written without Codex")
	}
	if !check(t, e, st) {
		t.Error("Check = false after Apply")
	}
	p := &RemovePlan{}
	if err := st.(Undoer).PlanUndo(context.Background(), e, p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, e.Path("~/.claude/CLAUDE.md")); got != "# Mine\n\n"+pushing {
		t.Errorf("CLAUDE.md after removal = %q", got)
	}
}

func TestWithBlock(t *testing.T) {
	for _, c := range []struct{ cur, block, want string }{
		{"", "B\n", "B\n"},
		{"top\n", "B\n", "top\n\nB\n"},
		{"top\n\n<b>\nold\n</b>\nend\n", "<b>\nnew\n</b>\n", "top\n\n<b>\nnew\n</b>\nend\n"},
		{"top\n\n<b>\nold\n</b>\n\nend\n", "", "top\n\nend\n"},
		{"top\n\n<b>\nold\n</b>\n", "", "top\n"},
		{"<b>\nold\n</b>\n", "", ""},
		{"top\n", "", "top\n"},
	} {
		out := map[string][]byte{}
		read := func(string) ([]byte, error) { return []byte(c.cur), nil }
		if err := withBlock(read, "f", "<b>", "</b>", c.block, out); err != nil {
			t.Fatal(err)
		}
		got, ok := out["f"]
		if !ok {
			got = []byte(c.cur)
		}
		if string(got) != c.want {
			t.Errorf("withBlock(%q, %q) = %q, want %q", c.cur, c.block, got, c.want)
		}
	}
}
