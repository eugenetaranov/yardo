package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/ui"
)

func TestFieldLabel(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"jira", "JIRA_API_TOKEN"}: "API token", {"jira", "JIRA_URL"}: "URL", {"github", "GITHUB_PERSONAL_ACCESS_TOKEN"}: "Personal access token",
		{"aws", "AWS_REGION"}: "Region", {"grafana", "READ_ONLY_MODE"}: "Read only mode", {"jira", "CONFLUENCE_URL"}: "Confluence URL",
	} {
		if got := fieldLabel(in[0], in[1]); got != want {
			t.Errorf("fieldLabel(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

// The shipped Jira spec's fields: the URL checked, the token a secret
// kept when set, the options behind Advanced, the help with them.
func TestMCPFields(t *testing.T) {
	s, err := mcp.Load(context.Background(), []string{"../../internal/assets/mcp-catalog"}, "jira")
	if err != nil {
		t.Fatal(err)
	}
	fs := mcpFields(s, []byte("JIRA_URL=https://acme.atlassian.net\nJIRA_USERNAME=\nJIRA_API_TOKEN=secret\n#READ_ONLY_MODE=true\n"))
	by := map[string]*ui.Field{}
	for _, f := range fs {
		by[f.Key] = f
	}
	u, tok, ro := by["JIRA_URL"], by["JIRA_API_TOKEN"], by["READ_ONLY_MODE"]
	if u == nil || !u.URL || !u.Required || u.Value != "https://acme.atlassian.net" || !strings.Contains(u.Help, "id.atlassian.com") {
		t.Errorf("URL: %+v", u)
	}
	if tok == nil || !tok.Secret || !tok.Kept || tok.Value != "" {
		t.Errorf("token: %+v", tok)
	}
	if ro == nil || !ro.Advanced || ro.Value != "" {
		t.Errorf("read only: %+v", ro)
	}
	// Only what changed is written: the token kept, an option left unset.
	by["JIRA_USERNAME"].Value = "ada@acme.com"
	if got := mcpChanges(fs, []byte("JIRA_URL=https://acme.atlassian.net\nJIRA_API_TOKEN=secret\n")); !reflect.DeepEqual(got, [][2]string{{"JIRA_USERNAME", "ada@acme.com"}}) {
		t.Errorf("changes %v", got)
	}
}

// A required value left empty asks: back to the form, what was typed
// kept, or saved for later.
func TestAskForm(t *testing.T) {
	s := &mcp.Spec{Name: "jira", Description: "Jira", Keys: []string{"JIRA_URL", "JIRA_API_TOKEN"}, Required: []string{"JIRA_URL", "JIRA_API_TOKEN"}, Help: map[string]string{}}
	forms, picks := 0, []string{fillInNow, finishLater}
	var asked []string
	k := &asker{a: &answers.Answers{User: "ada"},
		envRead: func(string) ([]byte, error) { return []byte("JIRA_URL=\nJIRA_API_TOKEN=\n"), nil },
		form: func(_, _ string, fs []*ui.Field) error {
			forms++
			if forms == 1 {
				fs[0].Value = "https://acme.atlassian.net"
			} else if fs[0].Value != "https://acme.atlassian.net" {
				t.Errorf("the URL typed was lost: %+v", fs[0])
			}
			return nil
		},
		choose: func(title string, _ []string, _ string) (string, error) {
			asked = append(asked, title)
			p := picks[0]
			picks = picks[1:]
			return p, nil
		}}
	kv, says, ok, err := k.askForm(context.Background(), s, "jira")
	if err != nil || !ok || forms != 2 || len(asked) != 2 || !strings.Contains(asked[0], "API token still empty") {
		t.Fatalf("forms %d, asked %v, ok %v, err %v", forms, asked, ok, err)
	}
	if !reflect.DeepEqual(kv, [][2]string{{"JIRA_URL", "https://acme.atlassian.net"}}) || !strings.Contains(says, "API token still empty") {
		t.Errorf("kv %v, says %q", kv, says)
	}
	// Esc: nothing written.
	k.form = func(string, string, []*ui.Field) error { return ui.ErrQuit }
	if _, _, _, err := k.askForm(context.Background(), s, "jira"); !errors.Is(err, ui.ErrQuit) {
		t.Errorf("esc: %v", err)
	}
	// No keys: the file instead.
	if _, _, ok, err := k.askForm(context.Background(), &mcp.Spec{}, "x"); ok || err != nil {
		t.Errorf("no keys: %v %v", ok, err)
	}
}

func TestDatabaseCredentialsStayMasked(t *testing.T) {
	for spec, key := range map[string]string{"mysql": "MYSQL_PASS", "postgres": "DATABASE_URI"} {
		s, err := mcp.Load(context.Background(), []string{"../../internal/assets/conf/mcp-catalog"}, spec)
		if err != nil {
			t.Fatal(err)
		}
		env := []byte(key + "=saved\n")
		fields := mcpFields(s, env)
		found := false
		for _, f := range fields {
			if f.Key == key {
				found = f.Secret && f.Kept && f.Value == ""
			}
		}
		if !found || len(mcpChanges(fields, env)) != 0 {
			t.Errorf("%s must stay masked and unchanged", key)
		}
	}
}

func TestMCPFormRetryPreservesCredentials(t *testing.T) {
	spec := &mcp.Spec{Name: "mysql", Keys: []string{"MYSQL_PORT", "MYSQL_PASS"}}
	n := 0
	k := &asker{envRead: func(string) ([]byte, error) { return nil, nil }, form: func(_, intro string, fs []*ui.Field) error {
		n++
		switch n {
		case 1:
			fs[0].Value = "65536"
			fs[1].Value = "private"
		case 2:
			if !strings.Contains(intro, "65535") || strings.Contains(intro, "private") || fs[1].Value != "private" {
				t.Fatal("lost or exposed secret on retry")
			}
			fs[0].Value = "3306"
		default:
			t.Fatal("form failed to recover")
		}
		return nil
	}}
	_, _, ok, err := k.askForm(context.Background(), spec, "mysql")
	if err != nil || !ok || n != 2 {
		t.Fatalf("%d %v %v", n, ok, err)
	}
	for _, f := range []*ui.Field{{URL: true, Value: "https://"}, {Value: "key\nOTHER=value"}} {
		if fieldIssue([]*ui.Field{f}) == "" {
			t.Error("accepted invalid field")
		}
	}
}

func TestAWSManualKeysVisible(t *testing.T) {
	s := &mcp.Spec{Name: "aws", Optional: []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"}}
	for _, f := range mcpFields(s, nil) {
		if f.Advanced || !f.Required || !f.Secret {
			t.Errorf("manual credentials hidden or unmasked: %+v", f)
		}
	}
}
