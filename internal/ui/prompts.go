package ui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	bkey "github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"

	"github.com/eugenetaranov/yardo/internal/tui"
)

// ErrQuit is returned when the user quits a prompt (esc / ctrl-c).
var ErrQuit = errors.New("cancelled")

// keys are huh's, with esc cancelling a prompt as it does every screen
// (huh's own is ctrl+c only).
func keys() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Quit = bkey.NewBinding(bkey.WithKeys("ctrl+c", "esc"))
	return km
}

// ErrBack is returned when the user goes back (esc or shift+tab) from a prompt
// while Guided.
var ErrBack = errors.New("back")

// GuidedKeys are the keys every guided prompt shows under it.
const GuidedKeys = "enter next · esc/shift+tab back · ctrl+c quit setup"

// guided: prompts go back on shift+tab, and say so.
var guided bool

// asked counts the prompts shown.
var asked int

// Guided has every prompt, until Guided(false), return ErrBack on
// shift+tab and show GuidedKeys under it: a first run's steps. It
// returns what it was.
func Guided(on bool) bool {
	was := guided
	guided = on
	return was
}

// Asked is how many prompts have been shown: a step that showed none
// was skipped.
func Asked() int { return asked }

// hinted is a form with a line of keys under it.
type hinted struct {
	*huh.Form
	keys string
}

func (h hinted) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := h.Form.Update(msg)
	h.Form = m.(*huh.Form)
	return h, cmd
}

func (h hinted) View() string {
	if h.State != huh.StateNormal {
		return h.Form.View()
	}
	return h.Form.View() + "\n  " + muted.Render(h.keys) + "\n"
}

func run(f huh.Field) error {
	asked++
	form := huh.NewForm(huh.NewGroup(f)).WithTheme(tui.Theme()).WithKeyMap(keys()).WithShowHelp(false)
	if !guided {
		err := form.Run()
		if errors.Is(err, huh.ErrUserAborted) {
			return ErrQuit
		}
		return err
	}
	// As huh's Run does, with the keys under it and shift+tab going back.
	wentBack := false
	form.SubmitCmd, form.CancelCmd = tea.Quit, tea.Interrupt
	m, err := tea.NewProgram(hinted{form, GuidedKeys}, tea.WithOutput(os.Stderr), tea.WithReportFocus(),
		tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
			if k, ok := msg.(tea.KeyMsg); ok && (k.Type == tea.KeyShiftTab || k.Type == tea.KeyEsc) {
				wentBack = true
				return tea.QuitMsg{}
			}
			return msg
		})).Run()
	switch {
	case wentBack:
		return ErrBack
	case errors.Is(err, tea.ErrInterrupted) || m != nil && m.(hinted).State == huh.StateAborted:
		return ErrQuit
	}
	return err
}

// SetupDraft scopes draft values to one first run, including a temporary
// pause at the quit confirmation. Nothing is persisted to disk.
var draft map[string]string

func SetupDraft() func() {
	was := Guided(true)
	draft = make(map[string]string)
	return func() { draft = nil; Guided(was) }
}

func draftValue(key, def string) string {
	if v, ok := draft[key]; guided && ok {
		return v
	}
	return def
}

func remember(key, v string) {
	if guided && draft != nil {
		draft[key] = v
	}
}

// Input asks for a line of text, prefilled with value.
func Input(title, desc, value string) (string, error) {
	v := draftValue("text:"+title, value)
	err := run(huh.NewInput().Title(title).Description(desc).Value(&v))
	remember("text:"+title, v)
	return v, err
}

// SetupPassword keeps each masked draft scoped to its credential ID.
func SetupPassword(id, title, placeholder string) (string, error) {
	v := draftValue("password:"+id, "")
	err := run(huh.NewInput().Title(title).Placeholder(placeholder).EchoMode(huh.EchoModePassword).Value(&v))
	remember("password:"+id, v)
	return v, err
}

// Password asks for a secret, without echo; empty keeps nothing.
func Password(title, placeholder string) (string, error) {
	var v string
	err := run(huh.NewInput().Title(title).Placeholder(placeholder).EchoMode(huh.EchoModePassword).Value(&v))
	return v, err
}

// Choose asks for one of opts, starting on selected.
func Choose(title string, opts []string, selected string) (string, error) {
	v := selected
	o := make([]huh.Option[string], len(opts))
	for i, s := range opts {
		o[i] = huh.NewOption(configuredLabel(s), s)
	}
	err := run(huh.NewSelect[string]().Title(title).Options(o...).Value(&v))
	return v, err
}

// ChooseNote is Choose with a line under the title, so the options can
// stay short.
func ChooseNote(title, note string, opts []string, selected string) (string, error) {
	v := draftValue("choice:"+title, selected)
	if !slices.Contains(opts, v) {
		v = selected
	}
	o := make([]huh.Option[string], len(opts))
	for i, s := range opts {
		o[i] = huh.NewOption(s, s)
	}
	err := run(huh.NewSelect[string]().Title(title).Description(note).Options(o...).Value(&v))
	if err == nil {
		remember("choice:"+title, v)
	}
	return v, err
}

// ChooseTyped asks for one of opts with its filter already open: typing
// narrows the list, up and down pick, enter takes it.
func ChooseTyped(title, desc string, opts []string) (string, error) {
	var v string
	o := make([]huh.Option[string], len(opts))
	for i, s := range opts {
		o[i] = huh.NewOption(s, s)
	}
	err := run(huh.NewSelect[string]().Title(title).Description(desc).Options(o...).Filtering(true).Height(min(len(opts)+2, 14)).Value(&v))
	return v, err
}

// Configured marks a Choose or ChooseMany option as there already: the
// option ends "  ✓ what", and that tail is shown green.
const Configured = "✓"

// configuredLabel is option s as shown: its Configured tail green.
func configuredLabel(s string) string {
	if head, tail, ok := strings.Cut(s, "  "+Configured+" "); ok {
		return head + "  " + green.Render(Configured+" "+tail)
	}
	return s
}

// ChooseMany asks for any of opts, starting with picked.
func ChooseMany(title string, opts, picked []string) ([]string, error) {
	v := slices.Clone(picked)
	o := make([]huh.Option[string], len(opts))
	for i, s := range opts {
		o[i] = huh.NewOption(configuredLabel(s), s)
	}
	err := run(huh.NewMultiSelect[string]().Title(title).Options(o...).Value(&v))
	return v, err
}

// Confirm asks yes or no.
func Confirm(title, desc string, def bool) (bool, error) {
	v := def
	err := run(huh.NewConfirm().Title(title).Description(desc).Value(&v))
	return v, err
}

// Question is one of Ask's: Kind "toggle" (yes or no: Picked is ["on"]
// or empty), "multi" (any of Options), "one" (one of Options, its key, or
// none) or "pick" (one of Options, no none). Options are key and label.
type Question struct {
	Title, Note, Kind string
	Options           [][2]string
	Picked            []string
}

// Ask asks qs on one checklist, and fills in their Picked; esc leaves
// the current picks in place.
func Ask(qs []*Question) error {
	c := newChecklist(qs)
	_, err := tea.NewProgram(c, tea.WithAltScreen()).Run()
	c.out = true
	if err != nil {
		return err
	}
	if c.cancel {
		return ErrQuit
	}
	if c.quit {
		return ErrBack
	}
	return nil
}

// Field is one of Form's: a value to type, with how to get it. Secret
// ones are read without echo; Kept says one is set already (empty keeps
// it). Advanced ones show only when asked for. URL: http(s) only.
type Field struct {
	Key, Label, Help, Value string
	Secret, Kept, Required  bool
	Advanced, URL           bool
}

// Form asks for fields on one screen, the advanced ones behind a question,
// and fills in their Value; esc returns ErrQuit with what was typed kept.
func Form(title, intro string, fields []*Field) error {
	var main, adv []huh.Field
	if intro != "" {
		main = append(main, huh.NewNote().Title(title).Description(intro))
	}
	for _, f := range fields {
		in := huh.NewInput().Title(f.Label).Value(&f.Value)
		if f.Required {
			in = in.Title(f.Label + " (required)")
		}
		if f.Help != "" {
			in = in.Description(f.Help)
		}
		if f.Secret {
			in = in.EchoMode(huh.EchoModePassword)
			if f.Kept {
				in = in.Placeholder("•••••••• set: type to replace")
			}
		}
		if f.URL {
			in = in.Validate(func(s string) error {
				if s != "" && !strings.HasPrefix(s, "https://") && !strings.HasPrefix(s, "http://") {
					return errors.New("an address starting with https://")
				}
				return nil
			})
		}
		if f.Advanced {
			adv = append(adv, in)
		} else {
			main = append(main, in)
		}
	}
	groups := []*huh.Group{huh.NewGroup(main...)}
	if len(adv) > 0 {
		show := false
		groups = append(groups,
			huh.NewGroup(huh.NewConfirm().Title("Advanced settings?").Description(fmt.Sprintf("%d optional: leave them as they are, or change them.", len(adv))).Affirmative("Show").Negative("Skip").Value(&show)),
			huh.NewGroup(adv...).WithHideFunc(func() bool { return !show }))
	}
	err := huh.NewForm(groups...).WithTheme(tui.Theme()).WithKeyMap(keys()).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return ErrQuit
	}
	return err
}

// Text asks for lines of text (pasted, say); empty keeps nothing.
func Text(title, desc string) (string, error) {
	var v string
	err := run(huh.NewText().Title(title).Description(desc).Lines(12).CharLimit(64 << 10).Value(&v))
	return v, err
}
