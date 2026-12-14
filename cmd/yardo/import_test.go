package main

import (
	"bytes"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
)

func TestExportCutoverRollback(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	if err := answers.Write(state, &answers.Answers{User: me.Username, Picks: []string{"terraform", "dbclients"}}); err != nil {
		t.Fatal(err)
	}
	export := func(dir string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		if err := cli([]string{"--state", dir, "--user", me.Username, "export"}, &out, &stderr); err != nil {
			t.Fatal(err, stderr.String())
		}
		return out.String()
	}
	before := export(state)
	if _, err := os.Stat(filepath.Join(state, "yardo.db")); !os.IsNotExist(err) {
		t.Fatal("export created state")
	}
	original, err := os.ReadFile(filepath.Join(state, answers.File))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := cli([]string{"--state", state, "--user", me.Username, "status"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if after := export(state); after != before {
		t.Fatal("export changed after migration", after, before)
	}
	if py, err := exec.LookPath("python3"); err == nil {
		c := exec.Command(py, "../../internal/assets/picker.py", "answers", "read", state)
		c.Env = append(os.Environ(), "YARDO_ACCOUNT="+me.Username)
		if b, err := c.CombinedOutput(); err != nil || !bytes.Contains(b, []byte("terraform")) {
			t.Fatal(string(b), err)
		}
	}
	restore := t.TempDir()
	if err := os.WriteFile(filepath.Join(restore, answers.File), original, 0600); err != nil {
		t.Fatal(err)
	}
	if export(restore) != before {
		t.Fatal("rollback export differs")
	}
}

func TestOperationalImport(t *testing.T) {
	o := options{state: filepath.Join(t.TempDir(), "state")}
	put := func(path, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	st := answers.Store{State: o.state, IsSystem: func(string) bool { return false }}
	put(filepath.Join(o.state, "answers.json"), `{"version":1,"user":"ada"}`)
	p := filepath.Join(o.state, "created.json")
	put(p, `[{"kind":"file","value":"relative"}]`)
	if err := st.Open(true, o.importState); err == nil {
		t.Fatal("invalid file record")
	}
	put(p, `[{"kind":"tailscale"},{"kind":"tailscale"}]`)
	put(appliedFile(o.state, "ada"), `{"docker":"invalid"}`)
	if err := st.Open(true, o.importState); err == nil {
		t.Fatal("invalid marker")
	}
	put(appliedFile(o.state, "ada"), `{"docker":"2025-01-01T00:00:00Z"}`)
	put(filepath.Join(o.state, "status", "ada.json"), "invalid")
	put(lastRunFile(o.state, "ada"), `{"when":"2025-01-01T00:00:00Z","lines":[{"status":"fail","text":"SECRET","tail":["SECRET"]}]}`)
	if err := st.Open(true, o.importState); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.DB.Close() }()
	if _, notes, err := st.Users(); err != nil || len(notes) != 1 {
		t.Fatal(notes, err)
	}
	for query, want := range map[string]int{
		"SELECT count(*) FROM resources":                                            1,
		"SELECT count(*) FROM applied WHERE yardo_version=''":                       1,
		"SELECT count(*) FROM versions":                                             0,
		"SELECT count(*) FROM items":                                                0,
		"SELECT count(*) FROM steps WHERE duration IS NULL":                         1,
		"SELECT count(*) FROM runs WHERE end IS NULL AND instr(summary,'SECRET')=0": 1,
	} {
		var got int
		if err := st.DB.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Fatal(query, got, err)
		}
	}
}
