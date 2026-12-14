package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// Every look has a key, a name and all its marks; the keys differ.
func TestLooks(t *testing.T) {
	seen := map[string]bool{}
	for _, l := range Looks {
		m := l.Mark
		if l.Key == "" || l.Name == "" || l.Brand == "" || l.Sep == "" || seen[l.Key] ||
			m.OK == "" || m.Down == "" || m.Partial == "" || m.Need == "" || m.Update == "" || m.Unchecked == "" || m.Warn == "" {
			t.Errorf("look %+v", l)
		}
		seen[l.Key] = true
	}
	for _, l := range Looks {
		for _, p := range []Palette{l.Dark, l.Light} {
			if p.Muted == "" || p.Border == "" || p.Field == "" || p.OK == "" || p.Warn == "" || p.Bad == "" || p.Info == "" || p.Ink == "" ||
				(p.Accent == "") != (l.Key == "classic") {
				t.Errorf("%s: palette %+v", l.Key, p)
			}
		}
	}
	if Looks[0].Key != "classic" || Looks[0].Dark.Accent != "" {
		t.Errorf("Classic isn't first, on the user's accent")
	}
}

func TestTitle(t *testing.T) {
	t.Cleanup(func() { Use("classic", "#D97757") })
	if got := Title("Settings  ›  Look"); got != "Settings  ›  Look" {
		t.Errorf("classic: %q", got)
	}
	Use("bridge", "#D97757")
	if got := Title("Settings  ›  Look"); got != "SETTINGS  ▸  LOOK" {
		t.Errorf("bridge: %q", got)
	}
	if Accent != "#4FE3F0" {
		t.Errorf("bridge's accent is %q", Accent)
	}
	Use("classic", "#2BB3C0")
	if Accent != "#2BB3C0" {
		t.Errorf("classic takes the user's accent, not %q", Accent)
	}
}

// Text on the accent is dark, but white on a dark accent.
func TestInkOn(t *testing.T) {
	t.Cleanup(func() { Use("classic", "#D97757") })
	for bg, want := range map[string]string{"#D97757": "#1A1A1A", "#FFFFFF": "#1A1A1A", "#1E3A8A": "#FFFFFF", "#000000": "#FFFFFF", "12": "#1A1A1A"} {
		if got := InkOn(lipgloss.Color(bg), "#1A1A1A"); string(got) != want {
			t.Errorf("on %s: %s, want %s", bg, got, want)
		}
	}
	Use("classic", "#1E3A8A")
	if Ink() != "#FFFFFF" {
		t.Errorf("dark accent: ink %s", Ink())
	}
}

// A light terminal gets a look's light colours; Classic keeps the user's
// accent; a theme gone (covert) is Classic.
func TestLightAndGone(t *testing.T) {
	t.Cleanup(func() { Dark = true; Use("classic", "#D97757") })
	Dark = false
	Use("gruvbox", "#D97757")
	if Accent != "#AF3A03" || Pal.Border != "#D5C4A1" {
		t.Errorf("gruvbox light: %s %s", Accent, Pal.Border)
	}
	Use("classic", "#2BB3C0")
	if Accent != "#2BB3C0" || Pal.Muted != "#6E6E6E" {
		t.Errorf("classic light: %s %s", Accent, Pal.Muted)
	}
	Dark = true
	Use("covert", "#D97757")
	if Cur.Key != "classic" {
		t.Errorf("covert: %s", Cur.Key)
	}
	if tl, _, _, br := Corners(); tl != "╭" || br != "╯" {
		t.Errorf("classic corners %s %s", tl, br)
	}
}

func TestBackground(t *testing.T) {
	for in, want := range map[string][4]int{
		"\x1b]11;rgb:1e1e/1e1e/2e2e\x07\x1b[?62;c": {30, 30, 46, 1},
		"\x1b]11;rgb:ff/fb/eb\x1b\\":               {255, 251, 235, 1},
		"\x1b[?1;2c":                               {0, 0, 0, 0},
	} {
		r, g, b, ok := parseOSC11(in)
		if [4]int{r, g, b, map[bool]int{true: 1}[ok]} != want {
			t.Errorf("%q: %d %d %d %v", in, r, g, b, ok)
		}
	}
	if !isDark(30, 30, 46) || isDark(255, 251, 235) {
		t.Error("isDark")
	}
	for v, dark := range map[string]bool{"light": false, "dark": true} {
		t.Setenv("YARDO_BACKGROUND", v)
		DetectBackground()
		if Dark != dark {
			t.Errorf("YARDO_BACKGROUND=%s: dark %v", v, Dark)
		}
	}
	t.Setenv("YARDO_BACKGROUND", "")
	t.Setenv("COLORFGBG", "0;15")
	DetectBackground()
	if Dark {
		t.Error("COLORFGBG 0;15 is light")
	}
	Dark = true
}
