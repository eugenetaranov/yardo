package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// After a test that didn't sign in, the account's screen says which key
// ssh offered (ssh -G: the user's ~/.ssh/config may pick another than
// yardo's), and offers what to do: copy the public key and add it on the
// host's page, test again, use another key, or edit ~/.ssh/config there,
// at the host's line.

// The follow-up's choices.
const (
	fixCopy   = "Copy its public key, and add it on the host"
	fixTest   = "Test again"
	fixKey    = "Use another key: one of yours, a pasted one, or a new one"
	fixConfig = "Edit ~/.ssh/config"
	fixBack   = "Back to the list"
)

// sshConfigRun runs ssh -G as user (tests replace it): ssh's settings for
// a host, as it would connect.
var sshConfigRun = func(ctx context.Context, user string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, _ := steps.UserCommand(ctx, user, append([]string{"ssh", "-G"}, args...)...).Output()
	return string(out)
}

// identityFiles are the identityfile lines of ssh -G's output, in order.
func identityFiles(out string) []string {
	var fs []string
	for _, l := range strings.Split(out, "\n") {
		if f, ok := strings.CutPrefix(strings.TrimSpace(l), "identityfile "); ok {
			fs = append(fs, strings.TrimSpace(f))
		}
	}
	return fs
}

// offered is the key ssh offers g's host, as the user: the first of its
// identity files that's there ("" none: an agent's, or none at all).
func (r *gitRun) offered(ctx context.Context, g gitAcct) string {
	args := []string{}
	if g.port != 0 && g.port != 22 {
		args = append(args, "-p", strconv.Itoa(g.port))
	}
	for _, f := range identityFiles(sshConfigRun(ctx, r.a.User, append(args, g.sshUser+"@"+g.host)...)) {
		if _, err := os.Stat(r.k.expand(f)); err == nil {
			return f
		}
	}
	return ""
}

// check tests g and, on a terminal, when it doesn't sign in, offers what
// to do about it.
func (r *gitRun) check(ctx context.Context, g gitAcct) error {
	t := r.test(ctx, g)
	if t.State == "ok" || !r.tty {
		return nil
	}
	r.asked = true
	return r.fix(ctx, g, t)
}

// fix offers what to do about g's test t, until it signs in or the user
// goes back.
func (r *gitRun) fix(ctx context.Context, g gitAcct, t gitTest) error {
	cfgLine := 0
	if cfg, err := os.ReadFile(r.k.expand("~/.ssh/config")); err == nil {
		if n, l := steps.UserSetsHost(cfg, g.id, g.host); n != "" {
			cfgLine = l
			fmt.Fprintf(r.out, "\nYour ~/.ssh/config sets %s (line %d): it decides the key ssh offers, not yardo.\n", n, l)
		}
	}
	key := r.offered(ctx, g)
	switch {
	case key == "":
		fmt.Fprintln(r.out, "ssh offers no key file to it: only an agent's keys, if one runs.")
	case key != g.key:
		fmt.Fprintf(r.out, "ssh offers it %s (yardo's is %s).\n", key, cmpOr(g.key, "none"))
	default:
		fmt.Fprintf(r.out, "ssh offers it %s.\n", key)
	}
	sel := fixCopy
	for t.State != "ok" {
		var opts []string
		if t.State == "refused" && key != "" {
			opts = append(opts, fixCopy)
		}
		opts = append(opts, fixTest)
		if g.kind != gitShared {
			opts = append(opts, fixKey)
		}
		opts = append(opts, fixConfig, fixBack)
		if cfgLine > 0 && sel == fixCopy {
			sel = fixConfig // the config decides: likely the thing to change
		}
		fmt.Fprintln(r.out)
		ch, err := r.k.chooseOne(fmt.Sprintf("%s doesn't sign in: what now?", g.label), opts, sel)
		if errors.Is(err, ui.ErrQuit) || ch == fixBack {
			return nil
		}
		if err != nil {
			return err
		}
		switch ch {
		case fixCopy:
			r.copyKey(g, key)
			sel = fixTest
		case fixTest:
			t = r.test(ctx, g)
		case fixKey:
			return r.replaceKey(ctx, g)
		case fixConfig:
			if err := r.editConfig(ctx, cfgLine); err != nil {
				fmt.Fprintln(r.out, "✗ "+err.Error())
				continue
			}
			key = r.offered(ctx, g)
			t, sel = r.test(ctx, g), fixTest
		}
	}
	return nil
}

// copyKey shows key's public half, puts it on the clipboard (the
// terminal's: the laptop's, over ssh), and says where to add it.
func (r *gitRun) copyKey(g gitAcct, key string) {
	pub, err := os.ReadFile(r.k.expand(key) + ".pub")
	if err != nil {
		fmt.Fprintf(r.out, "✗ No %s.pub to copy: ssh-keygen -y -f %s prints it.\n", key, key)
		return
	}
	s := strings.TrimSpace(string(pub))
	fmt.Fprintf(r.out, "\n%s\n\n", s)
	fmt.Fprint(r.out, ui.OSC52(s, os.Getenv("TMUX") != ""))
	fmt.Fprintln(r.out, "Copied (where the terminal lets programs copy; else select it above).")
	if p := keyPage(g); strings.HasPrefix(p, "https://") {
		fmt.Fprintf(r.out, "Add it at %s, then Test again.\n", p)
	} else {
		fmt.Fprintf(r.out, "To use it: %s; then Test again.\n", p)
	}
}

// editConfig opens ~/.ssh/config in the user's editor, at line (0: the
// top), as the user; one there isn't is made, 0600.
func (r *gitRun) editConfig(ctx context.Context, line int) error {
	path := r.k.expand("~/.ssh/config")
	if r.editFile != nil {
		return r.editFile(path, line)
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		c := steps.UserCommand(ctx, r.a.User, "sh", "-c", `mkdir -p -m 700 "$(dirname "$1")" && touch "$1" && chmod 600 "$1"`, "_", path)
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("making %s: %w: %s", path, err, out)
		}
	}
	args := editorFor(ctx, r.a.User, homeOf(r.a.User))
	if line > 0 && isVi(args[0]) {
		args = append(args, "+"+strconv.Itoa(line))
	}
	c := steps.UserCommand(ctx, r.a.User, append(args, path)...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("editing ~/.ssh/config: %w", err)
	}
	return nil
}

// isVi says whether an editor takes +LINE: vi, vim, nvim, nano, emacs,
// micro do.
func isVi(ed string) bool {
	switch filepath.Base(ed) {
	case "vi", "vim", "nvim", "nano", "emacs", "micro", "kak":
		return true
	}
	return false
}
