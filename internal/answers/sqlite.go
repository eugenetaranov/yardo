package answers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/eugenetaranov/yardo/internal/store"
)

// Open imports legacy state only when no database exists. A preview runs
// exactly the same decoder in memory.
func (s *Store) Open(write bool, extra func(*sql.Tx, []string) ([]string, error)) error {
	db, err := store.Open(s.State, write, func(tx *sql.Tx) error {
		sys, split, err := s.legacySystem()
		if err != nil {
			return err
		}
		users := map[string]*userFile{}
		if !split {
			a, notes, err := Read(s.State)
			if err != nil {
				return err
			}
			s.notes = append(s.notes, notes...)
			if a.User != "" {
				if slices.Contains(a.Picks, "mcpjungle") {
					a.MCPPort = FirstMCPPort
				}
				users[a.User] = s.split(sys, a)
			} else if len(a.Picks) > 0 {
				return errors.New("legacy answers have no user")
			}
		}
		var names []string
		for name, info := range sys.Users {
			if name == "." || !filepath.IsLocal(name) || filepath.Base(name) != name || info == nil {
				return fmt.Errorf("invalid registered account %q", name)
			}
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if split {
				uf, err := s.legacyUser(name)
				if err != nil {
					return err
				}
				a, notes, err := s.combine(sys, name, uf, nil)
				if err != nil {
					return err
				}
				s.notes = append(s.notes, notes...)
				copySys := &systemFile{Users: map[string]*UserInfo{}}
				users[name] = s.split(copySys, a)
			}
			if err := saveAccount(tx, name, sys.Users[name].MCPPort, users[name]); err != nil {
				return fmt.Errorf("import %s: %w", name, err)
			}
		}
		if err := saveMachine(tx, *sys); err != nil {
			return err
		}
		if extra != nil {
			notes, err := extra(tx, names)
			s.notes = append(s.notes, notes...)
			return err
		}
		return nil
	})
	if err == nil {
		s.DB = db
	}
	return err
}

func (s *Store) ensureWriter() error {
	if s.DB == nil {
		return s.Open(true, nil)
	}
	return nil
}

// ImportNotes drains migration warnings, including on commands which
// otherwise read no settings (for example, forget).
func (s *Store) ImportNotes() []string {
	notes := s.notes
	s.notes = nil
	return notes
}

func saveMachine(tx *sql.Tx, sys systemFile) error {
	sys.Users = nil
	b, err := json.Marshal(sys)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO machine VALUES(1,?)", b)
	return err
}

func saveAccount(tx *sql.Tx, name string, port int, uf *userFile) error {
	b, err := json.Marshal(uf)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO accounts VALUES(?,nullif(?,0),?) ON CONFLICT(user) DO UPDATE SET port=excluded.port,settings=excluded.settings`, name, port, b)
	return err
}

func (s *Store) persist(sys *systemFile, name string, uf *userFile) error {
	return s.DB.Update(func(tx *sql.Tx) error {
		if err := saveMachine(tx, *sys); err != nil {
			return err
		}
		return saveAccount(tx, name, sys.Users[name].MCPPort, uf)
	})
}

func (s *Store) readSystem() (*systemFile, []string, error) {
	if err := s.ensureWriter(); err != nil {
		return nil, nil, err
	}
	var b []byte
	if err := s.DB.QueryRow("SELECT settings FROM machine WHERE id=1").Scan(&b); err != nil {
		return nil, nil, err
	}
	var sys systemFile
	if err := json.Unmarshal(b, &sys); err != nil {
		return nil, nil, err
	}
	sys.Users = map[string]*UserInfo{}
	rows, err := s.DB.Query("SELECT user,coalesce(port,0) FROM accounts")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		var u UserInfo
		if err := rows.Scan(&name, &u.MCPPort); err != nil {
			return nil, nil, err
		}
		sys.Users[name] = &u
	}
	return &sys, s.ImportNotes(), rows.Err()
}

func (s *Store) readUser(name string) (*userFile, error) {
	var b []byte
	err := s.DB.QueryRow("SELECT settings FROM accounts WHERE user=?", name).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return &userFile{Version: Version}, nil
	}
	if err != nil {
		return nil, err
	}
	var uf userFile
	err = json.Unmarshal(b, &uf)
	return &uf, err
}
