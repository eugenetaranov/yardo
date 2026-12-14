package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
)

func legacyJSON(path string, dest any) (bool, error) {
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("%s: expected regular file", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if json.Unmarshal(b, dest) != nil || strings.TrimSpace(string(b)) == "null" {
		return false, fmt.Errorf("%s: invalid state", path)
	}
	return true, nil
}

var keyRecord = regexp.MustCompile(`^[0-9]+\t[^\t\r\n]+\t(auth|signing)$`)

func validResource(c answers.Created) bool {
	switch c.Kind {
	case "file", "block":
		return filepath.IsAbs(c.Value) && filepath.Clean(c.Value) == c.Value
	case "registry":
		return c.Value != "" && !strings.HasPrefix(c.Value, "-") && !strings.ContainsAny(c.Value, " @\t\r\n")
	case "gh_key":
		return keyRecord.MatchString(c.Value)
	case "tailscale", "netbird", "gh_login":
		return c.Value == ""
	}
	return false
}

func (o *options) importState(tx *sql.Tx, users []string) ([]string, error) {
	var notes []string
	for _, user := range append([]string{""}, users...) {
		var resources []answers.Created
		p := filepath.Join(o.state, user, "created.json")
		if _, err := legacyJSON(p, &resources); err != nil {
			return nil, err
		}
		for _, c := range resources {
			if !validResource(c) {
				return nil, fmt.Errorf("%s: invalid resource", p)
			}
			if _, err := tx.Exec("INSERT OR IGNORE INTO resources(scope,kind,value) VALUES(?,?,?)", user, c.Kind, c.Value); err != nil {
				return nil, err
			}
		}
		if user == "" {
			continue
		}
		var applied map[string]string
		p = appliedFile(o.state, user)
		if _, err := legacyJSON(p, &applied); err != nil {
			return nil, err
		}
		for id, v := range applied {
			at, by, _ := strings.Cut(v, " ")
			if _, err := time.Parse(time.RFC3339, at); err != nil || id == "" {
				return nil, fmt.Errorf("%s: invalid applied marker", p)
			}
			if _, err := tx.Exec("INSERT INTO applied(user,item,at,yardo_version) VALUES(?,?,?,?)", user, id, at, by); err != nil {
				return nil, err
			}
		}
		var snapshot struct {
			Schema    int    `json:"schema"`
			CheckedAt string `json:"checked_at"`
			userStatus
		}
		p = filepath.Join(o.state, "status", user+".json")
		if found, err := legacyJSON(p, &snapshot); err != nil || found && (snapshot.Schema != statusSchema || snapshot.User != user) {
			notes = append(notes, "Skipped invalid status: "+p)
		} else if found {
			for i := range snapshot.Items {
				it := &snapshot.Items[i]
				it.Detail, it.Inputs, it.Updates = "", nil, nil
			}
			b, err := json.Marshal(snapshot)
			if err != nil {
				return nil, err
			}
			if _, err := tx.Exec("INSERT INTO snapshots VALUES(?,?)", user, b); err != nil {
				return nil, err
			}
		}
		var last lastRun
		p = lastRunFile(o.state, user)
		if found, err := legacyJSON(p, &last); err != nil || found && !validLast(last) {
			notes = append(notes, "Skipped invalid last run: "+p)
		} else if found {
			if err := importLast(tx, user, last); err != nil {
				return nil, err
			}
		}
	}
	return notes, nil
}

func validLast(last lastRun) bool {
	for _, l := range last.Lines {
		switch l.Status {
		case "ok", "done", "fail", "skip":
		default:
			return false
		}
	}
	return !last.When.IsZero()
}

// Legacy results have neither a stable item id nor duration. Only retain
// known diagnostic lines; legacy free text may include command output.
var diagnostic = regexp.MustCompile(`^(E: (Unable to locate package|apt failed)|exit status [0-9]+|permission denied|command not found|context canceled)$`)

func safeTail(lines []string) []string {
	var out []string
	size := 0
	for _, line := range lines[max(0, len(lines)-10):] {
		if diagnostic.MatchString(line) && size+len(line)+1 <= 4096 {
			out = append(out, line)
			size += len(line) + 1
		}
	}
	return out
}

func importLast(tx *sql.Tx, user string, last lastRun) error {
	outcome := "failed"
	if last.OK {
		outcome = "ok"
	}
	last.Notes, last.Hints = safeNotes(last.Notes), safeNotes(last.Hints)
	labels := map[string]bool{}
	var failed []string
	if cat, err := catalog.Load(nil, nil); err == nil {
		for _, it := range cat.Items {
			labels[it.Label] = true
		}
		for _, id := range last.Failed {
			if cat.Item(id) != nil {
				failed = append(failed, id)
			}
		}
	}
	last.Failed = failed
	for i := range last.Lines {
		l := &last.Lines[i]
		if !labels[l.Text] {
			l.Text = fmt.Sprintf("Imported step %d", i+1)
		}
		l.Tail = safeTail(l.Tail)
	}
	b, err := json.Marshal(last)
	if err != nil {
		return err
	}
	r, err := tx.Exec("INSERT INTO runs(user,action,start,outcome,summary) VALUES(?,'setup',?,?,?)", user, last.When.UnixMilli(), outcome, b)
	if err != nil {
		return err
	}
	id, err := r.LastInsertId()
	if err != nil {
		return err
	}
	for i, l := range last.Lines {
		tail, err := json.Marshal(l.Tail)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO steps(run_id,ordinal,label,result,tail) VALUES(?,?,?,?,?)", id, i, l.Text, l.Status, tail); err != nil {
			return err
		}
	}
	return nil
}
