package steps

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// --- defaults ------------------------------------------------------------------

// defaultsStep sets a Mac's preferences (defaults write), as the user,
// then restarts the app that reads them (Dock, Finder), if one is named.
type defaultsStep struct{ s catalog.Step }

// domain is the domain as defaults takes it: -g for the global one.
func (d defaultsStep) domain() string {
	if d.s.Domain == "NSGlobalDomain" {
		return "-g"
	}
	return d.s.Domain
}

func (d defaultsStep) keys() []string {
	var ks []string
	for k := range d.s.Settings {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// arg is setting k as defaults write takes it (-bool true), and as
// defaults read prints it (1); {{home}} and the rest filled in a string.
func (d defaultsStep) arg(e *Env, k string) (typ, write, read string) {
	v := d.s.Settings[k]
	if s, ok := v.(string); ok {
		v = fill(e, s)
	}
	return defaultsArg(v)
}

func defaultsArg(v any) (typ, write, read string) {
	switch x := v.(type) {
	case bool:
		if x {
			return "-bool", "true", "1"
		}
		return "-bool", "false", "0"
	case int64:
		s := strconv.FormatInt(x, 10)
		return "-int", s, s
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		return "-float", s, s
	}
	s := fmt.Sprint(v)
	return "-string", s, s
}

func (d defaultsStep) Plan(e *Env) []Action {
	var kv []string
	for _, k := range d.keys() {
		_, w, _ := d.arg(e, k)
		kv = append(kv, k+"="+w)
	}
	a := []Action{{"defaults", d.s.Domain + " " + strings.Join(kv, " ")}}
	if d.s.Restart != "" {
		a = append(a, Action{"run", "killall " + d.s.Restart})
	}
	return a
}

// read is the key's value now (ok false: not set).
func (d defaultsStep) read(ctx context.Context, e *Env, k string) (string, bool) {
	out, err := e.Exec.Run(ctx, Cmd{Name: "defaults", Args: []string{"read", d.domain(), k}, AsUser: true})
	return string(bytes.TrimSpace(out)), err == nil
}

func (d defaultsStep) Check(ctx context.Context, e *Env) (bool, error) {
	for _, k := range d.keys() {
		_, _, want := d.arg(e, k)
		if cur, ok := d.read(ctx, e, k); !ok || cur != want {
			return false, nil
		}
	}
	return true, nil
}

func (d defaultsStep) Apply(ctx context.Context, e *Env) error {
	for _, k := range d.keys() {
		typ, w, _ := d.arg(e, k)
		if _, err := e.run(ctx, Cmd{Name: "defaults", Args: []string{"write", d.domain(), k, typ, w}, AsUser: true}); err != nil {
			return err
		}
	}
	if d.s.Restart != "" {
		// Not running is fine: it reads them when it starts.
		_, _ = e.run(ctx, Cmd{Name: "killall", Args: []string{d.s.Restart}, AsUser: true})
	}
	return nil
}

// planDefaultsUndo deletes each key that still has yardo's value (back to
// macOS's default); one changed since stays, and says so.
func planDefaultsUndo(ctx context.Context, e *Env, p *RemovePlan, s catalog.Step) {
	d := defaultsStep{s}
	var del []string
	for _, k := range d.keys() {
		_, _, want := d.arg(e, k)
		switch cur, ok := d.read(ctx, e, k); {
		case !ok:
		case cur != want:
			p.Keep = append(p.Keep, fmt.Sprintf("%s %s (changed since)", s.Domain, k))
		default:
			del = append(del, k)
		}
	}
	if len(del) == 0 {
		return
	}
	p.off(s.Domain+" "+strings.Join(del, " "), func(ctx context.Context) error {
		for _, k := range del {
			if _, err := e.run(ctx, Cmd{Name: "defaults", Args: []string{"delete", d.domain(), k}, AsUser: true}); err != nil {
				return err
			}
		}
		if s.Restart != "" {
			_, _ = e.run(ctx, Cmd{Name: "killall", Args: []string{s.Restart}, AsUser: true})
		}
		return nil
	})
}
