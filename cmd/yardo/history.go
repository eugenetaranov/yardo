package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/store"
)

func printHistory(w io.Writer, db *store.Store, user, item string) error {
	for page := 0; ; page++ {
		lines, err := historyPage(db, user, item, page)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			if page == 0 {
				fmt.Fprintln(w, "No matching runs.")
			}
			return nil
		}
		fmt.Fprintln(w, strings.Join(lines, "\n"))
	}
}

func historyPage(db *store.Store, user, item string, page int) ([]string, error) {
	rows, err := db.Query(`WITH page AS (
		SELECT * FROM runs WHERE user=? AND (?='' OR EXISTS
		(SELECT 1 FROM items WHERE run_id=runs.id AND item=?))
		ORDER BY start DESC,id DESC LIMIT 20 OFFSET ?)
		SELECT p.id,p.start,p.end,p.action,p.outcome,s.label,s.result,s.duration,s.tail
		FROM page p LEFT JOIN steps s ON p.id=s.run_id
		ORDER BY p.start DESC,p.id DESC,s.ordinal`, user, item, item, page*20)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var prev int64
	var lines []string
	for rows.Next() {
		var id, start int64
		var action, outcome string
		var label, result sql.NullString
		var end, duration sql.NullInt64
		var tail []byte
		if err := rows.Scan(&id, &start, &end, &action, &outcome, &label, &result, &duration, &tail); err != nil {
			return nil, err
		}
		if prev != id {
			elapsed := ""
			if end.Valid {
				elapsed = " · " + (time.Duration(end.Int64-start) * time.Millisecond).String()
			}
			lines = append(lines, fmt.Sprintf("%s · %s · %s%s", time.UnixMilli(start).Format("2006-01-02 15:04:05"), action, outcome, elapsed))
			prev = id
		}
		if label.Valid {
			text := "  " + result.String + " · " + label.String
			if duration.Valid {
				text += " · " + (time.Duration(duration.Int64) * time.Millisecond).String()
			}
			lines = append(lines, text)
			var details []string
			if err := json.Unmarshal(tail, &details); err != nil {
				return nil, err
			}
			for _, line := range details {
				lines = append(lines, "    "+line)
			}
		}
	}
	return lines, rows.Err()
}
