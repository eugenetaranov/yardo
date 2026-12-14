package answers

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyLimits(t *testing.T) {
	s, home := testStore(t)
	splitFixture(t, s, home)
	p := userPath(home("ada"))
	if err := os.WriteFile(p, make([]byte, maxUserFile+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.legacyUser("ada"); err == nil {
		t.Fatal("accepted oversized file")
	}
	if err := os.WriteFile(p, []byte(`{"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if os.Getuid() == 0 {
		if err := os.Chown(p, 12345, 12345); err != nil {
			t.Fatal(err)
		}
	}
	s.Account = func(name string) (Account, error) { return Account{Home: home(name), UID: 23456}, nil }
	if _, err := s.legacyUser("ada"); err == nil {
		t.Fatal("accepted unrelated owner")
	}
}

func TestMultiAccountCutover(t *testing.T) {
	s, home := testStore(t)
	splitFixture(t, s, home)
	put := func(p, data string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(s.State, File), `{"version":1,"user":"stale"}`)
	put(filepath.Join(s.State, SystemFile), `{"version":1,"users":{"ada":{"mcp_port":8081},"bob":{"mcp_port":8080}}}`)
	for _, name := range []string{"ada", "bob"} {
		put(userPath(home(name)), `{"version":1,"theme":"`+name+`"}`)
	}
	fail := errors.New("stop import")
	if err := s.Open(true, func(*sql.Tx, []string) ([]string, error) { return nil, fail }); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if err := s.Open(true, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(userPath(home("ada"))); err != nil || string(b) != `{"version":1,"theme":"ada"}` {
		t.Fatal("changed source")
	}
	if err := s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	put(userPath(home("ada")), "broken")
	if err := s.Open(false, nil); err != nil {
		t.Fatal(err)
	}
	if users, _, err := s.Users(); err != nil || len(users) != 2 {
		t.Fatal(users, err)
	}
	for name, port := range map[string]int{"ada": 8081, "bob": 8080} {
		a, _, err := s.Load(name)
		if err != nil || a.Theme != name || a.MCPPort != port {
			t.Fatal(a, err)
		}
	}
}
