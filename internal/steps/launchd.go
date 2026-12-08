package steps

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// launchAgent is one of yardo's launchd agents on a Mac (what a systemd
// unit is on Linux): it runs as the user, in their GUI session.
type launchAgent struct {
	label string
	args  []string
	env   map[string]string
	// watch: run when one of these paths changes (else at login, kept
	// alive).
	watch []string
	log   string
}

// launchAgentPath is where label's plist goes.
func launchAgentPath(e *Env, label string) string {
	return filepath.Join(e.Home, "Library", "LaunchAgents", label+".plist")
}

// guiDomain is the user's launchd domain.
func guiDomain(e *Env) string { return fmt.Sprintf("gui/%d", e.UID) }

func plistStrings(b *strings.Builder, ss []string) {
	b.WriteString("\t<array>\n")
	for _, s := range ss {
		fmt.Fprintf(b, "\t\t<string>%s</string>\n", html.EscapeString(s))
	}
	b.WriteString("\t</array>\n")
}

func (a launchAgent) plist() []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`)
	fmt.Fprintf(&b, "\t<key>Label</key>\n\t<string>%s</string>\n", a.label)
	b.WriteString("\t<key>ProgramArguments</key>\n")
	plistStrings(&b, a.args)
	if len(a.env) > 0 {
		var ks []string
		for k := range a.env {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		b.WriteString("\t<key>EnvironmentVariables</key>\n\t<dict>\n")
		for _, k := range ks {
			fmt.Fprintf(&b, "\t\t<key>%s</key>\n\t\t<string>%s</string>\n", k, html.EscapeString(a.env[k]))
		}
		b.WriteString("\t</dict>\n")
	}
	if len(a.watch) > 0 {
		b.WriteString("\t<key>WatchPaths</key>\n")
		plistStrings(&b, a.watch)
	} else {
		b.WriteString("\t<key>RunAtLoad</key>\n\t<true/>\n\t<key>KeepAlive</key>\n\t<true/>\n")
	}
	if a.log != "" {
		fmt.Fprintf(&b, "\t<key>StandardOutPath</key>\n\t<string>%[1]s</string>\n\t<key>StandardErrorPath</key>\n\t<string>%[1]s</string>\n", html.EscapeString(a.log))
	}
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

// launchdState is label's state in the user's domain: "" when it isn't
// loaded, else launchctl's (running, not running, …).
func launchdState(ctx context.Context, e *Env, label string) string {
	out, err := e.Exec.Run(ctx, Cmd{Name: "launchctl", Args: []string{"print", guiDomain(e) + "/" + label}, AsUser: true})
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(out), "\n") {
		if s, ok := strings.CutPrefix(strings.TrimSpace(l), "state = "); ok {
			return s
		}
	}
	return "loaded"
}

// launchdCurrent: the plist is a's, and it's loaded (running, for one
// kept alive).
func launchdCurrent(ctx context.Context, e *Env, a launchAgent) bool {
	cur, err := os.ReadFile(e.Path(launchAgentPath(e, a.label)))
	if err != nil || !bytes.Equal(cur, a.plist()) {
		return false
	}
	st := launchdState(ctx, e, a.label)
	return st != "" && (len(a.watch) > 0 || st == "running")
}

// launchdEnsure writes a's plist and (re)loads it: a changed plist is
// loaded again; one not running is started.
func launchdEnsure(ctx context.Context, e *Env, a launchAgent) error {
	p := launchAgentPath(e, a.label)
	cur, _ := os.ReadFile(e.Path(p))
	changed := !bytes.Equal(cur, a.plist())
	if changed {
		if err := os.MkdirAll(filepath.Dir(e.Path(p)), 0o755); err != nil {
			return err
		}
		if err := writeFile(e.Path(p), a.plist(), 0o644); err != nil {
			return err
		}
	}
	target := guiDomain(e) + "/" + a.label
	st := launchdState(ctx, e, a.label)
	if st != "" && changed {
		// Not loaded after all is fine: it's loaded below.
		_, _ = e.run(ctx, Cmd{Name: "launchctl", Args: []string{"bootout", target}, AsUser: true})
		st = ""
	}
	if st == "" {
		if _, err := e.run(ctx, Cmd{Name: "launchctl", Args: []string{"bootstrap", guiDomain(e), p}, AsUser: true}); err != nil {
			return err
		}
	}
	if len(a.watch) == 0 && st != "running" {
		_, err := e.run(ctx, Cmd{Name: "launchctl", Args: []string{"kickstart", target}, AsUser: true})
		return err
	}
	return nil
}
