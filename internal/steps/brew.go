package steps

import (
	"context"
	"strings"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// --- brew --------------------------------------------------------------------

// brewStep installs Homebrew formulae and casks (after its taps), as the
// user: Homebrew refuses root. The runner batches them, as it does apt's.
type brewStep struct{ s catalog.Step }

func (b brewStep) Plan(*Env) []Action {
	var parts []string
	if len(b.s.Taps) > 0 {
		parts = append(parts, "tap "+strings.Join(b.s.Taps, " "))
	}
	if len(b.s.Formulae) > 0 {
		parts = append(parts, strings.Join(b.s.Formulae, " "))
	}
	if len(b.s.Casks) > 0 {
		parts = append(parts, "--cask "+strings.Join(b.s.Casks, " "))
	}
	return []Action{{"brew", strings.Join(parts, " · ")}}
}

func (b brewStep) Check(ctx context.Context, e *Env) (bool, error) {
	f, c := MissingBrew(ctx, e, b.s.Formulae, b.s.Casks)
	return len(f)+len(c) == 0, nil
}

func (b brewStep) Apply(ctx context.Context, e *Env) error {
	if err := BrewTap(ctx, e, b.s.Taps); err != nil {
		return err
	}
	f, c := MissingBrew(ctx, e, b.s.Formulae, b.s.Casks)
	return BrewInstall(ctx, e, f, c)
}

// Brew is the step's taps, formulae and casks (the runner batches them).
func (b brewStep) Brew() (taps, formulae, casks []string) { return b.s.Taps, b.s.Formulae, b.s.Casks }

// BrewEnv keeps Homebrew to the point: no hints, and no cleanup of other
// formulae's old versions in the middle of a run.
var BrewEnv = []string{"HOMEBREW_NO_ENV_HINTS=1", "HOMEBREW_NO_INSTALL_CLEANUP=1"}

// brewName is a formula's name as brew list shows it: a tapped one's
// (owner/tap/name) without its tap.
func brewName(f string) string { return f[strings.LastIndex(f, "/")+1:] }

// MissingBrew returns the formulae and casks that aren't installed.
func MissingBrew(ctx context.Context, e *Env, formulae, casks []string) (f, c []string) {
	have := func(kind string) map[string]bool {
		if ch := e.checks; ch != nil && ch.brew[kind] != nil {
			return ch.brew[kind]
		}
		m := map[string]bool{}
		out, _ := e.Exec.Run(ctx, Cmd{Name: "brew", Args: []string{"list", kind, "-1"}, AsUser: true, Env: BrewEnv})
		for _, l := range strings.Fields(string(out)) {
			m[l] = true
		}
		if ch := e.checks; ch != nil {
			if ch.brew == nil {
				ch.brew = map[string]map[string]bool{}
			}
			ch.brew[kind] = m
		}
		return m
	}
	if len(formulae) > 0 {
		fs := have("--formula")
		for _, x := range formulae {
			if !fs[brewName(x)] {
				f = append(f, x)
			}
		}
	}
	if len(casks) > 0 {
		cs := have("--cask")
		for _, x := range casks {
			if !cs[brewName(x)] {
				c = append(c, x)
			}
		}
	}
	return f, c
}

// BrewTap adds the taps that aren't there yet.
func BrewTap(ctx context.Context, e *Env, taps []string) error {
	if len(taps) == 0 {
		return nil
	}
	out, _ := e.Exec.Run(ctx, Cmd{Name: "brew", Args: []string{"tap"}, AsUser: true, Env: BrewEnv})
	have := map[string]bool{}
	for _, l := range strings.Fields(string(out)) {
		have[l] = true
	}
	for _, t := range taps {
		if have[t] {
			continue
		}
		if _, err := e.run(ctx, Cmd{Name: "brew", Args: []string{"tap", t}, AsUser: true, Env: BrewEnv}); err != nil {
			return err
		}
	}
	return nil
}

// BrewInstall installs formulae, then casks, each in one brew install.
func BrewInstall(ctx context.Context, e *Env, formulae, casks []string) error {
	if len(formulae) > 0 {
		if _, err := e.run(ctx, Cmd{Name: "brew", Args: append([]string{"install", "--quiet"}, formulae...), AsUser: true, Env: BrewEnv}); err != nil {
			return err
		}
	}
	if len(casks) > 0 {
		if _, err := e.run(ctx, Cmd{Name: "brew", Args: append([]string{"install", "--quiet", "--cask"}, casks...), AsUser: true, Env: BrewEnv}); err != nil {
			return err
		}
	}
	return nil
}
