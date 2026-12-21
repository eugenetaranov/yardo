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
