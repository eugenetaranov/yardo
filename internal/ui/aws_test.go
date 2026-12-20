package ui

import (
	"slices"
	"testing"
)

// AWS lives on Accounts: Settings has no row for it, and the search's
// Manage AWS profiles opens Accounts, on its AWS rows.
func TestAWSProfilesOnAccounts(t *testing.T) {
	m := testMenu(true)
	if slices.ContainsFunc(m.settingsRows(), func(r menuRow) bool { return r.label == "AWS profiles" }) {
		t.Errorf("Settings has AWS profiles: %+v", m.settingsRows())
	}
	n := slices.IndexFunc(m.everything(), func(f found) bool { return f.label == "Manage AWS profiles" })
	if n < 0 {
		t.Fatal("no Manage AWS profiles")
	}
	m.everything()[n].do()
	if m.ended || m.screen != "accounts" || m.accChoices()[m.sel].kind != "aws" {
		t.Errorf("Manage AWS profiles: on %s, ended %v", m.screen, m.ended)
	}
}
