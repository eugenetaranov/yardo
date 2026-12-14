package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
)

// yardo palette — a Claude-style warm coral accent on neutral text.
var (
	Accent = lipgloss.Color("#D97757") // coral
	subtle = lipgloss.Color("#6C6C6C")
	invert = lipgloss.Color("#1A1A1A")
	warn   = lipgloss.Color("#E5484D") // warm red — errors/warnings on stderr
)

// A Palette is a look's colours for one kind of terminal background.
// Accent "" is the user's accent colour (Classic). Border draws panels,
// Field is a text box's background, Ink is text on the accent.
type Palette struct {
	Accent, Muted, Border, Field, OK, Warn, Bad, Info, Ink lipgloss.Color
}

// A Look is one of yardo's themes: its colours on a dark terminal and on
// a light one, its marks, and how its name and titles read. A terminal's
// background and plain text stay its own, so a look is the colours yardo
// paints with.
type Look struct {
	Key, Name, About string
	Dark, Light      Palette
	// Brand is the name in the header; Caps puts titles in capitals; Sep
	// goes between a title's parts (Settings › Look); Round gives panels
	// and dialogs round corners.
	Brand string
	Caps  bool
	Sep   string
	Round bool
	Mark  Marks
}

// Marks are a row's health marks; Warn is one to look at that isn't
// broken (held, refused, changed since checked).
type Marks struct{ OK, Down, Partial, Need, Update, Unchecked, Warn string }

var calm = Marks{"✓", "✗", "~", "○", "↑", "·", "▲"}

// Looks are the themes, Classic first (the default).
var Looks = []Look{
	{Key: "classic", Name: "Classic", About: "calm; your accent colour",
		Dark:  Palette{Muted: "#8A8A8A", Border: "#3A3A3A", Field: "#2B2D33", OK: "2", Warn: "3", Bad: "1", Info: "12", Ink: "#1A1A1A"},
		Light: Palette{Muted: "#6E6E6E", Border: "#D0D0D0", Field: "#E8E8EC", OK: "2", Warn: "3", Bad: "1", Info: "4", Ink: "#1A1A1A"},
		Brand: "yardo", Sep: "›", Round: true, Mark: calm},
	{Key: "nord", Name: "Nord", About: "arctic frost: calm blues",
		Dark:  Palette{Accent: "#88C0D0", Muted: "#616E88", Border: "#434C5E", Field: "#3B4252", OK: "#A3BE8C", Warn: "#EBCB8B", Bad: "#BF616A", Info: "#81A1C1", Ink: "#2E3440"},
		Light: Palette{Accent: "#5E81AC", Muted: "#7B88A1", Border: "#D8DEE9", Field: "#E5E9F0", OK: "#5F7F45", Warn: "#A9782A", Bad: "#BF616A", Info: "#4C6A8F", Ink: "#ECEFF4"},
		Brand: "yardo", Sep: "›", Round: true, Mark: calm},
	{Key: "gruvbox", Name: "Gruvbox", About: "retro groove: warm orange on earthy browns",
		Dark:  Palette{Accent: "#FE8019", Muted: "#928374", Border: "#504945", Field: "#3C3836", OK: "#B8BB26", Warn: "#FABD2F", Bad: "#FB4934", Info: "#83A598", Ink: "#282828"},
		Light: Palette{Accent: "#AF3A03", Muted: "#928374", Border: "#D5C4A1", Field: "#EBDBB2", OK: "#79740E", Warn: "#B57614", Bad: "#9D0006", Info: "#076678", Ink: "#FBF1C7"},
		Brand: "yardo", Sep: "›", Round: true, Mark: calm},
	{Key: "rosepine", Name: "Rosé Pine", About: "rose and gold on deep pine",
		Dark:  Palette{Accent: "#EBBCBA", Muted: "#6E6A86", Border: "#403D52", Field: "#26233A", OK: "#9CCFD8", Warn: "#F6C177", Bad: "#EB6F92", Info: "#C4A7E7", Ink: "#191724"},
		Light: Palette{Accent: "#D7827E", Muted: "#9893A5", Border: "#DFDAD9", Field: "#F2E9E1", OK: "#286983", Warn: "#EA9D34", Bad: "#B4637A", Info: "#907AA9", Ink: "#FAF4ED"},
		Brand: "yardo", Sep: "›", Round: true, Mark: calm},
	{Key: "bridge", Name: "Bridge", About: "a starship console: navy, cyan, amber",
		Dark:  Palette{Accent: "#4FE3F0", Muted: "#5F7E95", Border: "#1F3550", Field: "#0F1B30", OK: "#5BE3A6", Warn: "#FFB547", Bad: "#FF4D6A", Info: "#8FA8FF", Ink: "#070D1A"},
		Light: Palette{Accent: "#0A7C8C", Muted: "#5F7E95", Border: "#C5D3E0", Field: "#E2EAF2", OK: "#1E8F5E", Warn: "#B26B00", Bad: "#D21F3C", Info: "#3D5AFE", Ink: "#FFFFFF"},
		Brand: "◢◤ YARDO ◥◣", Caps: true, Sep: "▸", Mark: Marks{"●", "✕", "◧", "◇", "↑", "·", "▲"}},
	{Key: "tactical", Name: "Tactical", About: "a shooter HUD: graphite, white, orange",
		Dark:  Palette{Accent: "#FF8A00", Muted: "#7D858F", Border: "#2C3138", Field: "#1C2026", OK: "#8BD450", Warn: "#FFD000", Bad: "#FF3B30", Info: "#4FA3FF", Ink: "#101215"},
		Light: Palette{Accent: "#D46A00", Muted: "#5E656D", Border: "#D3D7DC", Field: "#E6E8EB", OK: "#4C8A1E", Warn: "#9A7B00", Bad: "#D32F2F", Info: "#1F6FD1", Ink: "#FFFFFF"},
		Brand: "▌YARDO▐", Caps: true, Sep: "▸", Mark: Marks{"●", "✕", "◧", "◇", "↑", "·", "▲"}},
}

// Cur is the look in use, Pal its colours on this terminal.
var (
	Cur = Looks[0]
	Pal = Looks[0].Dark
)

// Dark says the terminal's background is dark (DetectBackground); the
// looks' Light colours are used when it isn't.
var Dark = true

// LookOf is the look key names, and whether there's one.
func LookOf(key string) (Look, bool) {
	for _, l := range Looks {
		if l.Key == key {
			return l, true
		}
	}
	return Looks[0], false
}

// Use makes key's look the one in use ("" or unknown: Classic), with
// accent as Classic's accent colour.
func Use(key string, accent lipgloss.Color) {
	Cur, _ = LookOf(key)
	Pal = Cur.Dark
	if !Dark {
		Pal = Cur.Light
	}
	if Pal.Accent == "" {
		Pal.Accent = accent
	}
	Accent = Pal.Accent
	subtle, invert, warn = Pal.Muted, InkOn(Accent, Pal.Ink), lipgloss.Color("#E5484D")
	if Cur.Key != "classic" {
		warn = Pal.Bad
	}
}

// Corners are a panel's: round in a look that has them.
func Corners() (tl, tr, bl, br string) {
	if Cur.Round {
		return "╭", "╮", "╰", "╯"
	}
	return "┌", "┐", "└", "┘"
}

// Ink is text on the accent colour: the look's, or white on an accent
// too dark for it.
func Ink() lipgloss.Color { return invert }

// InkOn is text to write on bg: dark, or white when bg is dark. A colour
// that isn't #rrggbb (an ANSI number) gets dark.
func InkOn(bg, dark lipgloss.Color) lipgloss.Color {
	var r, g, b int
	if n, _ := fmt.Sscanf(strings.ToLower(string(bg)), "#%02x%02x%02x", &r, &g, &b); n != 3 {
		return dark
	}
	// Perceived brightness, 0 to 255.
	if (299*r+587*g+114*b)/1000 < 128 {
		return lipgloss.Color("#FFFFFF")
	}
	return dark
}

// Title is a screen title as the look writes it: "Settings › Look", in
// its capitals and with its separator.
func Title(s string) string {
	if Cur.Sep != "›" {
		s = strings.ReplaceAll(s, "›", Cur.Sep)
	}
	if Cur.Caps {
		s = strings.ToUpper(s)
	}
	return s
}

// Theme returns the shared yardo huh theme so every prompt/form/picker
// renders with a consistent coral accent.
func Theme() *huh.Theme {
	t := huh.ThemeBase()

	f := &t.Focused
	f.Base = f.Base.BorderForeground(Accent)
	f.Title = f.Title.Foreground(Accent).Bold(true)
	f.SelectSelector = f.SelectSelector.Foreground(Accent)
	f.SelectedOption = f.SelectedOption.Foreground(Accent)
	f.MultiSelectSelector = f.MultiSelectSelector.Foreground(Accent)
	f.FocusedButton = f.FocusedButton.Background(Accent).Foreground(invert)
	f.TextInput.Cursor = f.TextInput.Cursor.Foreground(Accent)
	f.TextInput.Prompt = f.TextInput.Prompt.Foreground(Accent)

	t.Blurred.Title = t.Blurred.Title.Foreground(subtle)
	return t
}

// Steps renders a tab bar of wizard phases with the active one highlighted,
// e.g. Connection › Defaults › Access › Review.
func Steps(active string, steps ...string) string {
	activeStyle := lipgloss.NewStyle().Bold(true).Foreground(invert).Background(Accent).Padding(0, 1)
	idleStyle := lipgloss.NewStyle().Foreground(subtle).Padding(0, 1)
	sep := lipgloss.NewStyle().Foreground(subtle).Render("›")

	parts := make([]string, 0, len(steps))
	for _, s := range steps {
		if s == active {
			parts = append(parts, activeStyle.Render(s))
		} else {
			parts = append(parts, idleStyle.Render(s))
		}
	}
	return strings.Join(parts, sep)
}

// Subtitle renders a short line of muted text, e.g. a one-line description
// under the wizard's phase tabs.
func Subtitle(text string) string {
	return renderLines(lipgloss.NewStyle().Foreground(subtle), text)
}

// Muted dims text with the same subtle color Subtitle uses — for a
// picker option that's present but has nothing to act on (still
// listed, just visually deprioritized against options that do).
func Muted(text string) string {
	return renderLines(lipgloss.NewStyle().Foreground(subtle), text)
}

// Warnf renders a warning/error line (e.g. stderr output) in a color that
// stands out from normal text, so it isn't missed among plain prompt output.
func Warnf(text string) string {
	return renderLines(lipgloss.NewStyle().Foreground(warn), text)
}

// renderLines styles each line of text separately. lipgloss's Render pads
// every line of a multi-line string to the longest one, which turns a
// long error followed by a newline into a screen-wide run of spaces.
func renderLines(st lipgloss.Style, text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = st.Render(l)
		}
	}
	return strings.Join(lines, "\n")
}
