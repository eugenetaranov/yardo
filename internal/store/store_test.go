package store

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state ?")
	db, err := Open(dir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	path := filepath.Join(dir, File)
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatal(fi, err)
	}
	if _, err := Open(dir, true, nil); err == nil {
		t.Fatal("second writer")
	}
	r, err := Open(dir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if _, err := r.Exec("DELETE FROM accounts"); err == nil {
		t.Fatal("writable preview")
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(link, false, nil); err == nil {
		t.Fatal("followed link")
	}
	if os.Geteuid() == 0 {
		if err := os.Chown(path, 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(dir, false, nil); err == nil {
			t.Fatal("wrong owner")
		}
	}
}

func TestCutover(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, File)
	fail := errors.New("interrupted")
	seed := func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO accounts VALUES('ada',8080,'{}')"); err != nil {
			return err
		}
		return fail
	}
	if _, err := Open(dir, true, seed); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("partial import")
	}
	db, err := Open(dir, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version=99"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, true, seed); err == nil || errors.Is(err, fail) {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("bad database"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, true, nil); err == nil {
		t.Fatal("accepted corrupt file")
	}
}
