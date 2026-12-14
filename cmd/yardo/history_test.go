package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/creds"
	"github.com/eugenetaranov/yardo/internal/run"
	"github.com/eugenetaranov/yardo/internal/store"
)

func testHistory(t *testing.T, dir string) *store.Store {
	t.Helper()
	db, err := store.Open(dir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestHistory(t *testing.T) {
	dir := t.TempDir()
	db := testHistory(t, dir)
	start := func(user, action string) *journal {
		t.Helper()
		_, j, err := beginRun(context.Background(), db, user, action)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	var result error
	j := start("ada", "setup")
	sec := creds.New()
	sec.Cred["agentkeys OPENAI_API_KEY"] = "SECRET"
	sec.GHToken = "SECRET"
	j.identify("apt", "docker", "git")
	j.record(run.Line{Status: "ok", Text: string(sec.Encode())})
	j.identify("Docker", "docker")
	j.record(run.Line{Status: "fail", Text: "SECRET", Tail: []string{"SECRET", "E: apt failed"}})
	j.finish(t.Context(), &lastRun{Notes: []string{sec.GHToken}, Hints: []string{"Open a new shell SECRET"}}, &result)
	if result != nil {
		t.Fatal(result)
	}
	j = start("bob", "setup")
	j.finish(t.Context(), &lastRun{OK: true}, &result)
	j = start("ada", "remove")
	j.identify("Docker", "docker")
	j.record(run.Line{Status: "ok"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	j.finish(ctx, &lastRun{}, &result)
	j = start("ada", "setup")
	j.identify("Git", "git")
	j.record(run.Line{Status: "done"})
	reader, err := store.Open(dir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := historyPage(reader, "ada", "git", 0); err != nil || !strings.Contains(got[0], "running") {
		t.Fatal(got, err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	j.cancel()
	db = testHistory(t, dir)
	var out bytes.Buffer
	if err := printHistory(&out, db, "ada", ""); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"setup · interrupted", "remove · cancelled", "setup · failed", "E: apt failed"} {
		if !strings.Contains(text, want) {
			t.Fatal(text)
		}
	}
	if strings.Contains(text, "SECRET") || strings.Contains(text, "setup · ok") {
		t.Fatal(text)
	}
	if got, err := historyPage(db, "ada", "docker", 0); err != nil || !strings.Contains(got[0], "remove") {
		t.Fatal(got, err)
	}
	if got, err := historyPage(db, "ada", "unknown", 0); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil || bytes.Contains(b, []byte("SECRET")) {
			t.Fatal(f.Name(), err)
		}
	}
	if got := safeTail(strings.Split(strings.Repeat("permission denied\n", 20)+"permission denied", "\n")); len(got) != 10 {
		t.Fatal(got)
	}
}
