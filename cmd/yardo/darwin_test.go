package main

import (
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

func TestMacSupported(t *testing.T) {
	for _, tc := range []struct {
		version string
		brew    bool
		want    string
	}{
		{"15.1\n", true, ""},
		{"13.0", true, ""},
		{"12.7.4", true, "macOS 13 or later; this is macOS 12.7.4"},
		{"14.5", false, "Homebrew, which isn't installed"},
	} {
		err := macSupported(tc.version, tc.brew)
		if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("macSupported(%q, %v) = %v, want %q", tc.version, tc.brew, err, tc.want)
		}
	}
}

func TestMacUser(t *testing.T) {
	if u, err := macUser("", "ada"); u != "ada" || err != nil {
		t.Errorf("no flag: %q, %v", u, err)
	}
	if u, err := macUser("ada", "ada"); u != "ada" || err != nil {
		t.Errorf("--user ada: %q, %v", u, err)
	}
	if _, err := macUser("bob", "ada"); err == nil {
		t.Error("--user bob as ada: no error")
	}
}

func TestMacNeedsSudo(t *testing.T) {
	it := func(s ...catalog.Step) []*catalog.Item { return []*catalog.Item{{ID: "x", Steps: s}} }
	for _, tc := range []struct {
		items []*catalog.Item
		want  bool
	}{
		{it(catalog.Step{Type: "brew", Formulae: []string{"jq"}}, catalog.Step{Type: "file", To: "~/.tmux.conf"}), false},
		{it(catalog.Step{Type: "run", Cmd: "true", AsUser: true}), false},
		{it(catalog.Step{Type: "run", Cmd: "true"}), true},
		{it(catalog.Step{Type: "file", To: "/etc/x"}), true},
		{it(catalog.Step{Type: "user_shell", Shell: "/no/such/shell"}), true},
	} {
		if got := macNeedsSudo(tc.items); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.items[0].Steps, got, tc.want)
		}
	}
}

func TestHelpOnMac(t *testing.T) {
	defer func() { goos = "linux" }()
	goos = "darwin"
	got := forSystem("yardo sets up this Linux machine (Ubuntu or Debian) for you\n  sudo yardo --yes             re-apply\nrun sudo yardo status\n")
	want := "yardo sets up this Mac for you\n  yardo --yes                  re-apply\nrun yardo status\n"
	if got != want {
		t.Errorf("forSystem:\n%s\nwant:\n%s", got, want)
	}
}
