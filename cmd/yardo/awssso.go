package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/awsconf"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// SSO logins: added with aws-profile add, logged in with aws-sso login
// (the AWS CLI's device-code login: a link to open on the laptop), and
// their state read from the CLI's cache, with no network.

func (e *awsEnv) ssoCmd(ctx context.Context, args []string, stdout io.Writer) error {
	pos, f := flags(args, "profile")
	sub := ""
	if len(pos) > 0 {
		sub, pos = pos[0], pos[1:]
	}
	switch sub {
	case "login":
		id := ""
		if len(pos) > 0 {
			id = pos[0]
		}
		return e.ssoLogin(ctx, id)
	case "", "status":
		return e.ssoStatus(stdout)
	case "warn":
		if f["prompt"] != "" {
			return e.ssoPrompt(stdout, f["profile"])
		}
		return e.ssoWarn(stdout)
	}
	return fmt.Errorf("sso: login, status or warn, not %q", sub)
}

// ssoLogin logs in to an SSO login: one named (a session, a start URL, or
// a profile that uses one), else the one there is, else one picked.
func (e *awsEnv) ssoLogin(ctx context.Context, id string) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	ls := c.Logins()
	if len(ls) == 0 {
		return errors.New("no SSO logins in ~/.aws/config: aws-profile add sso makes one")
	}
	var l awsconf.Login
	switch {
	case id != "":
		var ok bool
		if l, ok = c.FindLogin(id); !ok {
			return fmt.Errorf("no SSO login %s (aws-sso status lists them)", id)
		}
	case len(ls) == 1:
		l = ls[0]
	default:
		opts := make([]string, len(ls))
		for i, x := range ls {
			opts[i] = x.ID()
		}
		if id, err = e.need("", "an SSO login", "Log in to", opts); err != nil {
			return err
		}
		l = ls[slices.Index(opts, id)]
	}
	return e.login(ctx, c, l)
}

// login runs the CLI's device-code login for l and says until when.
func (e *awsEnv) login(ctx context.Context, c *awsconf.Config, l awsconf.Login) error {
	args := []string{"sso", "login", "--use-device-code"}
	switch {
	case l.Name != "":
		args = append(args, "--sso-session", l.Name)
	case len(l.Profiles) > 0:
		args = append(args, "--profile", l.Profiles[0]) // legacy: a profile names it
	default:
		return fmt.Errorf("no profile signs in with %s", l.ID())
	}
	e.say("Logging in to %s: open the link below in your browser (the code is in it; check it matches).", l.ID())
	if err := e.awsTTY(ctx, args...); err != nil {
		return fmt.Errorf("aws sso login: %w", err)
	}
	switch s := awsconf.LoginState(e.home, l, e.now()); {
	case s.Renews:
		e.say("Logged in to %s (it renews itself).", l.ID())
	case s.Valid:
		e.say("Logged in to %s until %s.", l.ID(), awsWhen(s.Expires, e.now()))
	}
	return nil
}

// ssoStatus lists the SSO logins, their profiles and their state.
func (e *awsEnv) ssoStatus(w io.Writer) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	ls := c.Logins()
	if len(ls) == 0 {
		fmt.Fprintln(w, "No SSO logins in ~/.aws/config: aws-profile add sso makes one.")
		return nil
	}
	now := e.now()
	for _, l := range ls {
		s := awsconf.LoginState(e.home, l, now)
		state := "not logged in: aws-sso login " + l.ID()
		switch {
		case s.Renews:
			state = "logged in, renews itself"
		case s.Valid:
			state = fmt.Sprintf("logged in until %s (%s left)", awsWhen(s.Expires, now), left(s.Expires, now))
		case s.LoggedIn:
			state = fmt.Sprintf("ran out %s: aws-sso login %s", awsWhen(s.Expires, now), l.ID())
		}
		name := l.ID()
		if l.Name == "" {
			name += " (in each profile)"
		}
		fmt.Fprintf(w, "%s\n  %s\n  profiles: %s\n", name, state, strings.Join(l.Profiles, ", "))
	}
	return nil
}

// soon is how near a login's end warnings start.
const soon = time.Hour

// ssoWarn is a new shell's line: logins that run out within the hour or
// have (ones never logged in here say nothing).
func (e *awsEnv) ssoWarn(w io.Writer) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	now := e.now()
	var parts []string
	for _, l := range c.Logins() {
		if len(l.Profiles) == 0 {
			continue
		}
		s := awsconf.LoginState(e.home, l, now)
		switch {
		case !s.LoggedIn, s.Renews:
		case !s.Valid:
			parts = append(parts, l.ID()+" ran out")
		case s.Expires.Sub(now) <= soon:
			parts = append(parts, l.ID()+" runs out in "+left(s.Expires, now))
		}
	}
	if len(parts) > 0 {
		cmd := "aws-sso login"
		if len(parts) == 1 {
			cmd += " " + strings.Fields(parts[0])[0]
		}
		fmt.Fprintf(w, "AWS SSO: %s: %s\n", strings.Join(parts, ", "), cmd)
	}
	return nil
}

// ssoPrompt is the prompt's mark for a profile (the shell's): nothing, or
// how long its login has left within the hour, or that it ran out.
func (e *awsEnv) ssoPrompt(w io.Writer, profile string) error {
	if profile == "" {
		return nil
	}
	c, err := e.load()
	if err != nil {
		return nil //nolint:nilerr // the prompt says nothing
	}
	l, ok := c.LoginOf(profile)
	if !ok {
		return nil
	}
	now := e.now()
	s := awsconf.LoginState(e.home, l, now)
	switch {
	case s.LoggedIn && !s.Valid:
		fmt.Fprint(w, "sso ran out")
	case s.Valid && !s.Renews && s.Expires.Sub(now) <= soon:
		fmt.Fprint(w, "sso "+left(s.Expires, now))
	}
	return nil
}

// --- adding SSO profiles -----------------------------------------------------

const newLogin = "A new SSO login…"

// ssoAccount is an account an SSO login can see, with its roles.
type ssoAccount struct {
	ID, Name string
	Roles    []string
}

// addSSO picks or makes an SSO login, logs in, and adds a profile for
// each account and role picked. The logins offered are every one the
// config has: sessions by name, and the start URLs legacy profiles sign
// in with (new profiles then share their login, written the same way).
func (e *awsEnv) addSSO(ctx context.Context, c *awsconf.Config) error {
	if !e.tty {
		return errors.New("adding SSO profiles asks for them: run it in a terminal")
	}
	var logins []string
	for _, l := range c.Logins() {
		logins = append(logins, l.ID())
	}
	pick := newLogin
	if len(logins) > 0 {
		var err error
		if pick, err = e.need("", "an SSO login", "Which SSO login", append(logins, newLogin)); err != nil {
			return err
		}
	}
	var l awsconf.Login
	if pick == newLogin {
		var err error
		if l, err = e.newSession(c); err != nil {
			return err
		}
	} else {
		l, _ = c.FindLogin(pick)
		if l.Name == "" {
			var err error
			if l, err = e.offerUpgrade(ctx, c, l); err != nil {
				return err
			}
		}
	}
	if !awsconf.LoginState(e.home, l, e.now()).Valid {
		if err := e.login(ctx, c, l); err != nil {
			return err
		}
	}
	tok, ok := awsconf.CachedToken(e.home, l)
	if ok && tok.Refreshable && !tok.Expires.After(e.now()) && len(l.Profiles) > 0 {
		// The CLI renews it as it signs a profile in; a session already
		// ended takes a login.
		if _, err := e.callerIdentity(ctx, l.Profiles[0]); err != nil {
			if err := e.login(ctx, c, l); err != nil {
				return err
			}
		}
		tok, ok = awsconf.CachedToken(e.home, l)
	}
	if !ok || !tok.Expires.After(e.now()) {
		return fmt.Errorf("not logged in to %s: aws-sso login %s, then add again", l.ID(), l.ID())
	}
	e.say("Reading the accounts %s can see…", l.ID())
	accounts, err := e.ssoAccounts(ctx, tok.AccessToken, l.Region)
	if err != nil {
		return err
	}
	type choice struct{ account, name, role string }
	var opts []string
	var choices []choice
	have := ssoProfilesOf(c, l)
	for _, a := range accounts {
		for _, r := range a.Roles {
			label := fmt.Sprintf("%s (%s) · %s", a.Name, a.ID, r)
			switch {
			case awsconf.IsReadOnlyRole(r):
				label += "  read-only"
			case awsconf.IsAdminRole(r):
				label += "  admin"
			}
			if names := have[a.ID+"/"+r]; len(names) > 0 {
				label += "  " + ui.Configured + " " + strings.Join(names, ", ")
			}
			opts = append(opts, label)
			choices = append(choices, choice{a.ID, a.Name, r})
		}
	}
	if len(opts) == 0 {
		return fmt.Errorf("%s sees no accounts", l.ID())
	}
	picked, err := asked(e.ask.ChooseMany("Accounts and roles to add a profile for (space picks)", opts, nil))
	if err != nil {
		return err
	}
	if len(picked) == 0 {
		return errAWSCancelled
	}
	region, err := e.text("", "a region", "Region for these profiles", "The default region of what they do.", l.Region)
	if err != nil {
		return err
	}
	var names []string
	for _, p := range picked {
		ch := choices[slices.Index(opts, p)]
		name, err := e.newName(c, "", ssoProfileName(ch.name, ch.role), names)
		if err != nil {
			return err
		}
		if err := c.AddSSO(name, l, ch.account, ch.role, region); err != nil {
			return err
		}
		names = append(names, name)
	}
	if _, err := c.Save(false); err != nil {
		return err
	}
	e.say("Added %s, signing in with %s.", strings.Join(names, ", "), l.ID())
	e.say("To give agents these accounts: "+addonCLI()+" mcp aws %s", strings.Join(names, " "))
	return nil
}

// ssoProfilesOf are the profiles already signing in through l's portal,
// by account and role ("111111111111/Admin"): whatever login they name
// it with, a session or the start URL itself.
func ssoProfilesOf(c *awsconf.Config, l awsconf.Login) map[string][]string {
	portal := func(u string) string { return strings.TrimRight(u, "/#") }
	m := map[string][]string{}
	for _, p := range c.Profiles() {
		if p.Kind == awsconf.KindSSO && portal(p.StartURL) == portal(l.StartURL) {
			m[p.Account+"/"+p.Role] = append(m[p.Account+"/"+p.Role], p.Name)
		}
	}
	return m
}

// newSession asks for a new SSO login and writes it.
func (e *awsEnv) newSession(c *awsconf.Config) (awsconf.Login, error) {
	desc := "Your AWS access portal's URL: https://<something>.awsapps.com/start"
	start := ""
	for {
		var err error
		if start, err = e.text("", "a start URL", "Start URL", desc, ""); err != nil {
			return awsconf.Login{}, err
		}
		if u, err := url.Parse(start); err == nil && u.Scheme == "https" && u.Host != "" {
			break
		}
		desc = fmt.Sprintf("%q isn't an https URL: https://<something>.awsapps.com/start", start)
	}
	region, err := e.text("", "a region", "Its region", "Where IAM Identity Center runs (the portal's region).", "us-east-1")
	if err != nil {
		return awsconf.Login{}, err
	}
	name, err := e.askSessionName(c, start)
	if err != nil {
		return awsconf.Login{}, err
	}
	if err := c.AddSession(name, start, region); err != nil {
		return awsconf.Login{}, err
	}
	if _, err := c.Save(false); err != nil {
		return awsconf.Login{}, err
	}
	return awsconf.Login{Name: name, StartURL: start, Region: region}, nil
}

// askSessionName asks what to call a new [sso-session] for start: a free
// name, the portal's subdomain offered.
func (e *awsEnv) askSessionName(c *awsconf.Config, start string) (string, error) {
	def := sessionName(start)
	for c.HasSession(def) {
		def += "-2"
	}
	desc := "What to call this login (aws-sso login <name>)."
	for {
		name, err := e.text("", "a name", "Name", desc, def)
		if err != nil {
			return "", err
		}
		if !profileNameRE.MatchString(name) {
			desc = fmt.Sprintf("%q can't be a name: letters, digits and - _ . only.", name)
			continue
		}
		if c.HasSession(name) {
			desc = name + " is taken."
			continue
		}
		return name, nil
	}
}

// offerUpgrade offers to move a legacy login's profiles to an
// [sso-session], which the CLI keeps logged in by itself (a refresh
// token; a legacy login just runs out). Declined, l is returned as is.
// Taken, the session is written, the profiles moved, and a login run:
// the CLI caches a session's token under its name, so the old one
// doesn't count.
func (e *awsEnv) offerUpgrade(ctx context.Context, c *awsconf.Config, l awsconf.Login) (awsconf.Login, error) {
	n := len(l.Profiles)
	title := fmt.Sprintf("Move its %d profiles to an sso-session first?", n)
	if n == 1 {
		title = "Move its profile to an sso-session first?"
	}
	desc := "The profiles name " + l.StartURL + " themselves (the older form). An sso-session keeps itself logged in; this form runs out. Moving them edits those profiles (a backup is kept) and asks you to log in once more."
	ok, err := asked(e.ask.Confirm(title, desc, false))
	if err != nil || !ok {
		return l, err
	}
	name, err := e.askSessionName(c, l.StartURL)
	if err != nil {
		return l, err
	}
	moved, err := c.UpgradeLogin(l, name)
	if err != nil {
		return l, err
	}
	if _, err := c.Save(true); err != nil {
		return l, err
	}
	e.say("Moved %s to sso-session %s.", strings.Join(moved, ", "), name)
	s := awsconf.Login{Name: name, StartURL: l.StartURL, Region: l.Region, Profiles: moved}
	if err := e.login(ctx, c, s); err != nil {
		return s, err
	}
	return s, nil
}

// sessionName is a login's name from its start URL: the portal's
// subdomain (acme of acme.awsapps.com).
func sessionName(start string) string {
	u, err := url.Parse(start)
	if err != nil || u.Hostname() == "" {
		return "sso"
	}
	if n := slug(strings.Split(u.Hostname(), ".")[0]); n != "" {
		return n
	}
	return "sso"
}

var notSlug = regexp.MustCompile(`[^a-z0-9_]+`)

// slug is s in lower case, runs of other characters made one -.
func slug(s string) string {
	return strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

var notRole = regexp.MustCompile(`[^A-Za-z0-9_.+@=-]+`)

// ssoProfileName is <account-name>-<role>: the account's name in lower
// case, other characters -.
func ssoProfileName(account, role string) string {
	a := slug(account)
	r := strings.Trim(notRole.ReplaceAllString(role, "-"), "-")
	if a == "" {
		return r
	}
	return a + "-" + r
}

// ssoAccounts are the accounts and roles token can see, through the AWS
// CLI (which pages through them).
func (e *awsEnv) ssoAccounts(ctx context.Context, token, region string) ([]ssoAccount, error) {
	b, err := e.aws(ctx, "sso", "list-accounts", "--access-token", token, "--region", region, "--output", "json")
	if err != nil {
		return nil, fmt.Errorf("listing accounts: %w", err)
	}
	var r struct {
		AccountList []struct{ AccountID, AccountName string } `json:"accountList"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("listing accounts: %w", err)
	}
	var out []ssoAccount
	for _, a := range r.AccountList {
		b, err := e.aws(ctx, "sso", "list-account-roles", "--access-token", token, "--account-id", a.AccountID, "--region", region, "--output", "json")
		if err != nil {
			return nil, fmt.Errorf("listing %s's roles: %w", a.AccountName, err)
		}
		var rr struct {
			RoleList []struct{ RoleName string } `json:"roleList"`
		}
		if err := json.Unmarshal(b, &rr); err != nil {
			return nil, err
		}
		acc := ssoAccount{ID: a.AccountID, Name: a.AccountName}
		for _, x := range rr.RoleList {
			acc.Roles = append(acc.Roles, x.RoleName)
		}
		slices.Sort(acc.Roles)
		out = append(out, acc)
	}
	slices.SortFunc(out, func(a, b ssoAccount) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out, nil
}
