package ui

import (
	"strings"
	"testing"
)

func TestHistoryFilter(t *testing.T) {
	m := &Menu{}
	m.info.History = func(id string, page int) ([]string, error) {
		if id == "git" && page == 0 {
			return []string{"setup · failed", "E: apt failed"}, nil
		}
		return nil, nil
	}
	m.open("history")
	for _, k := range []string{"/", "g", "i", "t", "enter"} {
		m.key(k)
	}
	if got := strings.Join(m.historyLines(80, 10), " "); !strings.Contains(got, "E: apt failed") {
		t.Fatal(got)
	}
	m.key("n")
	if got := strings.Join(m.historyLines(80, 10), " "); !strings.Contains(got, "No matching runs.") {
		t.Fatal(got)
	}
}
