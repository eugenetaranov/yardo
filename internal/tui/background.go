package tui

import (
	"os"
	"strconv"
	"strings"
)

// DetectBackground sets Dark: YARDO_BACKGROUND (light or dark) when it's
// set, else COLORFGBG's background, else what the terminal answers when
// asked (it waits a moment at most). Not a terminal, or no answer: dark.
func DetectBackground() {
	switch strings.ToLower(os.Getenv("YARDO_BACKGROUND")) {
	case "light":
		Dark = false
		return
	case "dark":
		Dark = true
		return
	}
	if fgbg := os.Getenv("COLORFGBG"); strings.Contains(fgbg, ";") {
		parts := strings.Split(fgbg, ";")
		if n, err := strconv.Atoi(parts[len(parts)-1]); err == nil {
			// 0–6 and 8 are dark colours; 7 and 9–15 light ones.
			Dark = n < 7 || n == 8
			return
		}
	}
	if r, g, b, ok := queryBackground(); ok {
		Dark = isDark(r, g, b)
	}
}

// isDark says whether a colour (each 0–255) reads as dark.
func isDark(r, g, b int) bool { return (299*r+587*g+114*b)/1000 < 128 }

// parseOSC11 reads a terminal's answer to "\x1b]11;?": rgb:RRRR/GGGG/BBBB
// (or 2 hex digits each), its colour in 0–255.
func parseOSC11(s string) (r, g, b int, ok bool) {
	i := strings.Index(s, "rgb:")
	if i < 0 {
		return 0, 0, 0, false
	}
	s = s[i+4:]
	if j := strings.IndexAny(s, "\x07\x1b"); j >= 0 {
		s = s[:j]
	}
	parts := strings.Split(s, "/")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	var c [3]int
	for n, p := range parts {
		if p == "" || len(p) > 4 {
			return 0, 0, 0, false
		}
		v, err := strconv.ParseUint(p, 16, 16)
		if err != nil {
			return 0, 0, 0, false
		}
		// Scale 1–4 hex digits to 0–255.
		max := uint64(1)<<(4*len(p)) - 1
		c[n] = int(v * 255 / max)
	}
	return c[0], c[1], c[2], true
}
