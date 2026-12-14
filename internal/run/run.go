// Package run installs a plan: apt repositories and packages in one batch,
// then each item's other steps in order. An item fails at its first
// failing step; items that need it are skipped; the run goes on and
// reports every failure at the end.
package run

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/plan"
	"github.com/eugenetaranov/yardo/internal/steps"
)

// Progress shows one line per item; the terminal UI animates it.
type Progress interface {
	Start(title string)
	// Done ends the line: status is "ok", "done" (nothing to do), "fail"
	// or "skip"; detail is shown with it.
	Done(status, detail string)
}

// Plain is a Progress for logs and pipes.
type Plain struct{ W io.Writer }

func (p Plain) Start(string) {}

func (p Plain) Done(status, detail string) {
	mark := map[string]string{"ok": "✓", "done": "·", "fail": "✗", "skip": "-"}[status]
	fmt.Fprintf(p.W, "%s %s\n", mark, detail)
}

// Runner installs items against Env.
type Runner struct {
	// Identify supplies stable item IDs even for grouped or skipped steps.
	Identify func(label string, ids ...string)
	Env      *steps.Env
	Progress Progress
	// TailLines of a failed item's output are shown with the failure.
	TailLines int
	// More are the steps the caller runs after Run with Step (the zsh
	// completions): counted in the total.
	More int
	// n is the step on, of total: the progress line says "n of total".
	n, total int
}

func (r *Runner) identify(label string, ids ...string) {
	if r.Identify != nil {
		r.Identify(label, ids...)
	}
}

// begin starts the progress line of the step on, counted.
func (r *Runner) begin(title string) {
	if r.total > 0 {
		title = fmt.Sprintf("%d of %d · %s", r.n, r.total, title)
	}
	r.Progress.Start(title)
}

// Step starts one of the More steps: counted, as Run's are; its Done is
// the caller's.
func (r *Runner) Step(title string) {
	r.identify(title)
	r.n++
	r.begin(title)
}

// Record is a Progress that keeps each result line (for the home's Last
// run) and passes everything on to P.
type Record struct {
	OnDone func(Line)
	P      Progress
	mu     sync.Mutex
	Lines  []Line
}

// Line is a step's result line: its status (ok, done, fail, skip) and
// text; a failure's Tail is the end of what it printed.
type Line struct {
	Status string   `json:"status"`
	Text   string   `json:"text"`
	Tail   []string `json:"tail,omitempty"`
}

func (r *Record) Start(title string) { r.P.Start(title) }

func (r *Record) Done(status, detail string) {
	r.mu.Lock()
	text, tail, _ := strings.Cut(detail, "\n")
	l := Line{Status: status, Text: text}
	if tail != "" {
		l.Tail = strings.Split(tail, "\n")
	}
	r.Lines = append(r.Lines, l)
	if r.OnDone != nil {
		r.OnDone(l)
	}
	r.mu.Unlock()
	r.P.Done(status, detail)
}

// Pause pauses P, when it's Live.
func (r *Record) Pause() {
	if l, ok := r.P.(*Live); ok {
		l.Pause()
	}
}

// Result is what happened to each item.
type Result struct {
	Changed, Unchanged, Failed, Skipped []string
	// Errors holds each failed item's error and output tail.
	Errors map[string]string
}

// OK reports whether nothing failed.
func (r *Result) OK() bool { return len(r.Failed) == 0 }

type built struct {
	item  *catalog.Item
	steps []steps.Step
	err   error
}

func build(items []*catalog.Item) []built {
	out := make([]built, len(items))
	for i, it := range items {
		out[i].item = it
		for _, s := range it.Steps {
			st, err := steps.New(it.ID, s)
			if err != nil {
				out[i].err = err
				break
			}
			out[i].steps = append(out[i].steps, st)
		}
	}
	return out
}

// Run applies items in plan order, with the extra mise tools at the end
// of installing (before the first configure item).
func (r *Runner) Run(ctx context.Context, items []*catalog.Item, extraMise []string) *Result {
	res := &Result{Errors: map[string]string{}}
	failed := map[string]bool{}
	fail := func(id string, err error, out []byte) {
		failed[id] = true
		res.Failed = append(res.Failed, id)
		msg := err.Error()
		if tail := tailLines(out, r.TailLines); tail != "" {
			msg += "\n" + tail
		}
		res.Errors[id] = msg
	}
	b := build(items)
	// The steps: each item, each extra mise tool, the apt batch as one,
	// and the caller's.
	r.n, r.total = 1, len(b)+len(extraMise)+1+r.More
	pkgDone := r.batchApt(ctx, b, failed, fail)
	maps.Copy(pkgDone, r.batchBrew(ctx, b, failed, fail))

	apply := func(x built) {
		r.n++
		it := x.item
		title := label(it)
		r.identify(title, it.ID)
		if failed[it.ID] {
			r.Progress.Done("fail", fmt.Sprintf("%s: %s", title, firstLine(res.Errors[it.ID])))
			return
		}
		if why := skipReason(it, failed); why != "" {
			failed[it.ID] = true
			res.Skipped = append(res.Skipped, it.ID)
			r.Progress.Done("skip", fmt.Sprintf("%s (skipped: %s failed)", title, why))
			return
		}
		if x.err != nil {
			fail(it.ID, x.err, nil)
			r.Progress.Done("fail", fmt.Sprintf("%s: %s", title, x.err.Error()))
			return
		}
		r.begin(title)
		var out bytes.Buffer
		changed, err := r.applyItem(ctx, x, pkgDone, &out)
		switch {
		case err != nil:
			fail(it.ID, err, out.Bytes())
			r.Progress.Done("fail", title)
		case changed:
			res.Changed = append(res.Changed, it.ID)
			r.Progress.Done("ok", title)
		default:
			res.Unchanged = append(res.Unchanged, it.ID)
			r.Progress.Done("done", title+" (already done)")
		}
	}

	// Extra mise tools one by one: one that can't install doesn't stop the
	// others, and its failure names it.
	extra := func() {
		for _, tool := range extraMise {
			r.n++
			id, title := "mise:"+steps.MiseName(tool), "mise: "+tool
			r.identify(title, id)
			if failed[plan.MiseID] {
				res.Skipped = append(res.Skipped, id)
				r.Progress.Done("skip", title+" (skipped: mise failed)")
				continue
			}
			r.begin(title)
			if done, _ := steps.MiseHas(ctx, r.Env, []string{tool}); done {
				res.Unchanged = append(res.Unchanged, id)
				r.Progress.Done("done", title+" (already done)")
				continue
			}
			var out bytes.Buffer
			if err := r.withLog(&out, func() error { return steps.MiseUse(ctx, r.Env, []string{tool}) }); err != nil {
				if hint := miseBuildHint(tool, out.Bytes()); hint != "" {
					err = fmt.Errorf("%w\n%s", err, hint)
				}
				fail(id, err, out.Bytes())
				r.Progress.Done("fail", title)
				continue
			}
			res.Changed = append(res.Changed, id)
			r.Progress.Done("ok", title)
		}
	}

	// Installing, the extra mise tools, then configuring.
	n := plan.Configuring(items)
	for i, x := range b {
		if i == n {
			extra()
		}
		apply(x)
	}
	if n == len(b) {
		extra()
	}
	return res
}

// skipReason names the failed item it needs, or "".
func skipReason(it *catalog.Item, failed map[string]bool) string {
	for _, n := range it.Needs {
		if failed[n] {
			return n
		}
	}
	if it.UsesMise() && failed[plan.MiseID] {
		return plan.MiseID
	}
	return ""
}

// applyItem runs an item's steps; apt steps were batched (pkgDone).
func (r *Runner) applyItem(ctx context.Context, x built, pkgDone map[string]bool, out *bytes.Buffer) (changed bool, err error) {
	var always []steps.Step
	err = r.withLog(out, func() error {
		for _, st := range x.steps {
			if batched(st) {
				continue // apt repos and packages went in the batch
			}
			if a, ok := st.(steps.Always); ok && a.Always() {
				always = append(always, st)
				continue
			}
			if f, ok := st.(steps.Follower); ok && f.Follows() {
				if !changed {
					continue
				}
			} else {
				done, err := st.Check(ctx, r.Env)
				if err != nil {
					return err
				}
				if done {
					continue
				}
			}
			if err := st.Apply(ctx, r.Env); err != nil {
				return err
			}
			changed = true
		}
		for _, st := range always {
			if err := st.Apply(ctx, r.Env); err != nil && r.Env.Note != nil {
				r.Env.Note(fmt.Sprintf("%s: %v", label(x.item), err))
			}
		}
		return nil
	})
	if pkgDone[x.item.ID+"\x00changed"] {
		changed = true
	}
	return changed, err
}

func batched(st steps.Step) bool {
	switch st.(type) {
	case interface{ Packages(*steps.Env) []string }, interface{ Repo() bool }, steps.BeforeApt, brewer:
		return true
	}
	return false
}

// withLog sends the env's command log to the real log and to out.
func (r *Runner) withLog(out *bytes.Buffer, f func() error) error {
	old := r.Env.Log
	if old != nil {
		r.Env.Log = io.MultiWriter(old, out)
	} else {
		r.Env.Log = out
	}
	defer func() { r.Env.Log = old }()
	return f()
}

// batchApt adds every repository in the plan (and applies the BeforeApt
// steps), refreshes the lists once,
// and installs every missing package in one transaction. When that fails,
// each item's packages are retried alone so the failure lands on its item.
// It returns "id\x00changed" for each item something was added for.
func (r *Runner) batchApt(ctx context.Context, b []built, failed map[string]bool, fail func(string, error, []byte)) map[string]bool {
	settled := map[string]bool{}
	var out bytes.Buffer
	reposChanged := false
	for _, x := range b {
		for _, st := range x.steps {
			_, repo := st.(interface{ Repo() bool })
			if _, pre := st.(steps.BeforeApt); !repo && !pre {
				continue
			}
			done, _ := st.Check(ctx, r.Env)
			if done {
				continue
			}
			title := label(x.item) + ": setting up before the apt install"
			if repo {
				title = label(x.item) + ": adding its apt repository"
			}
			r.identify(title, x.item.ID)
			r.begin(title)
			out.Reset()
			if err := r.withLog(&out, func() error { return st.Apply(ctx, r.Env) }); err != nil {
				r.Progress.Done("fail", title)
				fail(x.item.ID, err, out.Bytes())
				break
			}
			r.Progress.Done("ok", title)
			reposChanged = reposChanged || repo
			settled[x.item.ID+"\x00changed"] = true
		}
	}

	need := map[string][]string{} // item → missing packages
	var all []string
	seen := map[string]bool{}
	for _, x := range b {
		if failed[x.item.ID] || skipReason(x.item, failed) != "" {
			continue
		}
		var pkgs []string
		for _, st := range x.steps {
			if p, ok := st.(interface{ Packages(*steps.Env) []string }); ok {
				pkgs = append(pkgs, p.Packages(r.Env)...)
			}
		}
		if len(pkgs) == 0 {
			continue
		}
		missing, _ := steps.MissingPackages(ctx, r.Env, pkgs)
		settled[x.item.ID] = true
		if len(missing) == 0 {
			continue
		}
		need[x.item.ID] = missing
		settled[x.item.ID+"\x00changed"] = true
		for _, p := range missing {
			if !seen[p] {
				seen[p] = true
				all = append(all, p)
			}
		}
	}
	if len(all) == 0 && !reposChanged {
		return settled
	}
	out.Reset()
	r.identify("apt: updating the package lists", slices.Sorted(maps.Keys(need))...)
	r.begin("apt: updating the package lists")
	err := r.withLog(&out, func() error { return steps.AptUpdate(ctx, r.Env) })
	if err == nil {
		r.Progress.Done("ok", "apt: package lists updated")
		if len(all) > 0 {
			r.identify("apt: install packages", slices.Sorted(maps.Keys(need))...)
			r.begin(fmt.Sprintf("apt: installing %d packages (%s)", len(all), strings.Join(all, " ")))
			err = r.withLog(&out, func() error { return steps.AptInstall(ctx, r.Env, all) })
		}
	}
	if err == nil {
		if len(all) > 0 {
			r.Progress.Done("ok", fmt.Sprintf("apt: %d packages installed", len(all)))
		}
		return settled
	}
	msg := "apt: one transaction failed; retrying item by item"
	if tail := tailLines(out.Bytes(), 5); tail != "" {
		msg += "\n" + tail
	}
	r.Progress.Done("fail", msg)
	for _, x := range b {
		pkgs := need[x.item.ID]
		if len(pkgs) == 0 {
			continue
		}
		var o bytes.Buffer
		if err := r.withLog(&o, func() error { return steps.AptInstall(ctx, r.Env, pkgs) }); err != nil {
			fail(x.item.ID, err, o.Bytes())
		}
	}
	return settled
}

// brewer is a brew step: its taps, formulae and casks.
type brewer interface {
	Brew() (taps, formulae, casks []string)
}

// batchBrew adds every tap in the plan, then installs every missing
// formula in one brew install and every missing cask in another. When
// that fails, each item's are retried alone so the failure lands on its
// item. It returns "id\x00changed" for each item something was added for.
func (r *Runner) batchBrew(ctx context.Context, b []built, failed map[string]bool, fail func(string, error, []byte)) map[string]bool {
	settled := map[string]bool{}
	type want struct{ formulae, casks []string }
	need := map[string]want{}
	var formulae, casks []string
	var out bytes.Buffer
	for _, x := range b {
		if failed[x.item.ID] || skipReason(x.item, failed) != "" {
			continue
		}
		var w want
		for _, st := range x.steps {
			br, ok := st.(brewer)
			if !ok {
				continue
			}
			taps, f, c := br.Brew()
			out.Reset()
			if err := r.withLog(&out, func() error { return steps.BrewTap(ctx, r.Env, taps) }); err != nil {
				fail(x.item.ID, err, out.Bytes())
				break
			}
			mf, mc := steps.MissingBrew(ctx, r.Env, f, c)
			w.formulae, w.casks = append(w.formulae, mf...), append(w.casks, mc...)
		}
		if failed[x.item.ID] || len(w.formulae)+len(w.casks) == 0 {
			continue
		}
		need[x.item.ID] = w
		settled[x.item.ID+"\x00changed"] = true
		formulae, casks = append(formulae, w.formulae...), append(casks, w.casks...)
	}
	formulae, casks = slices.Compact(slices.Sorted(slices.Values(formulae))), slices.Compact(slices.Sorted(slices.Values(casks)))
	if len(formulae)+len(casks) == 0 {
		return settled
	}
	all := append(append([]string{}, formulae...), casks...)
	title := fmt.Sprintf("brew: installing %d (%s)", len(all), strings.Join(all, " "))
	r.identify("brew: install packages", slices.Sorted(maps.Keys(need))...)
	r.begin(title)
	out.Reset()
	if err := r.withLog(&out, func() error { return steps.BrewInstall(ctx, r.Env, formulae, casks) }); err == nil {
		r.Progress.Done("ok", fmt.Sprintf("brew: %d installed", len(all)))
		return settled
	}
	msg := "brew: one install failed; retrying item by item"
	if tail := tailLines(out.Bytes(), 5); tail != "" {
		msg += "\n" + tail
	}
	r.Progress.Done("fail", msg)
	for _, x := range b {
		w, ok := need[x.item.ID]
		if !ok {
			continue
		}
		// What the batch got in before it failed is there now.
		f, c := steps.MissingBrew(ctx, r.Env, w.formulae, w.casks)
		var o bytes.Buffer
		if err := r.withLog(&o, func() error { return steps.BrewInstall(ctx, r.Env, f, c) }); err != nil {
			fail(x.item.ID, err, o.Bytes())
		}
	}
	return settled
}

func label(it *catalog.Item) string {
	if it.Label != "" {
		return it.Label
	}
	return it.ID
}

func tailLines(b []byte, n int) string {
	if n <= 0 || len(b) == 0 {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i, l := range lines {
		lines[i] = "    " + l
	}
	return strings.Join(lines, "\n")
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// sourceBuild matches mise's output when it built a tool from source and
// the build failed (an asdf or vfox plugin compiling it).
var sourceBuild = regexp.MustCompile(`(?i)autogen\.sh|configure: error|aclocal|automake|make(\[\d+\])?: \*\*\*|Failed to install (vfox|asdf):|: not found`)

// miseBuildHint explains a failed extra mise tool that mise builds from
// source: it needs libraries yardo can't guess.
func miseBuildHint(tool string, out []byte) string {
	if !sourceBuild.Match(out) {
		return ""
	}
	name := steps.MiseName(tool)
	return fmt.Sprintf("%s has no prebuilt binary in mise, so mise builds it from source, which needs development libraries yardo doesn't know about. "+
		"Try it from apt instead (apt-cache search %s), or a tool with prebuilt releases; then remove it from the extra mise tools (sudo yardo).", name, name)
}
