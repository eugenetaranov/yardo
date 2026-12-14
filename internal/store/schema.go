package store

import (
	"database/sql"
	"fmt"
)

const schema = `
CREATE TABLE machine(id INTEGER PRIMARY KEY CHECK(id=1), settings BLOB NOT NULL);
CREATE TABLE accounts(user TEXT PRIMARY KEY, port INTEGER UNIQUE CHECK(port BETWEEN 1 AND 65535), settings BLOB NOT NULL);
CREATE TABLE resources(id INTEGER PRIMARY KEY, scope TEXT NOT NULL, kind TEXT NOT NULL, value TEXT NOT NULL, UNIQUE(scope,kind,value));
CREATE TABLE runs(id INTEGER PRIMARY KEY,user TEXT NOT NULL,action TEXT NOT NULL,start INTEGER,end INTEGER,outcome TEXT NOT NULL,yardo_version TEXT,summary BLOB);
CREATE INDEX recent ON runs(user,start DESC,id DESC);
CREATE TABLE steps(run_id INTEGER REFERENCES runs,ordinal INTEGER,label TEXT,result TEXT,duration INTEGER,tail BLOB,PRIMARY KEY(run_id,ordinal));
CREATE TABLE items(run_id INTEGER,ordinal INTEGER,item TEXT,PRIMARY KEY(item,run_id,ordinal),FOREIGN KEY(run_id,ordinal) REFERENCES steps);
CREATE TABLE applied(user TEXT,item TEXT,at TEXT,yardo_version TEXT,run_id INTEGER REFERENCES runs,PRIMARY KEY(user,item));
CREATE TABLE versions(user TEXT,item TEXT,provider TEXT,tool TEXT,version TEXT,PRIMARY KEY(user,item,provider,tool),FOREIGN KEY(user,item) REFERENCES applied ON DELETE CASCADE);
CREATE TABLE snapshots(user TEXT PRIMARY KEY,data BLOB NOT NULL);
CREATE TABLE observations(run_id INTEGER REFERENCES runs,item TEXT,provider TEXT,tool TEXT,version TEXT,PRIMARY KEY(run_id,item,provider,tool));
PRAGMA user_version=1;`

func (s *Store) init(write, missing bool, seed func(*sql.Tx) error) error {
	var v int
	if err := s.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	switch v {
	case 0:
		if !missing {
			return fmt.Errorf("unrecognized or incomplete database")
		}
		err := s.Update(func(tx *sql.Tx) error {
			if _, err := tx.Exec(schema); err != nil {
				return err
			}
			if seed != nil {
				return seed(tx)
			}
			return nil
		})
		if err != nil {
			return err
		}
	case 1:
		var result string
		if err := s.QueryRow("PRAGMA quick_check(1)").Scan(&result); err != nil {
			return err
		}
		if result != "ok" {
			return fmt.Errorf("database integrity check failed")
		}
	default:
		return fmt.Errorf("unsupported database version %d", v)
	}
	if !write {
		_, err := s.Exec("PRAGMA query_only=ON")
		return err
	}
	_, err := s.Exec("UPDATE runs SET outcome='interrupted' WHERE outcome='running'")
	return err
}
