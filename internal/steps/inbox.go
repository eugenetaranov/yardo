package steps

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// The inbox: ~/pages the other way. A page at /inbox/ on the user's pages
// server where they drop, choose or paste files (screenshots) from their
// laptop's browser; yardo inbox serve (yardo-inbox@user, loopback only)
// saves them in ~/inbox, and the agents' notes say to look there.

const (
	inboxUnit   = "/etc/systemd/system/yardo-inbox@.service"
	inboxEnvDir = "/etc/yardo/inbox"
	// InboxDir is where uploads go, in the user's home.
	InboxDir = "~/inbox"
)

func init() {
	RegisterGo("inbox_unit", func(catalog.Step) Step { return inboxUnitStep{} })
	RegisterGo("inbox_notes", func(catalog.Step) Step { return inboxNotesStep{} })
}

// InboxPort is the user's upload server's port, on loopback: their pages
// port plus 1000 (10080 for the first user).
func InboxPort(e *Env) int { return PagesPort(e) + 1000 }

func inboxInstance(e *Env) string { return "yardo-inbox@" + e.User }

const inboxTemplate = `[Unit]
Description=yardo: %i's inbox (uploads to ~/inbox, at /inbox/ on their pages)
After=network.target

[Service]
Type=simple
User=%i
EnvironmentFile=/etc/yardo/inbox/%i.env
ExecStart=/usr/local/bin/yardo inbox serve --dir ${INBOX_DIR} --listen 127.0.0.1:${INBOX_PORT}
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
`

// inboxSnippet passes /inbox/ to the upload server. The redirect is
// relative: behind the gateway's /pages/ it stays under it.
func inboxSnippet(e *Env) string {
	return fmt.Sprintf(`# yardo: the inbox (yardo-inbox@%s). yardo rewrites this file.
redir /inbox inbox/
handle_path /inbox/* {
	reverse_proxy 127.0.0.1:%d
}
`, e.User, InboxPort(e))
}

func inboxSnippetPath(e *Env) string { return filepath.Join(pagesSnippets(e), "inbox.caddy") }

// --- go:inbox_unit -----------------------------------------------------------

type inboxUnitStep struct{}

func (inboxUnitStep) units(e *Env) []wantFile {
	return []wantFile{{inboxUnit, []byte(inboxTemplate), 0o644},
		{filepath.Join(inboxEnvDir, e.User+".env"), fmt.Appendf(nil, "INBOX_DIR=%s\nINBOX_PORT=%d\n", filepath.Join(e.Home, "inbox"), InboxPort(e)), 0o644}}
}

func (inboxUnitStep) snippet(e *Env) wantFile {
	return wantFile{inboxSnippetPath(e), []byte(inboxSnippet(e)), 0o644}
}

func (u inboxUnitStep) Plan(e *Env) []Action {
	return []Action{{"dir", InboxDir},
		{"unit", fmt.Sprintf("enable-now %s on 127.0.0.1:%d (%s)", inboxInstance(e), InboxPort(e), inboxUnit)},
		{"file", fmt.Sprintf("%s (/inbox/ on your pages; %s restarts)", inboxSnippetPath(e), pagesInstance(e))}}
}

func (u inboxUnitStep) Check(ctx context.Context, e *Env) (bool, error) {
	if fi, err := os.Stat(e.Path(InboxDir)); err != nil || !fi.IsDir() {
		return false, nil
	}
	for _, w := range append(u.units(e), u.snippet(e)) {
		if !same(e.Path(w.to), w) {
			return false, nil
		}
	}
	return systemctlStep{catalog.Step{Unit: inboxInstance(e)}}.Check(ctx, e)
}

// Down: the user's upload server is enabled but not running.
func (inboxUnitStep) Down(ctx context.Context, e *Env) (bool, string) {
	return unitDown(ctx, e, inboxInstance(e)), inboxInstance(e)
}

func (u inboxUnitStep) Apply(ctx context.Context, e *Env) error {
	dir := e.Path(InboxDir)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := e.chown(dir, e.UID, e.GID); err != nil {
			return err
		}
	}
	changed := false
	for _, w := range u.units(e) {
		if p := e.Path(w.to); !same(p, w) {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := writeFile(p, w.b, w.mode); err != nil {
				return err
			}
			changed = true
		}
	}
	inst := inboxInstance(e)
	cmds := [][]string{{"enable", "--now", inst}}
	if changed {
		cmds = [][]string{{"daemon-reload"}, {"enable", inst}, {"restart", inst}}
	}
	for _, args := range cmds {
		if _, err := e.run(ctx, Cmd{Name: "systemctl", Args: args}); err != nil {
			return err
		}
	}
	if w := u.snippet(e); !same(e.Path(w.to), w) {
		if err := os.MkdirAll(e.Path(pagesSnippets(e)), 0o755); err != nil {
			return err
		}
		if err := writeFile(e.Path(w.to), w.b, w.mode); err != nil {
			return err
		}
		if _, err := e.run(ctx, Cmd{Name: "systemctl", Args: []string{"try-restart", pagesInstance(e)}}); err != nil {
			return err
		}
	}
	return nil
}

// PlanUndo stops the upload server and takes /inbox/ off the pages;
// ~/inbox is the user's, and stays.
func (u inboxUnitStep) PlanUndo(_ context.Context, e *Env, p *RemovePlan) error {
	inst := inboxInstance(e)
	p.off(fmt.Sprintf("the %s service and /inbox/ on your pages", inst), func(ctx context.Context) error {
		_, _ = e.run(ctx, Cmd{Name: "systemctl", Args: []string{"disable", "--now", inst}})
		for _, f := range []string{filepath.Join(inboxEnvDir, e.User+".env"), inboxSnippetPath(e)} {
			if err := rmIfThere(e.Path(f)); err != nil {
				return err
			}
		}
		_, err := e.run(ctx, Cmd{Name: "systemctl", Args: []string{"try-restart", pagesInstance(e)}})
		return err
	})
	return nil
}

// --- go:inbox_notes ----------------------------------------------------------

const (
	inboxBegin = "<!-- yardo: inbox -->"
	inboxEnd   = "<!-- /yardo: inbox -->"
	inboxNotes = inboxBegin + `
## Screenshots and files from the user

- The user drops screenshots and files into ~/inbox from their browser
  (yardo's Inbox page). "My screenshot", "the last image", "what I just
  sent" and the like mean the newest file there: ls -t ~/inbox | head.
- Read an image with your file-reading tool, by its path.
- Files older than 7 days are removed: copy anything worth keeping.
` + inboxEnd + "\n"
)

// inboxNotesStep writes the inbox section in Claude Code's CLAUDE.md and
// Codex's and OpenCode's AGENTS.md, for those installed.
type inboxNotesStep struct{}

var agentNotes = [][2]string{{"claude", "~/.claude/CLAUDE.md"}, {"codex", "~/.codex/AGENTS.md"}, {"opencode", openCodeNotes}}

func (inboxNotesStep) Plan(*Env) []Action {
	return []Action{{"file", "~/.claude/CLAUDE.md, ~/.codex/AGENTS.md, ~/.config/opencode/AGENTS.md (a Screenshots section: ~/inbox)"}}
}

func readHome(e *Env) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		b, err := os.ReadFile(e.Path(p))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return b, err
	}
}

// want is each file to change, with its new text: the section in the
// installed agents' notes (block ""; out of every agent's).
func (inboxNotesStep) want(ctx context.Context, e *Env, block string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, a := range agentNotes {
		if block != "" && !has(ctx, e, a[0]) {
			continue
		}
		if block == "" {
			if _, err := os.Stat(e.Path(a[1])); err != nil {
				continue
			}
		}
		if err := withBlock(readHome(e), a[1], inboxBegin, inboxEnd, block, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s inboxNotesStep) Check(ctx context.Context, e *Env) (bool, error) {
	w, err := s.want(ctx, e, inboxNotes)
	return err == nil && len(w) == 0, err
}

func (s inboxNotesStep) Apply(ctx context.Context, e *Env) error {
	w, err := s.want(ctx, e, inboxNotes)
	if err != nil {
		return err
	}
	return writeAgentFiles(e, w)
}

func (s inboxNotesStep) PlanUndo(ctx context.Context, e *Env, p *RemovePlan) error {
	w, err := s.want(ctx, e, "")
	if err != nil || len(w) == 0 {
		return err
	}
	p.off("the Screenshots section in your agents' notes", func(context.Context) error { return writeAgentFiles(e, w) })
	return nil
}
