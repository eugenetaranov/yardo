package main

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // the CLI's cache naming
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eugenetaranov/yardo/internal/ui"
)

// script answers prompts in order: a string for Choose, Input and
// Password, a []string for ChooseMany, a bool for Confirm. It records the
// titles asked.
type script struct {
	t       *testing.T
	answers []any
	asked   []string
	offered []string // ChooseMany's options, the last asked
}

func (s *script) next(title string) any {
	s.t.Helper()
	s.asked = append(s.asked, title)
	if len(s.answers) == 0 {
		s.t.Fatalf("no answer for %q", title)
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	if a == nil {
		return ui.ErrQuit
	}
	return a
}

func (s *script) str(title string) (string, error) {
	switch a := s.next(title).(type) {
	case error:
		return "", a
	case string:
		return a, nil
	}
	s.t.Fatalf("%q: want a string answer", title)
	return "", nil
}

func (s *script) Choose(t string, _ []string, _ string) (string, error) { return s.str(t) }
func (s *script) Input(t, _, _ string) (string, error)                  { return s.str(t) }
func (s *script) Password(t, _ string) (string, error)                  { return s.str(t) }
func (s *script) ChooseMany(t string, opts, _ []string) ([]string, error) {
	s.offered = opts
	switch a := s.next(t).(type) {
	case error:
		return nil, a
	case []string:
		return a, nil
	}
	s.t.Fatalf("%q: want []string", t)
	return nil, nil
}
func (s *script) Confirm(t, _ string, _ bool) (bool, error) {
	switch a := s.next(t).(type) {
	case error:
		return false, a
	case bool:
		return a, nil
	}
	s.t.Fatalf("%q: want bool", t)
	return false, nil
}

// fakeAWS answers the AWS CLI by its first two words.
type fakeAWS struct {
	replies map[string]string // "sts get-caller-identity" → JSON
	errs    map[string]error
	ran     [][]string
	tty     func(args []string) error
}

func (f *fakeAWS) run(_ context.Context, args ...string) ([]byte, error) {
	f.ran = append(f.ran, args)
	k := strings.Join(args[:2], " ")
	if a := strings.Index(strings.Join(args, " "), "--account-id "); a >= 0 {
		k += " " + strings.Fields(strings.Join(args, " ")[a:])[1]
	}
	if err := f.errs[k]; err != nil {
		return nil, err
	}
	if r, ok := f.replies[k]; ok {
		return []byte(r), nil
	}
	return nil, fmt.Errorf("no reply for %s", k)
}

var testNow = time.Date(2026, 11, 30, 18, 0, 0, 0, time.UTC)

func awsTestEnv(t *testing.T, config, creds string, answers ...any) (*awsEnv, *script, *fakeAWS, *bytes.Buffer) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
	if err := os.MkdirAll(filepath.Join(home, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	for f, b := range map[string]string{"config": config, "credentials": creds} {
		if b != "" {
			if err := os.WriteFile(filepath.Join(home, ".aws", f), []byte(b), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	s := &script{t: t, answers: answers}
	f := &fakeAWS{replies: map[string]string{}, errs: map[string]error{}}
	var out bytes.Buffer
	e := &awsEnv{home: home, out: &out, tty: true, ask: s, aws: f.run, now: func() time.Time { return testNow },
		awsTTY: func(_ context.Context, args ...string) error {
			f.ran = append(f.ran, args)
			if f.tty != nil {
				return f.tty(args)
			}
			return nil
		},
		list: func(string, string, []string, []ui.Action) (string, int, error) { return "", -1, nil }}
	return e, s, f, &out
}

func readAWS(t *testing.T, e *awsEnv, f string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.home, ".aws", f))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// cacheToken writes a login's token as the CLI does.
func cacheToken(t *testing.T, home, key, startURL string, expires time.Time) {
	t.Helper()
	dir := filepath.Join(home, ".aws", "sso", "cache")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	h := sha1.Sum([]byte(key)) //nolint:gosec
	b := fmt.Sprintf(`{"startUrl": %q, "region": "us-east-1", "accessToken": "tok", "expiresAt": %q}`, startURL, expires.UTC().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(dir, hex.EncodeToString(h[:])+".json"), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
}

const twoProfiles = "[profile prod]\nregion = us-east-1\nsso_session = acme\nsso_account_id = 111111111111\nsso_role_name = ReadOnlyAccess\n\n[sso-session acme]\nsso_start_url = https://acme.awsapps.com/start\nsso_region = us-east-1\n\n[profile dev]\nrole_arn = arn:aws:iam::222222222222:role/Dev\nsource_profile = prod\n"

func TestAWSMissingWithoutTerminal(t *testing.T) {
	e, _, _, _ := awsTestEnv(t, twoProfiles, "")
	e.tty = false
	for _, args := range [][]string{{"profile", "rm"}, {"profile", "use"}, {"profile", "edit", "prod"}, {"profile", "add"}} {
		err := e.run(context.Background(), args, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "needed") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := e.run(context.Background(), []string{"profile", "rm", "prod"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Errorf("rm without asking: %v", err)
	}
	if !strings.Contains(readAWS(t, e, "config"), "[profile prod]") {
		t.Error("changed without asking")
	}
}

func TestAWSProfileUse(t *testing.T) {
	e, s, _, out := awsTestEnv(t, twoProfiles, "", "dev")
	f := filepath.Join(t.TempDir(), "pick")
	if err := e.run(context.Background(), []string{"profile", "use", "--out", f}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "dev\n" || len(s.asked) != 1 {
		t.Errorf("picked %q, asked %v", b, s.asked)
	}
	var stdout bytes.Buffer
	if err := e.run(context.Background(), []string{"profile", "prod"}, &stdout); err != nil || stdout.String() != "prod\n" {
		t.Errorf("aws-profile prod: %q %v", stdout.String(), err)
	}
	// prod's login never logged in here: said.
	if !strings.Contains(out.String(), "prod's SSO login not logged in: aws-sso login acme") {
		t.Errorf("said %q", out.String())
	}
	if err := e.run(context.Background(), []string{"profile", "nope"}, &stdout); err == nil || !strings.Contains(err.Error(), "no AWS profile nope") {
		t.Errorf("nope: %v", err)
	}
}

func TestAWSAddKeys(t *testing.T) {
	e, _, f, out := awsTestEnv(t, twoProfiles, "",
		addKeys, "prod", "ci", "AKIA1", "secret", "eu-west-1")
	f.replies["sts get-caller-identity"] = `{"Account": "333333333333", "Arn": "arn:aws:iam::333333333333:user/ci"}`
	f.replies["iam list-account-aliases"] = `{"AccountAliases": ["acme-ci"]}`
	if err := e.run(context.Background(), []string{"profile", "add"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := readAWS(t, e, "credentials"); got != "[ci]\naws_access_key_id = AKIA1\naws_secret_access_key = secret\n" {
		t.Errorf("credentials:\n%s", got)
	}
	if !strings.HasSuffix(readAWS(t, e, "config"), "\n[profile ci]\nregion = eu-west-1\n") {
		t.Errorf("config:\n%s", readAWS(t, e, "config"))
	}
	if !strings.Contains(out.String(), "ci: account 333333333333 (acme-ci)") || strings.Contains(out.String(), "admin") {
		t.Errorf("said %q", out.String())
	}
}

func TestAWSAddRole(t *testing.T) {
	e, _, f, out := awsTestEnv(t, twoProfiles, "",
		"audit", "prod", "not-an-arn", "arn:aws:iam::444444444444:role/OrganizationAccountAccessRole", "", "ext-1", "us-east-1")
	f.replies["sts get-caller-identity"] = `{"Account": "444444444444", "Arn": "arn:aws:sts::444444444444:assumed-role/AdministratorAccess/x"}`
	f.errs["iam list-account-aliases"] = errors.New("denied")
	if err := e.profileAdd(context.Background(), "role", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(readAWS(t, e, "config"), "\n[profile audit]\nrole_arn = arn:aws:iam::444444444444:role/OrganizationAccountAccessRole\nsource_profile = prod\nexternal_id = ext-1\n") {
		t.Errorf("config:\n%s", readAWS(t, e, "config"))
	}
	if !strings.Contains(out.String(), "An admin role") {
		t.Errorf("no admin warning: %q", out.String())
	}
}

func TestAWSEditAndRemove(t *testing.T) {
	e, _, _, out := awsTestEnv(t, twoProfiles, "", true, true)
	kube := filepath.Join(e.home, ".kube", "config", "prod-us-east-1")
	if err := os.MkdirAll(filepath.Dir(kube), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kube, []byte("current-context: p\ncontexts:\n- name: p\n  context: {user: u}\nusers:\n- name: u\n  user:\n    exec:\n      command: aws\n      args: [eks, get-token, --cluster-name, c, --profile, prod]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := e.run(context.Background(), []string{"profile", "edit", "prod", "name", "acme-prod"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	cfg := readAWS(t, e, "config")
	if !strings.Contains(cfg, "[profile acme-prod]") || !strings.Contains(cfg, "source_profile = acme-prod") {
		t.Errorf("renamed:\n%s", cfg)
	}
	if !strings.Contains(out.String(), "kubeconfig ~/.kube/config/prod-us-east-1 (p)") || !strings.Contains(out.String(), "config.bak-") {
		t.Errorf("said %q", out.String())
	}
	// Deleting the last profile of acme offers the login too (yes, yes).
	if err := e.run(context.Background(), []string{"profile", "rm", "dev", "--yes"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := e.run(context.Background(), []string{"profile", "rm", "acme-prod"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if cfg := readAWS(t, e, "config"); strings.TrimSpace(cfg) != "" {
		t.Errorf("left:\n%s", cfg)
	}
	baks, _ := filepath.Glob(filepath.Join(e.home, ".aws", "config.bak-*"))
	if len(baks) == 0 {
		t.Error("no backups")
	}
}

func TestAWSRemoveCancelled(t *testing.T) {
	e, _, _, _ := awsTestEnv(t, twoProfiles, "", nil)
	if err := e.run(context.Background(), []string{"profile", "rm", "dev"}, &bytes.Buffer{}); !errors.Is(err, errAWSCancelled) {
		t.Errorf("err %v", err)
	}
	if !strings.Contains(readAWS(t, e, "config"), "[profile dev]") {
		t.Error("deleted after esc")
	}
}

func TestAWSNameTaken(t *testing.T) {
	e, s, _, _ := awsTestEnv(t, twoProfiles, "", "prod", "prod-2")
	c, _ := e.load()
	got, err := e.newName(c, "", "", nil)
	if err != nil || got != "prod-2" || len(s.asked) != 2 {
		t.Errorf("name %q %v, asked %v", got, err, s.asked)
	}
}

func TestSSOProfileName(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"Example Prod", "ViewOnlyAccess"}: "example-prod-ViewOnlyAccess",
		{"acme (shared)", "AWS Admin/x"}:   "acme-shared-AWS-Admin-x",
		{"", "ReadOnlyAccess"}:             "ReadOnlyAccess",
		{"Ops_Main  Account", "PowerUser"}: "ops_main-account-PowerUser",
	} {
		if got := ssoProfileName(in[0], in[1]); got != want {
			t.Errorf("%v: %q, want %q", in, got, want)
		}
	}
	if got := sessionName("https://example.awsapps.com/start#/"); got != "example" {
		t.Errorf("session name %q", got)
	}
}

// Adding SSO next to an existing key profile: a new login, logged in,
// two accounts' roles picked, names as offered (one changed).
func TestAWSAddSSO(t *testing.T) {
	e, s, f, out := awsTestEnv(t, "[default]\nregion = eu-west-1\n", "[default]\naws_access_key_id = AKIA\naws_secret_access_key = s\n",
		addSSO, "https://example.awsapps.com/start", "us-east-1", "example",
		[]string{"Example Dev (222222222222) · AdministratorAccess  admin", "Example Prod (111111111111) · ViewOnlyAccess  read-only"},
		"eu-west-1", "dev-admin", "example-prod-ViewOnlyAccess")
	f.tty = func(args []string) error {
		cacheToken(t, e.home, "example", "https://example.awsapps.com/start", testNow.Add(8*time.Hour))
		return nil
	}
	f.replies["sso list-accounts"] = `{"accountList": [{"accountId": "111111111111", "accountName": "Example Prod"}, {"accountId": "222222222222", "accountName": "Example Dev"}]}`
	f.replies["sso list-account-roles 111111111111"] = `{"roleList": [{"roleName": "ViewOnlyAccess"}, {"roleName": "AdministratorAccess"}]}`
	f.replies["sso list-account-roles 222222222222"] = `{"roleList": [{"roleName": "AdministratorAccess"}]}`
	if err := e.run(context.Background(), []string{"profile", "add"}, &bytes.Buffer{}); err != nil {
		t.Fatalf("%v\n%s\nasked %v", err, out, s.asked)
	}
	want := `[default]
region = eu-west-1

[sso-session example]
sso_start_url = https://example.awsapps.com/start
sso_region = us-east-1
sso_registration_scopes = sso:account:access

[profile dev-admin]
sso_session = example
sso_account_id = 222222222222
sso_role_name = AdministratorAccess
region = eu-west-1

[profile example-prod-ViewOnlyAccess]
sso_session = example
sso_account_id = 111111111111
sso_role_name = ViewOnlyAccess
region = eu-west-1
`
	if got := readAWS(t, e, "config"); got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}
	if got := readAWS(t, e, "credentials"); !strings.Contains(got, "AKIA") {
		t.Errorf("credentials changed:\n%s", got)
	}
	login := strings.Join(f.ran[0], " ")
	if login != "sso login --use-device-code --sso-session example" {
		t.Errorf("login %q", login)
	}
	if !strings.Contains(out.String(), addonCLI()+" mcp aws dev-admin example-prod-ViewOnlyAccess") {
		t.Errorf("said %q", out.String())
	}
}

// Adding SSO profiles where the ones there sign in the legacy way (the
// start URL in each profile, no [sso-session]): that login is offered,
// and the new profile is written the same way, sharing it, with no
// start URL asked for and no login run (its token is still good).
func TestAWSAddSSOLegacyLogin(t *testing.T) {
	legacy := "[profile prod]\nsso_start_url = https://acme.awsapps.com/start\nsso_region = us-east-1\nsso_account_id = 111111111111\nsso_role_name = Admin\nregion = eu-west-1\n"
	e, s, f, out := awsTestEnv(t, legacy, "",
		addSSO, "https://acme.awsapps.com/start", false,
		[]string{"Acme Dev (222222222222) · ReadOnlyAccess  read-only"},
		"eu-west-1", "acme-dev-ReadOnlyAccess")
	cacheToken(t, e.home, "https://acme.awsapps.com/start", "https://acme.awsapps.com/start", testNow.Add(8*time.Hour))
	f.replies["sso list-accounts"] = `{"accountList": [{"accountId": "111111111111", "accountName": "Acme Prod"}, {"accountId": "222222222222", "accountName": "Acme Dev"}]}`
	f.replies["sso list-account-roles 111111111111"] = `{"roleList": [{"roleName": "Admin"}]}`
	f.replies["sso list-account-roles 222222222222"] = `{"roleList": [{"roleName": "ReadOnlyAccess"}]}`
	if err := e.run(context.Background(), []string{"profile", "add"}, &bytes.Buffer{}); err != nil {
		t.Fatalf("%v\n%s\nasked %v", err, out, s.asked)
	}
	// prod is there already: its row says so.
	if !slices.Contains(s.offered, "Acme Prod (111111111111) · Admin  admin  ✓ prod") {
		t.Errorf("offered %q", s.offered)
	}
	want := legacy + `
[profile acme-dev-ReadOnlyAccess]
sso_start_url = https://acme.awsapps.com/start
sso_region = us-east-1
sso_account_id = 222222222222
sso_role_name = ReadOnlyAccess
region = eu-west-1
`
	if got := readAWS(t, e, "config"); got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}
	for _, args := range f.ran {
		if len(args) > 1 && args[0] == "sso" && args[1] == "login" {
			t.Errorf("ran %v, wanted no login", args)
		}
	}
	if !strings.Contains(strings.Join(s.asked, "\n"), "Which SSO login") {
		t.Errorf("asked %v, wanted the login picker", s.asked)
	}
}

// Taking the offer: the legacy profiles move to an [sso-session], a
// login runs against it (its token is cached under the session's name,
// not the start URL), and the new profile uses the session too.
func TestAWSAddSSOUpgradeLegacy(t *testing.T) {
	legacy := "[profile prod]\nsso_start_url = https://acme.awsapps.com/start\nsso_region = us-east-1\nsso_account_id = 111111111111\nsso_role_name = Admin\nregion = eu-west-1\n\n[profile keys]\nregion = eu-west-1\n"
	e, s, f, out := awsTestEnv(t, legacy, "[keys]\naws_access_key_id = AKIA\naws_secret_access_key = s\n",
		addSSO, "https://acme.awsapps.com/start", true, "acme",
		[]string{"Acme Dev (222222222222) · ReadOnlyAccess  read-only"},
		"eu-west-1", "acme-dev-ReadOnlyAccess")
	cacheToken(t, e.home, "https://acme.awsapps.com/start", "https://acme.awsapps.com/start", testNow.Add(8*time.Hour))
	f.tty = func(args []string) error {
		cacheToken(t, e.home, "acme", "https://acme.awsapps.com/start", testNow.Add(8*time.Hour))
		return nil
	}
	f.replies["sso list-accounts"] = `{"accountList": [{"accountId": "222222222222", "accountName": "Acme Dev"}]}`
	f.replies["sso list-account-roles 222222222222"] = `{"roleList": [{"roleName": "ReadOnlyAccess"}]}`
	if err := e.run(context.Background(), []string{"profile", "add"}, &bytes.Buffer{}); err != nil {
		t.Fatalf("%v\n%s\nasked %v", err, out, s.asked)
	}
	want := `[profile prod]
sso_session = acme
sso_account_id = 111111111111
sso_role_name = Admin
region = eu-west-1

[profile keys]
region = eu-west-1

[sso-session acme]
sso_start_url = https://acme.awsapps.com/start
sso_region = us-east-1
sso_registration_scopes = sso:account:access

[profile acme-dev-ReadOnlyAccess]
sso_session = acme
sso_account_id = 222222222222
sso_role_name = ReadOnlyAccess
region = eu-west-1
`
	if got := readAWS(t, e, "config"); got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}
	if len(f.ran) == 0 || strings.Join(f.ran[0], " ") != "sso login --use-device-code --sso-session acme" {
		t.Errorf("ran %v, wanted a login to the session", f.ran)
	}
	if !strings.Contains(out.String(), "Moved prod to sso-session acme") {
		t.Errorf("said %q", out.String())
	}
}

func TestAWSSSOLoginLegacy(t *testing.T) {
	legacy := "[default]\nsso_start_url = https://acme.awsapps.com/start\nsso_region = us-east-1\nsso_account_id = 1\nsso_role_name = Admin\n\n[profile shared]\nsso_start_url = https://acme.awsapps.com/start\nsso_region = us-east-1\nsso_account_id = 2\nsso_role_name = Admin\n"
	e, _, f, _ := awsTestEnv(t, legacy, "")
	if err := e.run(context.Background(), []string{"sso", "login"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.ran[0], " "); got != "sso login --use-device-code --profile default" {
		t.Errorf("login %q", got)
	}
	if err := e.run(context.Background(), []string{"sso", "login", "nope"}, &bytes.Buffer{}); err == nil {
		t.Error("logged in to nope")
	}
}

func TestAWSSSOStatusAndWarn(t *testing.T) {
	cfg := twoProfiles + "\n[sso-session corp]\nsso_start_url = https://corp.awsapps.com/start\nsso_region = eu-west-1\n\n[profile corp-ro]\nsso_session = corp\nsso_account_id = 3\nsso_role_name = ReadOnly\n\n[profile legacy]\nsso_start_url = https://old.awsapps.com/start\nsso_region = us-east-1\nsso_account_id = 4\nsso_role_name = R\n"
	e, _, _, _ := awsTestEnv(t, cfg, "")
	cacheToken(t, e.home, "acme", "https://acme.awsapps.com/start", testNow.Add(40*time.Minute))
	cacheToken(t, e.home, "https://old.awsapps.com/start", "https://old.awsapps.com/start", testNow.Add(-time.Hour))
	var st bytes.Buffer
	if err := e.run(context.Background(), []string{"sso", "status"}, &st); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"acme\n  logged in until", "(40m left)\n  profiles: prod, dev", "corp\n  not logged in: aws-sso login corp", "https://old.awsapps.com/start (in each profile)\n  ran out"} {
		if !strings.Contains(st.String(), want) {
			t.Errorf("status has no %q:\n%s", want, st.String())
		}
	}
	var w bytes.Buffer
	if err := e.run(context.Background(), []string{"sso", "warn"}, &w); err != nil {
		t.Fatal(err)
	}
	if got := w.String(); got != "AWS SSO: acme runs out in 40m, https://old.awsapps.com/start ran out: aws-sso login\n" {
		t.Errorf("warn %q", got)
	}
	for profile, want := range map[string]string{"dev": "sso 40m", "legacy": "sso ran out", "corp-ro": "", "": ""} {
		var p bytes.Buffer
		if err := e.run(context.Background(), []string{"sso", "warn", "--prompt", "--profile", profile}, &p); err != nil || p.String() != want {
			t.Errorf("prompt %s: %q %v", profile, p.String(), err)
		}
	}
	// Nothing near its end: nothing said.
	e.now = func() time.Time { return testNow.Add(-2 * time.Hour) }
	cacheToken(t, e.home, "https://old.awsapps.com/start", "https://old.awsapps.com/start", testNow.Add(time.Hour))
	w.Reset()
	if err := e.run(context.Background(), []string{"sso", "warn"}, &w); err != nil || w.Len() != 0 {
		t.Errorf("warn %q %v", w.String(), err)
	}
	// A session's token past its hour, with a refresh token: the CLI
	// renews it, so it's logged in and nothing is said.
	e.now = func() time.Time { return testNow }
	h := sha1.Sum([]byte("acme")) //nolint:gosec
	tok := fmt.Sprintf(`{"startUrl": "https://acme.awsapps.com/start", "accessToken": "tok", "refreshToken": "r", "expiresAt": %q}`, testNow.Add(-3*time.Hour).UTC().Format(time.RFC3339))
	if err := os.WriteFile(filepath.Join(e.home, ".aws", "sso", "cache", hex.EncodeToString(h[:])+".json"), []byte(tok), 0o600); err != nil {
		t.Fatal(err)
	}
	st.Reset()
	w.Reset()
	if err := e.run(context.Background(), []string{"sso", "status"}, &st); err != nil || !strings.Contains(st.String(), "acme\n  logged in, renews itself") {
		t.Errorf("status %v:\n%s", err, st.String())
	}
	if err := e.run(context.Background(), []string{"sso", "warn"}, &w); err != nil || strings.Contains(w.String(), "acme") {
		t.Errorf("warn %q %v", w.String(), err)
	}
	var p bytes.Buffer
	if err := e.run(context.Background(), []string{"sso", "warn", "--prompt", "--profile", "dev"}, &p); err != nil || p.Len() != 0 {
		t.Errorf("prompt %q %v", p.String(), err)
	}
}

// whoami with a run-out login offers it, then signs in.
func TestAWSWhoamiLogsIn(t *testing.T) {
	e, _, f, out := awsTestEnv(t, twoProfiles, "", true)
	calls := 0
	f.errs["sts get-caller-identity"] = errors.New("The SSO session associated with this profile has expired")
	f.tty = func([]string) error {
		delete(f.errs, "sts get-caller-identity")
		cacheToken(t, e.home, "acme", "https://acme.awsapps.com/start", testNow.Add(time.Hour))
		calls++
		return nil
	}
	f.replies["sts get-caller-identity"] = `{"Account": "111111111111", "Arn": "arn:aws:sts::111111111111:assumed-role/AWSReservedSSO_ReadOnlyAccess_x/me"}`
	f.errs["iam list-account-aliases"] = errors.New("denied")
	var w bytes.Buffer
	if err := e.run(context.Background(), []string{"whoami", "dev"}, &w); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if calls != 1 || !strings.Contains(w.String(), "dev: account 111111111111\n") || strings.Contains(w.String(), "admin") {
		t.Errorf("logins %d, said %q", calls, w.String())
	}
}

func TestAWSManagerEmpty(t *testing.T) {
	e, _, _, _ := awsTestEnv(t, "", "")
	opened := false
	e.list = func(_, note string, rows []string, actions []ui.Action) (string, int, error) {
		opened = true
		if len(rows) != 0 || !strings.Contains(note, "n adds") || actions[0].Label == "switch" {
			t.Fatalf("%s %v %v", note, rows, actions)
		}
		return "", -1, nil
	}
	if err := e.run(context.Background(), nil, &bytes.Buffer{}); err != nil || !opened {
		t.Fatalf("opened=%v err=%v", opened, err)
	}
}
