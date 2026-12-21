package ui

import "testing"

func TestGitTargetsSelectedAccount(t *testing.T) {
	for key, action := range map[string]string{"e": "edit", "d": "delete"} {
		m := testMenu(true)
		m.info.GitRows = []string{"GitHub", "GitLab"}
		m.info.GitIDs = []string{"provider:github", "provider:gitlab"}
		m.open("accounts")
		mk(m, "down", "down", key)
		if m.result.Kind != MenuGit || m.result.ID != "provider:gitlab" || m.result.Change != action {
			t.Fatal(m.result)
		}
	}
}

func TestProfileActionsStayOnSelectedRow(t *testing.T) {
	for key, want := range map[string]string{"e": "edit", "x": "disable", " ": "disable", "d": "delete", "s": "login", "w": "identity"} {
		m := testMenu(true)
		m.info.AWS = []Account{{Name: "dev"}, {Name: "--yes", State: "expired"}}
		m.open("accounts")
		mk(m, "down", "enter")
		if m.ended || m.dialog == nil || len(m.dialog.Opts) != 6 {
			t.Fatal(m.View())
		}
		mk(m, "esc", key)
		if m.result.Kind != MenuAWS || m.result.Change != want || m.result.ID != "--yes" {
			t.Fatal(m.result)
		}
	}
}
func TestDisabledProfileFocus(t *testing.T) {
	a := testApp()
	a.Menu.info.AWS = []Account{{Name: "dev"}, {Name: "prod"}}
	a.Menu.open("accounts")
	a.Reload(AppData{Info: HomeInfo{AWS: []Account{{Name: "prod"}, {Name: "dev", State: "disabled"}}}})
	m := a.Menu
	if m.sel != 1 {
		t.Fatal(m.sel)
	}
	mk(m, "e")
	if m.ended {
		t.Fatal(m.result)
	}
	mk(m, "enter", "enter")
	if m.result.ID != "dev" || m.result.Change != "enable" {
		t.Fatal(m.result)
	}
}
