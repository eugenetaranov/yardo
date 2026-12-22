package awsconf

import (
	"crypto/sha1" //nolint:gosec // as the CLI names files
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A common legacy shape: SSO profiles (sso_start_url in each), one a role
// from another, and a session-based one beside them.
const sample = `# my accounts
[default]
sso_start_url = https://acme.awsapps.com/start
sso_region = us-east-1
sso_account_id = 111111111111
sso_role_name = AdministratorAccess
region = us-east-1

[profile non-prod]
role_arn = arn:aws:iam::333333333333:role/ops/ReadOnly
source_profile = default
sso_start_url = https://acme.awsapps.com/start

; shared account
[profile shared]
sso_session = corp
sso_account_id = 222222222222
sso_role_name = ReadOnlyAccess
s3 =
  max_concurrent_requests = 4

[sso-session corp]
sso_start_url = https://corp.awsapps.com/start
sso_region = eu-west-1

[profile vault]
credential_process = aws-vault export vault

[services local]
s3 =
  endpoint_url = http://localhost:9000
`

const sampleCreds = "[iam-ro]\naws_access_key_id = AKIA\naws_secret_access_key = s\n\n[default]\n# none\n"

func home(t *testing.T, config, creds string) string {
	t.Helper()
	h := t.TempDir()
	if err := os.MkdirAll(filepath.Join(h, ".aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	for f, b := range map[string]string{"config": config, "credentials": creds} {
		if b == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(h, ".aws", f), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func load(t *testing.T, h string) *Config {
	t.Helper()
	c, err := Load(h)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestProfiles(t *testing.T) {
	c := load(t, home(t, sample, sampleCreds))
	var got []string
	for _, p := range c.Profiles() {
		got = append(got, strings.Join([]string{p.Name, p.Kind, p.Account, p.Role, p.Region}, "|"))
	}
	want := []string{
		"default|SSO|111111111111|AdministratorAccess|us-east-1",
		"non-prod|role|333333333333|ReadOnly|us-east-1",
		"shared|SSO|222222222222|ReadOnlyAccess|",
		"vault|other|||",
		"iam-ro|keys|||",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("profiles:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if p, _ := c.Profile("shared"); p.StartURL != "https://corp.awsapps.com/start" || p.SSORegion != "eu-west-1" {
		t.Errorf("shared's session: %+v", p)
	}
	if ps := load(t, t.TempDir()).Profiles(); len(ps) != 0 {
		t.Errorf("no ~/.aws: %v", ps)
	}
}

func TestLogins(t *testing.T) {
	c := load(t, home(t, sample, ""))
	var got []string
	for _, l := range c.Logins() {
		got = append(got, l.ID()+"="+strings.Join(l.Profiles, ","))
	}
	if want := "corp=shared https://acme.awsapps.com/start=default,non-prod"; strings.Join(got, " ") != want {
		t.Errorf("logins %q, want %q", strings.Join(got, " "), want)
	}
	if l, ok := c.LoginOf("non-prod"); !ok || l.StartURL != "https://acme.awsapps.com/start" || l.Name != "" {
		t.Errorf("non-prod's login: %+v %v", l, ok)
	}
	if _, ok := c.LoginOf("iam-ro"); ok {
		t.Error("keys have a login")
	}
	if l, ok := c.FindLogin("shared"); !ok || l.Name != "corp" {
		t.Errorf("by profile: %+v", l)
	}
}

func TestEditsKeepTheRest(t *testing.T) {
	h := home(t, sample, sampleCreds)
	c := load(t, h)
	if err := c.AddSSO("shared", Login{Name: "corp"}, "1", "r", ""); err == nil {
		t.Error("overwrote shared")
	}
	if got := c.FreeName("shared"); got != "shared-2" {
		t.Errorf("free name %q", got)
	}
	if !c.Remove("vault") {
		t.Fatal("no vault")
	}
	c.Set("shared", "region", "eu-west-2")
	if err := c.Rename("default", "acme-admin"); err != nil {
		t.Fatal(err)
	}
	baks, err := c.Save(true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(h, ".aws", "config")
	want := strings.Replace(sample, "[profile vault]\ncredential_process = aws-vault export vault\n\n", "", 1)
	want = strings.Replace(want, "[default]", "[profile acme-admin]", 1)
	want = strings.Replace(want, "source_profile = default", "source_profile = acme-admin", 1)
	want = strings.Replace(want, "  max_concurrent_requests = 4\n", "  max_concurrent_requests = 4\nregion = eu-west-2\n", 1)
	if got := read(t, cfg); got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}
	if got := read(t, filepath.Join(h, ".aws", "credentials")); got != strings.Replace(sampleCreds, "[default]", "[acme-admin]", 1) {
		t.Errorf("credentials:\n%s", got)
	}
	if len(baks) != 2 || read(t, baks[0]) != sample {
		t.Errorf("backups %v", baks)
	}
	if fi, _ := os.Stat(cfg); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestAdd(t *testing.T) {
	h := t.TempDir()
	c := load(t, h)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(c.AddKeys("ci", "AKIA1", "sec", "eu-west-1"))
	must(c.AddSession("acme", "https://acme.awsapps.com/start", "us-east-1"))
	must(c.AddSSO("prod-ReadOnlyAccess", Login{Name: "acme"}, "111111111111", "ReadOnlyAccess", "us-east-1"))
	must(c.AddRole("audit", "prod-ReadOnlyAccess", "arn:aws:iam::222222222222:role/Audit", "", "ext", ""))
	if err := c.AddSession("acme", "x", "y"); err == nil {
		t.Error("session overwritten")
	}
	baks, err := c.Save(false)
	must(err)
	if len(baks) != 0 {
		t.Errorf("backups on add: %v", baks)
	}
	if got := read(t, filepath.Join(h, ".aws", "config")); got != `[profile ci]
region = eu-west-1

[sso-session acme]
sso_start_url = https://acme.awsapps.com/start
sso_region = us-east-1
sso_registration_scopes = sso:account:access

[profile prod-ReadOnlyAccess]
sso_session = acme
sso_account_id = 111111111111
sso_role_name = ReadOnlyAccess
region = us-east-1

[profile audit]
role_arn = arn:aws:iam::222222222222:role/Audit
source_profile = prod-ReadOnlyAccess
external_id = ext
` {
		t.Errorf("config:\n%s", got)
	}
	if got := read(t, filepath.Join(h, ".aws", "credentials")); got != "[ci]\naws_access_key_id = AKIA1\naws_secret_access_key = sec\n" {
		t.Errorf("credentials:\n%s", got)
	}
	c = load(t, h)
	if l, ok := c.LoginOf("audit"); !ok || l.Name != "acme" {
		t.Errorf("audit's login %+v", l)
	}
}

func TestCache(t *testing.T) {
	h := home(t, sample, "")
	c := load(t, h)
	dir := CacheDir(h)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	name := func(k string) string {
		s := sha1.Sum([]byte(k)) //nolint:gosec
		return filepath.Join(dir, hex.EncodeToString(s[:])+".json")
	}
	// The CLI's own files, as the CLI writes them: a legacy start URL's token, and
	// the client registration beside it.
	files := map[string]string{
		name("https://acme.awsapps.com/start"): `{"startUrl": "https://acme.awsapps.com/start", "region": "us-east-1", "accessToken": "a", "expiresAt": "2026-11-30T20:14:51Z"}`,
		filepath.Join(dir, "734498edff.json"):  `{"clientId": "c", "clientSecret": "s", "expiresAt": "2027-02-17T17:53:23Z"}`,
		// corp's under another name: found by its start URL.
		filepath.Join(dir, "other.json"): `{"startUrl": "https://corp.awsapps.com/start", "accessToken": "b", "refreshToken": "r", "expiresAt": "2026-11-30T21:00:00UTC"}`,
	}
	for p, b := range files {
		if err := os.WriteFile(p, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 30, 20, 30, 0, 0, time.UTC)
	acme, _ := c.LoginOf("default")
	if s := LoginState(h, acme, now); !s.LoggedIn || s.Valid || s.Expires.Format(time.RFC3339) != "2026-11-30T20:14:51Z" {
		t.Errorf("acme: %+v", s)
	}
	corp, _ := c.FindLogin("corp")
	if tok, ok := CachedToken(h, corp); !ok || !tok.Refreshable || tok.AccessToken != "b" || !LoginState(h, corp, now).Valid {
		t.Errorf("corp: %+v %v", tok, ok)
	}
	// Past its token's hour, corp's still logged in: the CLI renews it.
	if s := LoginState(h, corp, now.Add(3*time.Hour)); !s.Valid || !s.Renews {
		t.Errorf("corp later: %+v", s)
	}
	if s := LoginState(h, Login{Name: "none", StartURL: "https://none"}, now); s.LoggedIn {
		t.Errorf("none: %+v", s)
	}
}
