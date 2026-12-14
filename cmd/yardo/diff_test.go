package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/steps"
)

type versionProbe string

func (p versionProbe) Run(context.Context, steps.Cmd) ([]byte, error) {
	if p == "" {
		return nil, errors.New("no probe")
	}
	return []byte(`{"terraform":[{"version":"` + string(p) + `","installed":true,"active":true}]}`), nil
}

func TestLiveChanges(t *testing.T) {
	dir := t.TempDir()
	db := testHistory(t, dir)
	o := options{db: db}
	env := &steps.Env{User: "ada", Exec: versionProbe("1"), Resources: answers.Ledger{DB: db}}
	_, j, err := beginRun(t.Context(), db, "ada", "setup")
	if err != nil {
		t.Fatal(err)
	}
	extra := []string{"terraform"}
	ids := []string{"mise:terraform"}
	if err := o.capture(t.Context(), env, nil, extra, ids, j.id); err != nil {
		t.Fatal(err)
	}
	j.finish(t.Context(), &lastRun{OK: true}, &err)
	if err != nil {
		t.Fatal(err)
	}
	env.Exec = versionProbe("2")
	if err := o.capture(t.Context(), env, nil, extra, nil, j.id); err != nil {
		t.Fatal(err)
	}
	if err := saveStatus(t.Context(), env, dir, userStatus{User: "ada"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		live := observe(t.Context(), env, nil, extra)
		lines, err := differences(db, "ada", live)
		if err != nil || !strings.Contains(strings.Join(lines, "\n"), want) {
			t.Fatal(lines, err)
		}
	}
	check("1 → 2")
	env.Exec = versionProbe("")
	check("inconclusive")
	if err := saveBaselines(db, "ada", []observation{{id: "a", state: "ok"}, {id: "b", state: "partial"}}, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	lines, err := differences(db, "ada", []observation{{id: "a", state: "missing", tools: []toolVersion{{"apt", "test", "3"}}}, {id: "b", state: "partial"}})
	for _, want := range []string{"a: missing", "version unknown", "b: partial", "b: no baseline"} {
		if err != nil || !strings.Contains(strings.Join(lines, "\n"), want) {
			t.Fatal(lines, err)
		}
	}
	if err := clearBaseline(db, "ada", ids[0]); err != nil {
		t.Fatal(err)
	}
	check("no baseline")
	var n int
	if err := db.QueryRow("SELECT count(*) FROM observations WHERE version='1'").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

func TestReadOnlyLegacyCommands(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := answers.Write(dir, &answers.Answers{User: me.Username, Picks: []string{"terraform"}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "answers.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--yes", "--dry-run"}, {"--verify"}, {"history"}, {"diff"}, {"--version"}, {"remove", "terraform", "--dry-run"}} {
		var out bytes.Buffer
		err := cli(append([]string{"--state", dir, "--user", me.Username}, args...), &out, &out)
		if err != nil && args[0] != "--verify" {
			t.Fatal(args, err, out.String())
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
			t.Fatal(args, files, err)
		}
		if b, err := os.ReadFile(path); err != nil || !bytes.Equal(before, b) {
			t.Fatal(args, err)
		}
	}
}
