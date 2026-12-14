package ui

import "testing"

func TestSettingsOpensAWSProfiles(t *testing.T) {
	m := testMenu(true)
	m.openTab("settings")
	m.sel = len(m.settingsRows()) - 1
	mk(m, "enter")
	if !m.ended || m.result.Kind != MenuAWS {
		t.Fatal(m.result)
	}
}
