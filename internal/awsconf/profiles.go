package awsconf

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Kinds of profile: how it gets its credentials.
const (
	KindSSO   = "SSO"
	KindRole  = "role"
	KindKeys  = "keys"
	KindOther = "other" // credential_process, web identity, or nothing
)

// Profile is a profile of the AWS CLI's, from config and credentials.
type Profile struct {
	Name, Kind string
	Region     string // its own, else its source profile's
	Account    string // sso_account_id, or role_arn's
	Role       string // sso_role_name, or role_arn's name
	RoleARN    string
	Source     string // source_profile
	Session    string // sso_session
	StartURL   string // sso_start_url (a legacy SSO profile, or its session's)
	SSORegion  string
	Output     string
	MFASerial  string
	ExternalID string
	InConfig   bool
	InCreds    bool
}

// Login is an SSO login: a [sso-session NAME], or a start URL that legacy
// profiles name themselves (Name empty).
type Login struct {
	Name, StartURL, Region string
	Profiles               []string
}

// ID is how a login is named to the user: its session's name, else its
// start URL.
func (l Login) ID() string {
	if l.Name != "" {
		return l.Name
	}
	return l.StartURL
}

// Config is a home's ~/.aws/config and ~/.aws/credentials.
type Config struct {
	Home          string
	config, creds *file
	dirty         map[*file]bool
}

// Load reads home's ~/.aws; missing files are empty.
func Load(home string) (*Config, error) {
	c := &Config{Home: home, dirty: map[*file]bool{}}
	var err error
	if c.config, err = readFile(filepath.Join(home, ".aws", "config")); err != nil {
		return nil, err
	}
	if c.creds, err = readFile(filepath.Join(home, ".aws", "credentials")); err != nil {
		return nil, err
	}
	return c, nil
}

// configName is a profile's section name in config.
func configName(profile string) string {
	if profile == "default" {
		return "default"
	}
	return "profile " + profile
}

// profileOf is the profile a config section is, "" for another section.
func profileOf(section string) string {
	if section == "default" {
		return "default"
	}
	if p, ok := strings.CutPrefix(section, "profile "); ok {
		return strings.TrimSpace(p)
	}
	return ""
}

var arnRole = regexp.MustCompile(`^arn:aws[a-z-]*:iam::(\d{12}):role/(?:.*/)?([^/]+)$`)

// Profiles are every profile, config's first (in its order), then those
// only in credentials, default first.
func (c *Config) Profiles() []Profile { return c.profiles(false) }

func (c *Config) profiles(disabled bool) []Profile {
	type merged struct {
		keys             map[string]string
		inConfig, inCred bool
	}
	var order []string
	all := map[string]*merged{}
	get := func(n string) *merged {
		if all[n] == nil {
			all[n] = &merged{keys: map[string]string{}}
			order = append(order, n)
		}
		return all[n]
	}
	for _, s := range c.config.sections {
		if s.disabled != disabled {
			continue
		}
		if n := profileOf(s.name); n != "" {
			m := get(n)
			m.inConfig = true
			for k, v := range s.keys() {
				m.keys[k] = v
			}
		}
	}
	for _, s := range c.creds.sections {
		if s.disabled != disabled {
			continue
		}
		m := get(s.name)
		m.inCred = true
		for k, v := range s.keys() {
			m.keys[k] = v
		}
	}
	sessions := map[string]map[string]string{}
	for _, s := range c.config.sections {
		if n, ok := strings.CutPrefix(s.name, "sso-session "); ok && !s.disabled {
			sessions[strings.TrimSpace(n)] = s.keys()
		}
	}
	var out []Profile
	for _, n := range order {
		k := all[n].keys
		p := Profile{Name: n, Region: k["region"], Account: k["sso_account_id"], Role: k["sso_role_name"],
			RoleARN: k["role_arn"], Source: k["source_profile"], Session: k["sso_session"],
			StartURL: k["sso_start_url"], SSORegion: k["sso_region"], Output: k["output"],
			MFASerial: k["mfa_serial"], ExternalID: k["external_id"], InConfig: all[n].inConfig, InCreds: all[n].inCred}
		if s := sessions[p.Session]; s != nil {
			p.StartURL, p.SSORegion = s["sso_start_url"], s["sso_region"]
		}
		switch {
		case k["credential_process"] != "", k["web_identity_token_file"] != "":
			p.Kind = KindOther
		case p.RoleARN != "":
			p.Kind = KindRole
			if m := arnRole.FindStringSubmatch(p.RoleARN); m != nil {
				p.Account, p.Role = m[1], m[2]
			}
		case p.Session != "", p.StartURL != "":
			p.Kind = KindSSO
		case k["aws_access_key_id"] != "":
			p.Kind = KindKeys
		default:
			p.Kind = KindOther
		}
		if p.Region == "" && p.Source != "" {
			if src := all[p.Source]; src != nil {
				p.Region = src.keys["region"]
			}
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b Profile) int {
		switch {
		case a.Name == "default" && b.Name != "default":
			return -1
		case b.Name == "default" && a.Name != "default":
			return 1
		}
		return 0
	})
	return out
}

// Profile is the profile named name.
func (c *Config) Profile(name string) (Profile, bool) {
	for _, p := range c.Profiles() {
		if p.Name == name {
			return p, true
		}
	}
	return Profile{}, false
}

// Has: a profile named name is in either file.
func (c *Config) Has(name string) bool {
	return c.config.find(configName(name)) != nil || c.creds.find(name) != nil
}

// HasSession: an [sso-session name] is in config.
func (c *Config) HasSession(name string) bool { return c.config.find("sso-session "+name) != nil }

// LoginOf is the SSO login profile name signs in with: its own, or (a
// role) its source profile's, followed a few deep.
func (c *Config) LoginOf(name string) (Login, bool) {
	ps := c.Profiles()
	for range 5 {
		i := slices.IndexFunc(ps, func(p Profile) bool { return p.Name == name })
		if i < 0 {
			return Login{}, false
		}
		p := ps[i]
		if p.Kind == KindSSO {
			return c.login(p.Session, p.StartURL), true
		}
		if p.Kind != KindRole || p.Source == "" {
			return Login{}, false
		}
		name = p.Source
	}
	return Login{}, false
}

// login is the login of a session (or a legacy start URL), with the
// profiles that sign in with it.
func (c *Config) login(session, url string) Login {
	for _, l := range c.Logins() {
		if (session != "" && l.Name == session) || (session == "" && l.Name == "" && l.StartURL == url) {
			return l
		}
	}
	return Login{Name: session, StartURL: url}
}

// Logins are the SSO logins: each [sso-session], then each start URL
// legacy profiles name, with the profiles that use them (roles from them
// included).
func (c *Config) Logins() []Login {
	var out []Login
	idx := map[string]int{}
	for _, s := range c.config.sections {
		if n, ok := strings.CutPrefix(s.name, "sso-session "); ok && !s.disabled {
			k := s.keys()
			idx["s:"+n] = len(out)
			out = append(out, Login{Name: strings.TrimSpace(n), StartURL: k["sso_start_url"], Region: k["sso_region"]})
		}
	}
	ps := c.Profiles()
	byName := map[string]Profile{}
	for _, p := range ps {
		byName[p.Name] = p
	}
	for _, p := range ps {
		q := p
		for d := 0; q.Kind == KindRole && q.Source != "" && d < 5; d++ {
			q = byName[q.Source]
		}
		if q.Kind != KindSSO {
			continue
		}
		key := "s:" + q.Session
		if q.Session == "" {
			key = "u:" + q.StartURL
			if _, ok := idx[key]; !ok {
				idx[key] = len(out)
				out = append(out, Login{StartURL: q.StartURL, Region: q.SSORegion})
			}
		}
		if i, ok := idx[key]; ok {
			out[i].Profiles = append(out[i].Profiles, p.Name)
		}
	}
	return out
}

// FindLogin is the login named id: a session's name, a start URL, or a
// profile that signs in with one.
func (c *Config) FindLogin(id string) (Login, bool) {
	for _, l := range c.Logins() {
		if l.Name == id || (l.Name == "" && l.StartURL == id) {
			return l, true
		}
	}
	return c.LoginOf(id)
}

// FreeName is name, or name-2, name-3, … when it's taken.
func (c *Config) FreeName(name string) string {
	if !c.Has(name) {
		return name
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s-%d", name, i); !c.Has(n) {
			return n
		}
	}
}

// ErrExists is a name that's taken.
type ErrExists struct{ Name string }

func (e ErrExists) Error() string {
	return fmt.Sprintf("there's already a profile or SSO login named %s", e.Name)
}

// AddKeys adds a profile with keys: the keys in credentials, the region in
// config.
func (c *Config) AddKeys(name, id, secret, region string) error {
	if c.Has(name) {
		return ErrExists{name}
	}
	c.creds.add(name, [][2]string{{"aws_access_key_id", id}, {"aws_secret_access_key", secret}})
	c.dirty[c.creds] = true
	if region != "" {
		c.config.add(configName(name), [][2]string{{"region", region}})
		c.dirty[c.config] = true
	}
	return nil
}

// AddRole adds a profile that assumes role arn from source.
func (c *Config) AddRole(name, source, arn, mfa, externalID, region string) error {
	if c.Has(name) {
		return ErrExists{name}
	}
	c.config.add(configName(name), [][2]string{{"role_arn", arn}, {"source_profile", source}, {"mfa_serial", mfa}, {"external_id", externalID}, {"region", region}})
	c.dirty[c.config] = true
	return nil
}

// AddSession adds an [sso-session name].
func (c *Config) AddSession(name, startURL, region string) error {
	if c.HasSession(name) {
		return ErrExists{name}
	}
	c.config.add("sso-session "+name, [][2]string{{"sso_start_url", startURL}, {"sso_region", region}, {"sso_registration_scopes", "sso:account:access"}})
	c.dirty[c.config] = true
	return nil
}

// UpgradeLogin moves a legacy login to an [sso-session name]: the
// session is added with l's start URL and region, and every enabled
// profile that signs in with that URL itself points at the session
// instead. The profiles moved are returned. Their tokens are cached by
// session name from then on: a login is due.
func (c *Config) UpgradeLogin(l Login, name string) ([]string, error) {
	if err := c.AddSession(name, l.StartURL, l.Region); err != nil {
		return nil, err
	}
	var moved []string
	for _, p := range c.Profiles() {
		if p.Kind != KindSSO || p.Session != "" || p.StartURL != l.StartURL {
			continue
		}
		s := c.config.find(configName(p.Name))
		if s == nil {
			continue
		}
		s.rekey("sso_start_url", "sso_session", name)
		s.unset("sso_region")
		moved = append(moved, p.Name)
	}
	return moved, nil
}

// AddSSO adds a profile signing in with l, as role in account: through
// its session when it has one, else naming its start URL itself the way
// legacy profiles do, so it shares their login.
func (c *Config) AddSSO(name string, l Login, account, role, region string) error {
	if c.Has(name) {
		return ErrExists{name}
	}
	login := [][2]string{{"sso_session", l.Name}}
	if l.Name == "" {
		login = [][2]string{{"sso_start_url", l.StartURL}, {"sso_region", l.Region}}
	}
	c.config.add(configName(name), append(login, [2]string{"sso_account_id", account}, [2]string{"sso_role_name", role}, [2]string{"region", region}))
	c.dirty[c.config] = true
	return nil
}

// Set sets a profile's key in config ("" deletes it), adding its section
// when it has none there.
func (c *Config) Set(name, key, value string) {
	s := c.config.find(configName(name))
	if s == nil {
		if value == "" {
			return
		}
		s = c.config.add(configName(name), nil)
	}
	if value == "" {
		s.unset(key)
	} else {
		s.set(key, value)
	}
	c.dirty[c.config] = true
}

// Remove deletes a profile from both files.
func (c *Config) Remove(name string) bool {
	a := c.config.remove(configName(name))
	b := c.creds.remove(name)
	if a {
		c.dirty[c.config] = true
	}
	if b {
		c.dirty[c.creds] = true
	}
	return a || b
}

// RemoveSession deletes an [sso-session name].
func (c *Config) RemoveSession(name string) bool {
	if c.config.remove("sso-session " + name) {
		c.dirty[c.config] = true
		return true
	}
	return false
}

// Rename renames a profile in both files, and the profiles whose
// source_profile named it.
func (c *Config) Rename(from, to string) error {
	if !c.Has(from) {
		return fmt.Errorf("no profile %s", from)
	}
	if c.Has(to) {
		return ErrExists{to}
	}
	if s := c.config.find(configName(from)); s != nil {
		s.rename(configName(to))
		c.dirty[c.config] = true
	}
	if s := c.creds.find(from); s != nil {
		s.rename(to)
		c.dirty[c.creds] = true
	}
	for _, f := range []*file{c.config, c.creds} {
		for _, s := range f.sections {
			if s.keys()["source_profile"] == from {
				s.set("source_profile", to)
				c.dirty[f] = true
			}
		}
	}
	return nil
}

// Save writes the files changed; with backup, each is first copied
// beside itself (.bak-<time>). It returns the backups made.
func (c *Config) Save(backup bool) ([]string, error) {
	var baks []string
	now := time.Now()
	for _, f := range []*file{c.config, c.creds} {
		if !c.dirty[f] {
			continue
		}
		if backup {
			p, err := f.backup(now)
			if err != nil {
				return baks, err
			}
			if p != "" {
				baks = append(baks, p)
			}
		}
		if err := f.save(); err != nil {
			return baks, err
		}
		delete(c.dirty, f)
	}
	return baks, nil
}
