package answers

import "testing"

func TestResourceDurability(t *testing.T) {
	s, _ := testStore(t)
	if err := s.Open(true, nil); err != nil {
		t.Fatal(err)
	}
	l := Ledger{DB: s.DB, Scope: "ada"}
	c := Created{"file", "/home/ada/.config/yardo/agent.env"}
	for range 2 {
		if err := l.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.Exec("INSERT INTO accounts VALUES('bad',-1,'{}')"); err == nil {
		t.Fatal("expected later failure")
	}
	if err := s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Drop(c); err == nil {
		t.Fatal("lost write error")
	}
	if err := s.Open(true, nil); err != nil {
		t.Fatal(err)
	}
	l.DB = s.DB
	if got, err := l.Read(); err != nil || len(got) != 1 || got[0] != c {
		t.Fatal(got, err)
	}
	l.Scope = "bob"
	if got, err := l.Read(); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}
