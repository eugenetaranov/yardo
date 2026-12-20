// Package catalog is yardo's catalog: the tabs and items the picker
// offers, each with the steps that install it. It is TOML data, embedded
// in the binary (data/*.toml), plus local additions from
// /etc/yardo/catalog.d/*.toml.
package catalog

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/eugenetaranov/yardo/internal/paths"
)

//go:embed data/*.toml
var data embed.FS

// HiddenTab is the tab of helper items that other items pull in through
// needs but the picker doesn't show (mise, Ruby's build dependencies).
const HiddenTab = "-"

// LocalDir is where local catalog additions are read from.
var LocalDir = paths.Here.LocalCatalog

// Phases: the picker's two screens, and the plan's two halves. Install
// items go first, then the configure items (logins, keys, settings).
const (
	PhaseInstall   = "install"
	PhaseConfigure = "configure"
)

// Tab is one picker tab.
type Tab struct {
	ID    string `toml:"id"`
	Title string `toml:"title"`
	// Phase is install (the default) or configure.
	Phase string `toml:"phase"`
	// Group: tabs of one group show as one picker tab, named Group, each
	// as a section under its own heading.
	Group string `toml:"group"`
}

// PhaseOf is the tab's phase, install when unset.
func (t Tab) PhaseOf() string {
	if t.Phase == "" {
		return PhaseInstall
	}
	return t.Phase
}

// Choice is one question of the first run's short list: a switch, a pick
// of several or a pick of one, each answer a set of items. What no choice
// holds comes in by default (the base) or from the Tools screen.
type Choice struct {
	ID    string `toml:"id"`
	Title string `toml:"title"`
	// Kind: "toggle" (one switch for every item), "multi" (each item ticked
	// on its own) or "one" (at most one option).
	Kind string `toml:"kind"`
	// Items are what the choice holds; Options, for a "one" choice, are
	// its answers, each a set of them ("none" is offered too).
	Items   []string `toml:"items"`
	Options []Option `toml:"option"`
	// On is ticked on the first run: the items for a multi, ["on"] for a
	// toggle, an option's id for a one.
	On   []string `toml:"on"`
	Note string   `toml:"note"`
}

// Option is one answer of a "one" choice.
type Option struct {
	ID    string   `toml:"id"`
	Title string   `toml:"title"`
	Items []string `toml:"items"`
}

// Held is every item the choice can turn on.
func (ch Choice) Held() []string {
	out := slices.Clone(ch.Items)
	for _, o := range ch.Options {
		out = append(out, o.Items...)
	}
	return out
}

// Item is one thing the picker offers.
type Item struct {
	ID    string `toml:"id"`
	Tab   string `toml:"tab"`
	Label string `toml:"label"`
	// About says more than the short label: what's in it, what it asks.
	// The board shows it for the row under the cursor.
	About string   `toml:"about"`
	Needs []string `toml:"needs"`
	// After orders the item after these when they are installed too,
	// without pulling them in (registries after the GitHub login, whose
	// token ghcr.io can use).
	After []string `toml:"after"`
	// Source says how the item is installed, as the picker shows it
	// (e.g. "mise use -g terraform"). Optional: Describe derives one.
	Source string `toml:"source"`
	// Scope is "system" (machine-wide: its pick is kept in machine settings)
	// or "user" (kept in the user's own answers). Default: system for the
	// System tab, else user.
	Scope string `toml:"scope"`
	// Last puts the item after every other item in the plan (dotfiles).
	Last bool `toml:"last"`
	// Always puts the item in every plan, unpicked (the baseline every
	// machine gets: security updates, SSH hardening, …); the picker
	// doesn't offer it.
	Always bool `toml:"always"`
	// Default ticks the item in the picker on the first run (nothing saved
	// yet): the stack most machines get anyway, easy to untick.
	Default bool `toml:"default"`
	// Phase sets a hidden item's phase (a visible one takes its tab's).
	Phase string `toml:"phase"`
	Steps []Step `toml:"step"`
	// Remove is a shell script, run as root ({{user}}, {{group}}, {{home}},
	// {{arch}} and {{os}} filled in), that uninstalls what the item's apt, apt
	// repo and mise steps don't undo on their own: a service, what an
	// installer script put down. RemoveSay says what removing it does,
	// for the question first. See Removable.
	Remove    string `toml:"remove"`
	RemoveSay string `toml:"remove_say"`
	// KeepSay says why yardo won't uninstall an item it can't (undoing it
	// would defeat it, or nothing can): every item the picker offers is
	// removable or says why not.
	KeepSay string `toml:"keep_say"`
	// Protected: yardo never uninstalls or forgets it (the shell you log
	// in with); KeepSay says why.
	Protected bool `toml:"protected"`
	// PartOf is the item this one is part of (a VPN login: its client):
	// the picker shows it in that item's row, and removing that removes
	// this one too. It must need it.
	PartOf string `toml:"part_of"`
	// OS lists the systems the item is for ("linux", "darwin"); none
	// means Linux only, so each item comes to the Mac on purpose.
	OS []string `toml:"os"`

	// From is the file the item came from (for error messages).
	From string `toml:"-"`
	// configure: the item is in the configure phase (set by validate).
	configure bool
}

// undone are the step types removing an item undoes on its own: its
// packages, its apt repo, its mise tools, the files, rc lines, blocks,
// links, clones, sysctl settings, services and git settings yardo set
// up; a cred file stays (it holds the user's keys) and says so; notes
// have nothing to undo. Go steps: GoUndone.
var undone = map[string]bool{"apt": true, "apt_repo": true, "brew": true, "defaults": true, "mise": true, "note": true, "cred": true, "git_config": true,
	"file": true, "template": true, "line": true, "block": true, "link": true, "git_clone": true, "sysctl": true, "systemctl": true}

// Removable reports whether yardo can uninstall the item: it has a Remove
// script, or each of its steps is one removing undoes on its own (an
// item of only what it needs has none). Never a protected one.
func (it *Item) Removable() bool {
	if it.Protected {
		return false
	}
	if it.Remove != "" {
		return true
	}
	for _, s := range it.Steps {
		if !undone[s.Type] && !GoUndone[strings.TrimPrefix(s.Type, "go:")] {
			return false
		}
	}
	return true
}

// Systems are the systems yardo runs on, as runtime.GOOS names them.
var Systems = []string{"linux", "darwin"}

// OSes is the systems the item is for (Linux when it doesn't say).
func (it *Item) OSes() []string {
	if len(it.OS) == 0 {
		return []string{"linux"}
	}
	return it.OS
}

// For reports whether the item is for the system goos.
func (it *Item) For(goos string) bool { return slices.Contains(it.OSes(), goos) }

// OSes is the systems the step runs on, within its item's: its own os,
// else its item's.
func (s Step) OSes(it *Item) []string {
	if len(s.OS) == 0 {
		return it.OSes()
	}
	return s.OS
}

// Configure reports whether the item is in the configure phase.
func (it *Item) Configure() bool { return it.configure }

// System reports whether the item is machine-wide (see Scope).
func (it *Item) System() bool {
	if it.Scope != "" {
		return it.Scope == "system"
	}
	return it.Tab == "system"
}

// Hidden reports whether the picker leaves the item out.
func (it *Item) Hidden() bool { return it.Tab == HiddenTab }

// Describe is the item's install source as the picker shows it.
func (it *Item) Describe() string {
	if it.Source != "" {
		return it.Source
	}
	var parts []string
	for _, s := range it.Steps {
		switch s.Type {
		case "apt":
			parts = append(parts, "apt install "+strings.Join(s.Packages, " "))
		case "brew":
			parts = append(parts, "brew install "+strings.Join(append(append([]string{}, s.Formulae...), s.Casks...), " "))
		case "mise":
			tools := make([]string, len(s.Tools))
			for i, t := range s.Tools {
				tools[i] = strings.TrimSuffix(t, "@latest")
			}
			parts = append(parts, "mise use -g "+strings.Join(tools, " "))
		}
	}
	return strings.Join(parts, " · ")
}

// UsesMise reports whether any of the item's steps install with mise.
func (it *Item) UsesMise() bool {
	for _, s := range it.Steps {
		if s.Type == "mise" {
			return true
		}
	}
	return false
}

// Catalog is the loaded, validated catalog.
type Catalog struct {
	Tabs    []Tab
	Choices []Choice
	Items   []*Item // file order: tabs.toml's tabs, then items as the files list them
	byID    map[string]*Item
	files   fs.FS
	// elsewhere are the items For left out: for other systems.
	elsewhere map[string]*Item
}

// Item returns the item with id, or nil.
func (c *Catalog) Item(id string) *Item { return c.byID[id] }

// Elsewhere returns the item with id that For left out, being for other
// systems than this one, or nil.
func (c *Catalog) Elsewhere(id string) *Item { return c.elsewhere[id] }

// For returns the catalog for the system goos: the items for it, each
// with only its steps for it, and the choices with only those items (an
// option or a choice left with none is dropped). The items left out are
// still known, by Elsewhere.
func (c *Catalog) For(goos string) *Catalog {
	out := &Catalog{byID: map[string]*Item{}, files: c.files, elsewhere: map[string]*Item{}}
	for _, it := range c.Items {
		if !it.For(goos) {
			out.elsewhere[it.ID] = it
			continue
		}
		cp := *it
		cp.Steps = nil
		for _, s := range it.Steps {
			if slices.Contains(s.OSes(it), goos) {
				cp.Steps = append(cp.Steps, s)
			}
		}
		cp.After = slices.DeleteFunc(slices.Clone(it.After), func(id string) bool { return c.byID[id] != nil && !c.byID[id].For(goos) })
		out.Items = append(out.Items, &cp)
		out.byID[cp.ID] = &cp
	}
	// The tabs with something here (macOS's has nothing on Linux).
	for _, t := range c.Tabs {
		if slices.ContainsFunc(out.Items, func(it *Item) bool { return it.Tab == t.ID }) {
			out.Tabs = append(out.Tabs, t)
		}
	}
	here := func(id string) bool { return out.byID[id] != nil }
	for _, ch := range c.Choices {
		ch.Items = slices.DeleteFunc(slices.Clone(ch.Items), func(id string) bool { return !here(id) })
		ch.On = slices.DeleteFunc(slices.Clone(ch.On), func(id string) bool { return ch.Kind == "multi" && !here(id) })
		var opts []Option
		for _, o := range ch.Options {
			if o.Items = slices.DeleteFunc(slices.Clone(o.Items), func(id string) bool { return !here(id) }); len(o.Items) > 0 {
				opts = append(opts, o)
			}
		}
		ch.Options = opts
		if ch.Kind == "one" {
			ch.On = slices.DeleteFunc(ch.On, func(on string) bool {
				return !slices.ContainsFunc(opts, func(o Option) bool { return o.ID == on })
			})
		}
		if len(ch.Items)+len(ch.Options) > 0 {
			out.Choices = append(out.Choices, ch)
		}
	}
	return out
}

// Files is the file tree `file` and `template` steps read from.
func (c *Catalog) Files() fs.FS { return c.files }

// PhaseTabs returns the tabs of phase, in order.
func (c *Catalog) PhaseTabs(phase string) []Tab {
	var out []Tab
	for _, t := range c.Tabs {
		if t.PhaseOf() == phase {
			out = append(out, t)
		}
	}
	return out
}

// TabItems returns the visible items of tab, in catalog order.
func (c *Catalog) TabItems(tab string) []*Item {
	var out []*Item
	for _, it := range c.Items {
		if it.Tab == tab {
			out = append(out, it)
		}
	}
	return out
}

type fileDoc struct {
	Tabs    []Tab    `toml:"tab"`
	Choices []Choice `toml:"choice"`
	Items   []*Item  `toml:"item"`
}

// Load reads the embedded catalog, then every *.toml in local (nil to skip),
// and validates the result. files is the tree `file`/`template` steps name
// their src in; nil skips that check.
func Load(local fs.FS, files fs.FS) (*Catalog, error) {
	c := &Catalog{byID: map[string]*Item{}, files: files}
	if err := c.addDir(data, "data", false); err != nil {
		return nil, err
	}
	if local != nil {
		if err := c.addDir(local, ".", true); err != nil {
			return nil, err
		}
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Catalog) addDir(fsys fs.FS, dir string, local bool) error {
	names, err := fs.Glob(fsys, path.Join(dir, "*.toml"))
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		label := name
		if local {
			label = path.Join(LocalDir, name)
		}
		if err := c.addFile(label, b, local); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) addFile(name string, b []byte, local bool) error {
	var doc fileDoc
	md, err := toml.NewDecoder(bytes.NewReader(b)).Decode(&doc)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if und := md.Undecoded(); len(und) > 0 {
		return fmt.Errorf("%s: unknown key %s", name, und[0])
	}
	if local && len(doc.Tabs)+len(doc.Choices) > 0 {
		return fmt.Errorf("%s: local catalog files can't add tabs or choices", name)
	}
	c.Tabs = append(c.Tabs, doc.Tabs...)
	c.Choices = append(c.Choices, doc.Choices...)
	for _, it := range doc.Items {
		it.From = name
		if old, ok := c.byID[it.ID]; ok {
			if !local {
				return fmt.Errorf("%s: duplicate id %q (also in %s)", name, it.ID, old.From)
			}
			*old = *it // a local item replaces the embedded one, in place
			continue
		}
		c.byID[it.ID] = it
		c.Items = append(c.Items, it)
	}
	return nil
}

func (c *Catalog) validate() error {
	var errs []error
	fail := func(it *Item, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: item %q: %s", it.From, it.ID, fmt.Sprintf(format, a...)))
	}
	tabs := map[string]bool{HiddenTab: true}
	phase := map[string]string{}
	for _, t := range c.Tabs {
		if t.ID == "" || t.Title == "" || tabs[t.ID] {
			errs = append(errs, fmt.Errorf("tab %q: needs a unique id and a title", t.ID))
		}
		if p := t.PhaseOf(); p != PhaseInstall && p != PhaseConfigure {
			errs = append(errs, fmt.Errorf("tab %q: phase %q: want install or configure", t.ID, t.Phase))
		}
		tabs[t.ID] = true
		phase[t.ID] = t.PhaseOf()
	}
	for _, it := range c.Items {
		p := phase[it.Tab]
		if it.Hidden() {
			p = it.Phase
		}
		it.configure = p == PhaseConfigure
	}
	for _, it := range c.Items {
		switch {
		case it.ID == "" || strings.ContainsAny(it.ID, " \t|"):
			fail(it, "bad id")
		case !tabs[it.Tab]:
			fail(it, "unknown tab %q", it.Tab)
		case it.Label == "" && !it.Hidden():
			fail(it, "no label")
		case len(it.Steps) == 0 && len(it.Needs) == 0:
			fail(it, "no steps") // only a bundle of what it needs may have none
		case it.Scope != "" && it.Scope != "system" && it.Scope != "user":
			fail(it, "scope %q: want system or user", it.Scope)
		case it.Phase != "" && !it.Hidden():
			fail(it, "phase comes from the tab (only a hidden item sets its own)")
		case it.Phase != "" && it.Phase != PhaseInstall && it.Phase != PhaseConfigure:
			fail(it, "phase %q: want install or configure", it.Phase)
		case it.Remove != "" && it.RemoveSay == "":
			fail(it, "remove without remove_say (what removing it does)")
		case it.Removable() && it.KeepSay != "":
			fail(it, "keep_say on an item yardo can remove")
		case it.PartOf != "" && !slices.Contains(it.Needs, it.PartOf):
			fail(it, "part_of %q, which it doesn't need", it.PartOf)
		case it.Protected && it.KeepSay == "":
			fail(it, "protected without keep_say (why)")
		// Which Go steps undo themselves is known once they're registered.
		case len(GoSteps) > 0 && !strings.HasPrefix(it.From, LocalDir+"/") && !it.Hidden() && !it.Always && !it.Removable() && it.KeepSay == "":
			fail(it, "can't be removed: give it remove (and remove_say), or keep_say (why not)")
		}
		for _, n := range it.Needs {
			if c.byID[n] == nil {
				fail(it, "needs %q, which is not an item", n)
			}
		}
		for _, n := range it.After {
			if c.byID[n] == nil {
				fail(it, "after %q, which is not an item", n)
			}
		}
		if it.Default && (it.Always || it.Hidden()) {
			fail(it, "default: only an item the picker offers can be preselected")
		}
		// Installing comes first: an install item can't wait on configuring.
		if !it.configure {
			for _, n := range append(append([]string{}, it.Needs...), it.After...) {
				if d := c.byID[n]; d != nil && d.configure {
					fail(it, "an install item can't need or come after %q, a configure item", n)
				}
			}
		}
		for _, o := range it.OS {
			if !slices.Contains(Systems, o) {
				fail(it, "os %q: want linux or darwin", o)
			}
		}
		// What it needs is there on every system it's for.
		for _, n := range it.Needs {
			if d := c.byID[n]; d != nil {
				for _, o := range it.OSes() {
					if !d.For(o) {
						fail(it, "needs %q, which isn't for %s", n, o)
					}
				}
			}
		}
		for i, s := range it.Steps {
			if err := s.validate(c.files); err != nil {
				fail(it, "step %d (%s): %v", i+1, s.Type, err)
			}
			for _, o := range s.OSes(it) {
				if !it.For(o) {
					fail(it, "step %d (%s): os %q, which the item isn't for", i+1, s.Type, o)
				}
				if only := stepOS[s.Type]; only != "" && o != only {
					fail(it, "step %d (%s): runs on %s only; give it os = [%q]", i+1, s.Type, only, only)
				}
			}
		}
	}
	errs = append(errs, c.validateChoices()...)
	if cyc := c.cycle(); cyc != nil {
		errs = append(errs, fmt.Errorf("needs/after cycle: %s", strings.Join(cyc, " → ")))
	}
	return errors.Join(errs...)
}

// validateChoices checks the choices: known kinds, items the picker
// offers, each in one choice at most, and none preselected by default too
// (a choice's on decides).
func (c *Catalog) validateChoices() []error {
	var errs []error
	fail := func(ch Choice, format string, a ...any) {
		errs = append(errs, fmt.Errorf("choice %q: %s", ch.ID, fmt.Sprintf(format, a...)))
	}
	held := map[string]string{}
	ids := map[string]bool{}
	for _, ch := range c.Choices {
		if ch.ID == "" || ch.Title == "" || ids[ch.ID] {
			fail(ch, "needs a unique id and a title")
		}
		ids[ch.ID] = true
		switch ch.Kind {
		case "toggle", "multi":
			if len(ch.Items) == 0 || len(ch.Options) > 0 {
				fail(ch, "a %s choice has items and no options", ch.Kind)
			}
		case "one":
			if len(ch.Options) == 0 || len(ch.Items) > 0 {
				fail(ch, "a one choice has options and no items")
			}
		default:
			fail(ch, "kind %q: want toggle, multi or one", ch.Kind)
		}
		for _, id := range ch.Held() {
			it := c.byID[id]
			switch {
			case it == nil:
				fail(ch, "%q is not an item", id)
			case it.Hidden() || it.Always:
				fail(ch, "%q: a hidden or always item can't be chosen", id)
			case it.Default:
				fail(ch, "%q: default too (the choice's on preselects)", id)
			case held[id] != "" && held[id] != ch.ID:
				fail(ch, "%q is in choice %q too", id, held[id])
			}
			held[id] = ch.ID
		}
		for _, on := range ch.On {
			ok := false
			switch ch.Kind {
			case "toggle":
				ok = on == "on"
			case "multi":
				ok = slices.Contains(ch.Items, on)
			case "one":
				ok = slices.ContainsFunc(ch.Options, func(o Option) bool { return o.ID == on })
			}
			if !ok {
				fail(ch, "on %q: not one of its answers", on)
			}
		}
	}
	return errs
}

// BaseRev is the base's revision: raise it when the base changes, and
// machines set up before get the change on their next run (see
// cmd/yardo's baseChange). 2: NFS + SMB clients left it.
const BaseRev = 2

// Base is what every first run installs without asking: the default
// items. (A choice's items aren't default; see validateChoices.)
func (c *Catalog) Base() []string {
	var out []string
	for _, it := range c.Items {
		if it.Default {
			out = append(out, it.ID)
		}
	}
	return out
}

// ChoiceOf returns the choice holding id, or nil.
func (c *Catalog) ChoiceOf(id string) *Choice {
	for i := range c.Choices {
		if slices.Contains(c.Choices[i].Held(), id) {
			return &c.Choices[i]
		}
	}
	return nil
}

// cycle returns a needs cycle, or nil.
func (c *Catalog) cycle() []string {
	const (
		unseen = iota
		active
		done
	)
	state := map[string]int{}
	var stack []string
	var visit func(id string) []string
	visit = func(id string) []string {
		switch state[id] {
		case active:
			for i, s := range stack {
				if s == id {
					return append(append([]string{}, stack[i:]...), id)
				}
			}
		case done:
			return nil
		}
		state[id] = active
		stack = append(stack, id)
		if it := c.byID[id]; it != nil {
			for _, n := range append(append([]string{}, it.Needs...), it.After...) {
				if cyc := visit(n); cyc != nil {
					return cyc
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[id] = done
		return nil
	}
	for _, it := range c.Items {
		if cyc := visit(it.ID); cyc != nil {
			return cyc
		}
	}
	return nil
}
