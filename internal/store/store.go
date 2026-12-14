// Package store owns Yardo's private SQLite connection and writer lease.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	_ "modernc.org/sqlite"
)

const File = "yardo.db"

type Store struct {
	*sql.DB
	lease *os.File
}

func (s *Store) Close() error {
	err := s.DB.Close()
	if s.lease != nil {
		err = errors.Join(err, s.lease.Close())
	}
	return err
}

func private(path string, dir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st := info.Sys().(*syscall.Stat_t)
	if int(st.Uid) != os.Geteuid() || info.IsDir() != dir ||
		(!dir && (!info.Mode().IsRegular() || st.Nlink != 1 || info.Mode().Perm()&0077 != 0)) || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("unsafe owner, type or permissions: %s", path)
	}
	return nil
}

// Open holds an exclusive directory lock for the entire writer lifetime.
// A missing database on a preview is represented by a private in-memory DB.
func Open(dir string, write bool, seed func(*sql.Tx) error) (*Store, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, File)
	s := &Store{}
	if write {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
	}
	if err := private(dir, true); err != nil && (write || !os.IsNotExist(err)) {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			if s.DB != nil {
				_ = s.DB.Close()
			}
			if s.lease != nil {
				_ = s.lease.Close()
			}
		}
	}()
	mode := "ro"
	if write {
		if err := os.Chmod(dir, 0700); err != nil {
			return nil, err
		}
		s.lease, err = os.Open(dir)
		if err != nil {
			return nil, err
		}
		if err := syscall.Flock(int(s.lease.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			return nil, fmt.Errorf("cannot lock yardo state: %w", err)
		}
		mode = "rw"
	}
	err = private(path, false)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return nil, err
	}
	for _, suffix := range []string{"-journal", "-shm", "-wal"} {
		if err := private(path+suffix, false); err != nil && !os.IsNotExist(err) {
			return nil, err
		} else if err == nil && missing {
			return nil, fmt.Errorf("orphaned SQLite file: %s", path+suffix)
		}
	}
	if missing && write {
		f, err := os.CreateTemp(dir, ".yardo-import-*")
		if err != nil {
			return nil, err
		}
		defer os.Remove(f.Name())
		path = f.Name()
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode}
	dsn := u.String()
	if missing && !write {
		dsn = "file::memory:?mode=memory"
	}
	if err := s.connect(dsn); err != nil {
		return nil, err
	}
	if err := s.init(write, missing, seed); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if missing && write {
		if err := s.DB.Close(); err != nil {
			return nil, err
		}
		u.Path = filepath.Join(dir, File)
		if err := os.Rename(path, u.Path); err != nil {
			return nil, err
		}
		if err := s.connect(u.String()); err != nil {
			return nil, err
		}
	}
	ok = true
	return s, nil
}

func (s *Store) connect(dsn string) error {
	db, err := sql.Open("sqlite", dsn+"&_pragma=foreign_keys(1)&_pragma=busy_timeout(3000)")
	if err != nil {
		return err
	}
	s.DB = db
	s.SetMaxOpenConns(1)
	return s.Ping()
}

func (s *Store) Update(fn func(*sql.Tx) error) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
