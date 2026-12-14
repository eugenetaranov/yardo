package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/steps"
)

type cleanupExec struct{ fakeExec }

func (x *cleanupExec) Run(ctx context.Context, c steps.Cmd) ([]byte, error) {
	_, _ = x.fakeExec.Run(ctx, c)
	if c.Name == "docker" {
		return nil, errors.New("offline")
	}
	return nil, nil
}

func TestForget(t *testing.T) {
	st := answers.Store{State: t.TempDir(), IsSystem: func(string) bool { return false }}
	for _, u := range []string{"ada", "bob"} {
		if err := st.Save(&answers.Answers{User: u}); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { _ = st.DB.Close() }()
	l := answers.Ledger{DB: st.DB}
	for _, c := range []answers.Created{{Kind: "gh_login"}, {Kind: "registry", Value: "ghcr.io"}, {Kind: "gh_key", Value: "123\tada\tauth"}} {
		if err := l.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	x := &cleanupExec{}
	o := options{exec: x, yes: true}
	var out bytes.Buffer
	if err := o.forget(&st, nil, &out); err == nil || len(x.cmds) > 0 {
		t.Fatal("implicit owner")
	}
	o.user, o.yes = "ada", false
	if err := o.forget(&st, strings.NewReader("no\n"), &out); err != nil || len(x.cmds) > 0 {
		t.Fatal(err)
	}
	if err := o.forget(&st, strings.NewReader("yes\n"), &out); err == nil {
		t.Fatal("ignored failure")
	}
	if len(x.cmds) != 3 || !strings.Contains(x.cmds[0], "user/keys/123") || !strings.Contains(x.cmds[2], "auth logout") {
		t.Fatal(x.cmds)
	}
	if got, err := l.Read(); err != nil || len(got) != 1 || got[0].Kind != "registry" {
		t.Fatal(got, err)
	}
}

func TestClearCredential(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	for _, tc := range []struct{ kind, before, after string }{
		{"block", "mine\n# >>> yardo npmrc\nsecret\n# <<< yardo npmrc\n", "mine\n"},
		{"file", "OPENAI_API_KEY=secret\n", "OPENAI_API_KEY=\n"},
	} {
		path := filepath.Join(dir, tc.kind)
		if err := os.WriteFile(path, []byte(tc.before), 0600); err != nil {
			t.Fatal(err)
		}
		c := cleanup{Created: answers.Created{Kind: tc.kind, Value: path}}
		if err := c.clear(dir, &out); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != tc.after {
			t.Fatal(string(b), err)
		}
	}
	if !strings.Contains(out.String(), "platform.openai.com") || strings.Contains(out.String(), "secret") {
		t.Fatal(out.String())
	}
}
