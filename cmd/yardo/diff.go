package main

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/plan"
	"github.com/eugenetaranov/yardo/internal/run"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/store"
)

type toolVersion struct{ provider, name, value string }
type observation struct {
	id, state string
	tools     []toolVersion
}

func (v *observation) add(provider string, names []string) {
	for _, name := range names {
		if provider == "mise" {
			name = steps.MiseName(name)
		}
		if strings.Contains(name, "{{") {
			continue
		}
		t := toolVersion{provider, name, ""}
		if !slices.Contains(v.tools, t) {
			v.tools = append(v.tools, t)
		}
	}
}

func observe(ctx context.Context, env *steps.Env, items []*catalog.Item, extra []string) []observation {
	var current []observation
	for _, check := range run.Verify(ctx, env, items) {
		v := observation{id: check.Item.ID, state: check.State}
		if check.Inconclusive || v.state == "unchecked" {
			v.state = "inconclusive"
		}
		for _, s := range check.Item.Steps {
			switch s.Type {
			case "mise":
				v.add("mise", s.Tools)
			case "apt":
				v.add("apt", s.Packages)
			case "brew":
				v.add("formula", s.Formulae)
				v.add("cask", s.Casks)
			}
		}
		current = append(current, v)
	}
	for _, tool := range extra {
		v := observation{id: "mise:" + steps.MiseName(tool), state: "ok"}
		v.add("mise", []string{tool})
		current = append(current, v)
	}
	probes := map[string]map[string]string{}
	for i := range current {
		v := &current[i]
		for n := range v.tools {
			t := &v.tools[n]
			have, ok := probes[t.provider]
			if !ok {
				have = installedVersions(ctx, env, t.provider)
				probes[t.provider] = have
			}
			if have == nil {
				v.state = "inconclusive"
				continue
			}
			name := t.name
			if t.provider == "formula" || t.provider == "cask" {
				name = name[strings.LastIndex(name, "/")+1:]
			}
			t.value = have[name]
			if t.value == "" && strings.HasPrefix(v.id, "mise:") {
				v.state = "missing"
			}
		}
	}
	return current
}

// A failed inventory is unknown, distinct from a successful empty list.
func installedVersions(ctx context.Context, env *steps.Env, provider string) map[string]string {
	if provider == "mise" {
		return steps.InstalledMise(ctx, env)
	}
	cmd := steps.Cmd{Name: "brew", Args: []string{"list", "--" + provider, "--versions"}, Env: steps.BrewEnv, AsUser: true}
	if provider == "apt" {
		cmd = steps.Cmd{Name: "dpkg-query", Args: []string{"-W", "-f=${Package} ${Version} ${db:Status-Status}\n"}}
	}
	b, err := env.Exec.Run(ctx, cmd)
	if err != nil {
		return nil
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if provider == "apt" && (len(f) != 3 || f[2] != "installed") {
			continue
		}
		out[f[0]] = f[1]
	}
	return out
}

func (o *options) capture(ctx context.Context, env *steps.Env, items []*catalog.Item, extra, ids []string, runID int64) error {
	var passed []*catalog.Item
	for _, it := range items {
		if slices.Contains(ids, it.ID) {
			passed = append(passed, it)
		}
	}
	var tools []string
	for _, tool := range extra {
		if slices.Contains(ids, "mise:"+steps.MiseName(tool)) {
			tools = append(tools, tool)
		}
	}
	live := observe(ctx, env, passed, tools)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return saveBaselines(o.db, env.User, live, &runID, time.Now())
}

var versionText = regexp.MustCompile(`^[A-Za-z0-9.+~:_,-]{1,128}$`)

func saveBaselines(db *store.Store, user string, live []observation, runID *int64, now time.Time) error {
	return db.Update(func(tx *sql.Tx) error {
		for _, v := range live {
			if v.state != "ok" {
				continue
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO applied VALUES(?,?,?,?,?)", user, v.id, now.UTC().Format(time.RFC3339), version, runID); err != nil {
				return err
			}
			for _, t := range v.tools {
				if !versionText.MatchString(t.value) {
					continue
				}
				if _, err := tx.Exec("INSERT INTO versions VALUES(?,?,?,?,?)", user, v.id, t.provider, t.name, t.value); err != nil {
					return err
				}
				if runID != nil {
					if _, err := tx.Exec("INSERT OR REPLACE INTO observations VALUES(?,?,?,?,?)", *runID, v.id, t.provider, t.name, t.value); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

func clearBaseline(db *store.Store, user, id string) error {
	_, err := db.Exec("DELETE FROM applied WHERE user=? AND item=?", user, id)
	return err
}

func (o *options) compare(ctx context.Context, cat *catalog.Catalog, a *answers.Answers) ([]string, error) {
	items, err := plan.Resolve(cat, a.Picks, len(a.MiseExtra) > 0)
	if err != nil {
		return nil, err
	}
	env, err := o.env(a, nil, nil)
	if err != nil {
		return nil, err
	}
	// Match status: dependencies used only to implement another item
	// don't have a user-facing row.
	items = slices.DeleteFunc(items, func(it *catalog.Item) bool { return it.Hidden() })
	live := observe(ctx, env, items, a.MiseExtra)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return differences(o.db, a.User, live)
}

func differences(db *store.Store, user string, live []observation) ([]string, error) {
	applied, err := loadApplied(db, user)
	if err != nil {
		return nil, err
	}
	old := map[[3]string]string{}
	rows, err := db.Query("SELECT item,provider,tool,version FROM versions WHERE user=?", user)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k [3]string
		var v string
		if err := rows.Scan(&k[0], &k[1], &k[2], &v); err != nil {
			return nil, err
		}
		old[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var lines []string
	for _, v := range live {
		if v.state != "ok" {
			lines = append(lines, v.id+": "+v.state)
		}
		if applied[v.id] == "" {
			lines = append(lines, v.id+": no baseline")
			continue
		}
		if v.state == "inconclusive" {
			continue
		}
		for _, t := range v.tools {
			prev := old[[3]string{v.id, t.provider, t.name}]
			prefix := fmt.Sprintf("%s · %s %s: ", v.id, t.provider, t.name)
			switch {
			case prev == "" || !versionText.MatchString(t.value):
				lines = append(lines, prefix+"version unknown")
			case prev != t.value:
				lines = append(lines, prefix+prev+" → "+t.value)
			}
		}
	}
	if len(lines) == 0 {
		lines = []string{"No changes detected."}
	}
	return lines, nil
}
