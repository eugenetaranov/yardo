package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/run"
	"github.com/eugenetaranov/yardo/internal/store"
)

type journal struct {
	db     *store.Store
	id     int64
	cancel context.CancelFunc
	start  time.Time
	label  string
	ids    []string
	lines  []run.Line
	err    error
}

func beginRun(ctx context.Context, db *store.Store, user, action string) (context.Context, *journal, error) {
	r, err := db.Exec("INSERT INTO runs(user,action,start,outcome,yardo_version) VALUES(?,?,?,'running',?)", user, action, time.Now().UnixMilli(), version)
	if err != nil {
		return ctx, nil, err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return ctx, nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	j := &journal{db: db, id: id, cancel: cancel}
	j.identify("Getting ready")
	return ctx, j, nil
}

func (j *journal) identify(label string, ids ...string) {
	j.start, j.label, j.ids = time.Now(), label, ids
}

// Result text contains arbitrary subprocess errors. Use only the separately
// supplied catalog label, and a small vocabulary of safe diagnostics.
func (j *journal) record(l run.Line) {
	if j.err != nil {
		return
	}
	l.Text = j.label
	l.Tail = safeTail(l.Tail)
	index := len(j.lines)
	j.err = j.db.Update(func(tx *sql.Tx) error {
		tail, err := json.Marshal(l.Tail)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO steps VALUES(?,?,?,?,?,?)", j.id, index, l.Text, l.Status, time.Since(j.start).Milliseconds(), tail); err != nil {
			return err
		}
		for _, id := range j.ids {
			if _, err := tx.Exec("INSERT OR IGNORE INTO items VALUES(?,?,?)", j.id, index, id); err != nil {
				return err
			}
		}
		return nil
	})
	if j.err != nil {
		j.cancel()
		return
	}
	j.lines = append(j.lines, l)
}

var safeNote = regexp.MustCompile(`^(Created user [a-z_][a-z0-9_-]* \(passwordless sudo, no password or SSH key\)|MCP servers: add GitHub, Jira, Grafana and more|Open a new shell|Start a new shell)`)

func safeNotes(lines []string) []string {
	var out []string
	for _, line := range lines {
		if line == newShellHint([]string{"zshbin"}) || line == newShellHint([]string{"mise"}) {
			out = append(out, line)
			continue
		}
		if s := safeNote.FindString(line); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (j *journal) finish(ctx context.Context, last *lastRun, errp *error) {
	defer j.cancel()
	outcome := "ok"
	if *errp != nil || !last.OK || j.err != nil {
		outcome = "failed"
	}
	if ctx.Err() != nil && j.err == nil {
		outcome = "cancelled"
	}
	last.OK = outcome == "ok"
	if last.When.IsZero() {
		last.When = time.Now()
	}
	last.Notes, last.Hints = safeNotes(last.Notes), safeNotes(last.Hints)
	for i, l := range last.Lines {
		if i < len(j.lines) && len(l.Tail) > 0 {
			j.lines[i].Tail = safeTail(l.Tail)
		}
	}
	last.Lines = j.lines
	b, err := json.Marshal(last)
	if err == nil {
		err = j.db.Update(func(tx *sql.Tx) error {
			for i, l := range last.Lines {
				if len(l.Tail) == 0 {
					continue
				}
				tail, err := json.Marshal(l.Tail)
				if err != nil {
					return err
				}
				if _, err := tx.Exec("UPDATE steps SET tail=? WHERE run_id=? AND ordinal=?", tail, j.id, i); err != nil {
					return err
				}
			}
			_, err := tx.Exec("UPDATE runs SET outcome=?,end=?,summary=? WHERE id=?", outcome, time.Now().UnixMilli(), b, j.id)
			return err
		})
	}
	if err = errors.Join(err, j.err); err != nil {
		*errp = errors.Join(*errp, fmt.Errorf("saving history for %s: %w", strings.Join(j.ids, ", "), err))
	}
}
