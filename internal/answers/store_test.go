package answers

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// testStore keeps homes under a temp dir; system items are the ones named
// "sys-*" and ufw.
func testStore(t *testing.T) (*Store, func(string) string) {
	t.Helper()
	root := t.TempDir()
	home := func(u string) string { return filepath.Join(root, "home", u) }
	s := &Store{
		State:    filepath.Join(root, "state"),
		IsSystem: func(id string) bool { return id == "zram" || id == "docker" },
		Account: func(name string) (Account, error) {
			if err := os.MkdirAll(home(name), 0o755); err != nil {
				return Account{}, err
			}
			return Account{Home: home(name), UID: os.Getuid(), GID: os.Getgid()}, nil
		},
	}
	t.Cleanup(func() {
		if s.DB != nil {
			_ = s.DB.Close()
		}
	})
	return s, home
}

func splitFixture(t *testing.T, s *Store, home func(string) string) {
	t.Helper()
	if err := os.MkdirAll(s.State, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.State, SystemFile), []byte(`{"version":1,"users":{"ada":{}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(userPath(home("ada"))), 0700); err != nil {
		t.Fatal(err)
	}
}

func userPath(home string) string { return filepath.Join(append([]string{home}, UserFile...)...) }

func TestStoreTwoUsers(t *testing.T) {
	s, home := testStore(t)
	ada := &Answers{User: "ada", Picks: []string{"docker", "zsh"}, Git: Git{Name: "Ada"}, TZ: "UTC", MCPPort: 8080, Theme: "covert"}
	if err := s.Save(ada); err != nil {
		t.Fatal(err)
	}
	bob, _, err := s.Load("bob")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(bob.Picks, []string{"docker"}) || bob.Git.Name != "" || bob.TZ != "UTC" {
		t.Errorf("bob before his run = %+v", bob)
	}
	if p, _ := s.Port("bob"); p != 8081 {
		t.Errorf("bob's port = %d, want 8081", p)
	}
	bob.Picks = append(bob.Picks, "go")
	bob.Git.Name, bob.MCPPort = "Bob", 8081
	if err := s.Save(bob); err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Load("ada")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Picks, []string{"docker", "zsh"}) || a.Git.Name != "Ada" || a.MCPPort != 8080 || a.Theme != "covert" || bob.Theme != "" {
		t.Errorf("ada after bob's run = %+v", a)
	}
	if users, _, _ := s.Users(); !reflect.DeepEqual(users, []string{"ada", "bob"}) {
		t.Errorf("users = %v", users)
	}
	if _, err := os.Stat(userPath(home("bob"))); !os.IsNotExist(err) {
		t.Fatal("wrote home file")
	}
	if c, _, _ := s.Load("bob"); c.User != "bob" || !reflect.DeepEqual(c.Picks, []string{"docker", "go"}) {
		t.Errorf("bob = %+v", c)
	}
}

func TestStoreUserFileCantPickSystemItems(t *testing.T) {
	s, home := testStore(t)
	splitFixture(t, s, home)
	p := userPath(home("ada"))
	if err := os.WriteFile(p, []byte(`{"version":1,"picks":["zsh","zram"],"hand":["zram"],"layers":{"foo":["zram"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a, notes, err := s.Load("ada")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Picks, []string{"zsh"}) || len(a.Hand) > 0 || len(a.Layers["foo"]) > 0 {
		t.Errorf("picks = %v", a.Picks)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "ignored zram") {
		t.Errorf("notes = %v", notes)
	}
}

func TestStoreRefusesSymlinks(t *testing.T) {
	s, home := testStore(t)
	splitFixture(t, s, home)
	secret := filepath.Join(t.TempDir(), "shadow")
	if err := os.WriteFile(secret, []byte("root:$6$secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Account("ada"); err != nil {
		t.Fatal(err)
	}
	p := userPath(home("ada"))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, p); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.Load("ada")
	if err == nil || !strings.Contains(err.Error(), "symlink") || strings.Contains(err.Error(), "secret") {
		t.Errorf("symlinked file: err = %v", err)
	}
	// A symlinked directory on the way is refused too, for reads and writes.
	if err := os.RemoveAll(filepath.Join(home("ada"), ".config")); err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(home("ada"), ".config")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load("ada"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlinked dir, load: err = %v", err)
	}
	if err := s.Save(&Answers{User: "ada"}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("symlinked dir, save: err = %v", err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("wrote through the symlink: %v", entries)
	}
}

func TestStoreBadJSONNotQuoted(t *testing.T) {
	s, home := testStore(t)
	splitFixture(t, s, home)
	if _, err := s.Account("ada"); err != nil {
		t.Fatal(err)
	}
	p := userPath(home("ada"))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("hunter2-not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Load("ada"); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("err = %v", err)
	}
}

// Phase 1's answers.json is split on first use; its gateway keeps 8080.
func TestStoreMigrates(t *testing.T) {
	s, home := testStore(t)
	old := &Answers{User: "ada", Picks: []string{"zram", "mcpjungle"}, Git: Git{Name: "Ada"}, TZ: "UTC"}
	if err := Write(s.State, old); err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Load("ada")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Picks, []string{"zram", "mcpjungle"}) || a.Git.Name != "Ada" || a.TZ != "UTC" || a.MCPPort != 8080 {
		t.Errorf("migrated = %+v", a)
	}
	for _, f := range []string{filepath.Join(s.State, SystemFile), filepath.Join(s.State, File+".old"), userPath(home("ada"))} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("unexpected migration write: %s", f)
		}
	}
	if p, _ := s.Port("bob"); p != 8081 {
		t.Errorf("bob's port = %d", p)
	}
}

// Each git host's key and the accept-new setting round-trip; answers
// saved before (a mode, no key) load as they were.
func TestStoreGitKeys(t *testing.T) {
	s, _ := testStore(t)
	a := &Answers{User: "ada", Picks: []string{"github", "gitlab", "bitbucket"}, SSHAcceptNew: "on",
		GitHub: GitHost{Key: "~/.ssh/identities/github"}, GitLab: GitHost{Key: NoKey, Host: "git.acme.io"}, Bitbucket: GitHost{Mode: "sent", Key: "~/.ssh/work"}}
	if err := s.Save(a); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.Load("ada")
	if err != nil {
		t.Fatal(err)
	}
	if got.GitHub != a.GitHub || got.GitLab != a.GitLab || got.Bitbucket != a.Bitbucket || got.SSHAcceptNew != "on" {
		t.Errorf("loaded %+v %+v %+v %q", got.GitHub, got.GitLab, got.Bitbucket, got.SSHAcceptNew)
	}
	for _, mode := range []string{"", "agent", "key", "sent", "own", "token"} {
		s, home := testStore(t)
		splitFixture(t, s, home)
		old := fmt.Sprintf("{\"version\":1,\"picks\":[\"github\"],\"github\":{\"mode\":\"%s\"}}", mode)
		if err := os.WriteFile(userPath(home("ada")), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		got, _, err := s.Load("ada")
		if err != nil {
			t.Fatal(err)
		}
		if got.GitHub != (GitHost{Mode: mode}) || got.SSHAcceptNew != "" {
			t.Errorf("mode %q loaded as %+v", mode, got.GitHub)
		}
	}
}

// Git accounts (the Git tab) come back as saved: the custom hosts, each
// account's name and email, and gitkey picked for them isn't taken for
// the old item (GitHub left as it was).
func TestStoreGitAccounts(t *testing.T) {
	s, _ := testStore(t)
	in := &Answers{User: "ada", Picks: []string{"github", "gitkey"},
		GitHub:    GitHost{Name: "Ada", Email: "ada@home.example"},
		GitCustom: []GitCustom{{Host: "git.example.com", Port: 2222, User: "forge", GitHost: GitHost{Key: NoKey, Email: "ada@work.example"}}}}
	if err := s.Save(in); err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Load("ada")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.GitCustom, in.GitCustom) || a.GitHub != in.GitHub || !slices.Contains(a.Picks, "gitkey") {
		t.Errorf("loaded %+v %+v %v", a.GitCustom, a.GitHub, a.Picks)
	}
}
