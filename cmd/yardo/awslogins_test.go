package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eugenetaranov/yardo/internal/ui"
)

func TestServerLogins(t *testing.T) {
	e, _, _, _ := awsTestEnv(t, twoProfiles+"\n[profile shared]\nsso_start_url = https://old.awsapps.com/start\nsso_region = us-east-1\nsso_account_id = 333333333333\nsso_role_name = AdministratorAccess\n", "")
	home := e.home
	cacheToken(t, home, "acme", "https://acme.awsapps.com/start", testNow.Add(-time.Hour))
	cacheToken(t, home, "https://old.awsapps.com/start", "https://old.awsapps.com/start", testNow.Add(3*time.Hour))
	kube := filepath.Join(home, ".kube", "config", "prod-us-east-1")
	if err := os.MkdirAll(filepath.Dir(kube), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kube, []byte("current-context: p\ncontexts:\n- name: p\n  context: {user: u}\nusers:\n- name: u\n  user:\n    exec:\n      command: aws\n      args: [eks, get-token, --cluster-name, c]\n      env: [{name: AWS_PROFILE, value: dev}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	found := []foundServer{
		{entry: "aws:prod", awsProfile: "prod", registered: true},
		{entry: "aws:shared", awsProfile: "shared", registered: true},
		{entry: "aws:keys", ownKeys: true},
		{entry: "aws:gone", awsProfile: "gone"},
		{entry: "k8s:prod", kubeconfig: "~/.kube/config/prod-us-east-1", kubeContext: "p"},
		{entry: "github"},
	}
	ls := serverLogins(home, found, testNow)
	got := map[string]serverLogin{}
	for _, l := range ls {
		got[l.name] = l
	}
	if len(ls) != 5 {
		t.Errorf("logins %+v", ls)
	}
	if l := got["aws-prod"]; l.out != "aws-sso login acme" || !strings.Contains(l.says, "profile prod (account 111111111111 · ReadOnlyAccess)") || !strings.Contains(l.says, "SSO login acme ran out") {
		t.Errorf("aws-prod %+v", l)
	}
	if l := got["aws-shared"]; l.out != "" || !strings.Contains(l.says, "SSO login https://old.awsapps.com/start until") {
		t.Errorf("aws-shared %+v", l)
	}
	for name, uses := range map[string]string{"aws-prod": "prod", "aws-keys": "own keys", "k8s-prod": "p"} {
		if got[name].uses != uses {
			t.Errorf("%s uses %q, want %q", name, got[name].uses, uses)
		}
	}
	if l := got["aws-keys"]; l.out != "" || len(l.profiles) != 0 || !strings.Contains(l.says, "keys of its own") {
		t.Errorf("aws-keys %+v", l)
	}
	if l := got["aws-gone"]; !strings.Contains(l.says, "isn't in ~/.aws") {
		t.Errorf("aws-gone %+v", l)
	}
	// EKS: its kubeconfig's profile (dev, a role from prod), so prod's login.
	if l := got["k8s-prod"]; l.out != "aws-sso login acme" || strings.Join(l.profiles, ",") != "dev" {
		t.Errorf("k8s-prod %+v", l)
	}

	// On the rows: a registered one whose login ran out says so, and a
	// failure while it has ("Unknown tool") is said as the login.
	rows := []ui.MCPServer{{Name: "aws-prod", State: "failed", Detail: "Unknown tool: aws___run_script"}, {Name: "aws-shared", State: "ok"}, {Name: "github", State: "ok"}}
	withLogins(rows, ls)
	if r := rows[0]; r.Uses != "prod" || r.LoginOut != "aws-sso login acme" || !strings.HasPrefix(r.Detail, "its AWS login ran out: run aws-sso login acme") || !strings.Contains(r.Detail, "Unknown tool") {
		t.Errorf("aws-prod row %+v", r)
	}
	if r := rows[1]; r.LoginOut != "" || r.Login == "" {
		t.Errorf("aws-shared row %+v", r)
	}
	if r := rows[2]; r.Login != "" {
		t.Errorf("github row %+v", r)
	}
}

// sudo yardo mcp aws: a server per profile, named from it, a name taken
// skipped; the profiles offered say what their roles are for.
func TestAWSServers(t *testing.T) {
	if got := awsServerLabel("Example-Prod_ViewOnlyAccess"); got != "example-prod-viewonlyacc" {
		t.Errorf("label %q", got)
	}
	e, s, _, _ := awsTestEnv(t, twoProfiles+"\n[profile admin]\nsso_session = acme\nsso_account_id = 9\nsso_role_name = AdministratorAccess\n", "",
		[]string{"prod  ·  SSO  ·  111111111111 ReadOnlyAccess  (read-only, recommended)", "admin  ·  SSO  ·  9 AdministratorAccess  (admin)"})
	c, _ := e.load()
	ps, err := awsServerPicks(c, nil, true, s)
	if err != nil || len(ps) != 2 || ps[0].Name != "prod" || ps[1].Name != "admin" {
		t.Fatalf("picked %+v %v", ps, err)
	}
	if _, err := awsServerPicks(c, nil, false, s); err == nil {
		t.Error("no names, no terminal: picked")
	}
	if _, err := awsServerPicks(c, []string{"nope"}, false, s); err == nil {
		t.Error("an unknown profile")
	}
	adds, ch, skipped := awsNewServers([]string{"github", "aws:prod"}, append(ps, ps[1]), true)
	if strings.Join(adds, ",") != "aws:admin" || len(skipped) != 2 || ch["aws-admin"].profile != "admin" || ch["aws-admin"].region != "us-east-1" || !ch["aws-admin"].apis {
		t.Errorf("adds %v, skipped %v, choices %+v", adds, skipped, ch)
	}
}
