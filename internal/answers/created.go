package answers

import (
	"errors"

	"github.com/eugenetaranov/yardo/internal/store"
)

// Created contains only the non-secret identifier needed by forget.
type Created struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Ledger's empty scope denotes machine resources and unscoped legacy entries.
type Ledger struct {
	DB    *store.Store
	Scope string
}

func (l Ledger) Read() ([]Created, error) {
	rows, err := l.DB.Query("SELECT kind,value FROM resources WHERE scope=? ORDER BY id", l.Scope)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Created
	for rows.Next() {
		var c Created
		if err := rows.Scan(&c.Kind, &c.Value); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (l Ledger) Add(c Created) error {
	if l.DB == nil {
		return errors.New("missing resource store")
	}
	_, err := l.DB.Exec("INSERT OR IGNORE INTO resources(scope,kind,value) VALUES(?,?,?)", l.Scope, c.Kind, c.Value)
	return err
}

func (l Ledger) Drop(c Created) error {
	if l.DB == nil {
		return errors.New("missing resource store")
	}
	_, err := l.DB.Exec("DELETE FROM resources WHERE scope=? AND kind=? AND value=?", l.Scope, c.Kind, c.Value)
	return err
}
