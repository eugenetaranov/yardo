package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/eugenetaranov/yardo/internal/awsconf"
	"github.com/eugenetaranov/yardo/internal/tui"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// yardo aws: the user's AWS CLI profiles and SSO logins, run as them (no
// sudo). The shell's aws-profile, aws-sso and aws-whoami (aws.sh) call it.
// A command given too little asks for the rest (a list, or a line of
// text); without a terminal it says what's missing instead.

// awsAsker asks the user: ui's prompts, or a test's answers.
type awsAsker interface {
	Choose(title string, opts []string, selected string) (string, error)
	ChooseMany(title string, opts, picked []string) ([]string, error)
	Input(title, desc, value string) (string, error)
	Password(title, placeholder string) (string, error)
	Confirm(title, desc string, def bool) (bool, error)
}

type uiAsker struct{}

func (uiAsker) Choose(t string, o []string, s string) (string, error) { return ui.Choose(t, o, s) }
func (uiAsker) ChooseMany(t string, o, p []string) ([]string, error) {
	return ui.ChooseMany(t, o, p)
}
func (uiAsker) Input(t, d, v string) (string, error)        { return ui.Input(t, d, v) }
func (uiAsker) Password(t, p string) (string, error)        { return ui.Password(t, p) }
func (uiAsker) Confirm(t, d string, def bool) (bool, error) { return ui.Confirm(t, d, def) }

// awsEnv is what yardo aws works with.
type awsEnv struct {
	home string
	out  io.Writer // what's said: stderr, so stdout stays a command's answer
	tty  bool      // a terminal to ask on
	ask  awsAsker
	// aws runs the AWS CLI, its output captured; awsTTY runs it on the
	// terminal (a login).
	aws    func(ctx context.Context, args ...string) ([]byte, error)
	awsTTY func(ctx context.Context, args ...string) error
	list   func(title, note string, rows []string, actions []ui.Action) (string, int, error)
	now    func() time.Time
}

func newAWSEnv(stderr io.Writer) (*awsEnv, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &awsEnv{
		home: home, out: stderr, ask: uiAsker{}, list: ui.ListActions, now: time.Now,
		tty: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())),
		aws: func(ctx context.Context, args ...string) ([]byte, error) {
			var errb bytes.Buffer
			c := exec.CommandContext(ctx, "aws", args...)
			c.Stderr = &errb
			b, err := c.Output()
			if err != nil {
				if s := strings.TrimSpace(errb.String()); s != "" {
					return b, errors.New(lastLine([]byte(s)))
				}
			}
			return b, err
		},
		awsTTY: func(ctx context.Context, args ...string) error {
			c := exec.CommandContext(ctx, "aws", args...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stderr, os.Stderr
			return c.Run()
		},
	}, nil
}

// errAWSCancelled: the user left a prompt; nothing was changed.
var errAWSCancelled = &exitErr{code: 1, err: errors.New("cancelled: nothing changed")}

// asked turns a prompt's quit into errAWSCancelled.
func asked[T any](v T, err error) (T, error) {
	if errors.Is(err, ui.ErrQuit) {
		return v, errAWSCancelled
	}
	return v, err
}

// need asks for one of opts when v is empty; without a terminal it fails
// naming what.
func (e *awsEnv) need(v, what, title string, opts []string) (string, error) {
	if v != "" {
		return v, nil
	}
	if !e.tty {
		return "", fmt.Errorf("%s needed (run it in a terminal to pick one)", what)
	}
	if len(opts) == 0 {
		return "", fmt.Errorf("no %s to pick from", what)
	}
	return asked(e.ask.Choose(title, opts, opts[0]))
}

// text asks for a line of text when v is empty.
func (e *awsEnv) text(v, what, title, desc, def string) (string, error) {
	if v != "" {
		return v, nil
	}
	if !e.tty {
		return "", fmt.Errorf("%s needed", what)
	}
	s, err := asked(e.ask.Input(title, desc, def))
	return strings.TrimSpace(s), err
}

func (e *awsEnv) say(format string, a ...any) { fmt.Fprintf(e.out, format+"\n", a...) }

func (e *awsEnv) load() (*awsconf.Config, error) { return awsconf.Load(e.home) }

// userAWS runs the profile UI with the target account's home and CLI shims.
func userAWS(ctx context.Context, user string, args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := asUser(ctx, user, append([]string{self, "aws"}, args...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// awsCmd is yardo aws.
func awsCmd(args []string, stdout, stderr io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	e, err := newAWSEnv(stderr)
	if err != nil {
		return err
	}
	return e.run(ctx, args, stdout)
}

func (e *awsEnv) run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return e.profileList(ctx, "", stdout, true)
	}
	switch args[0] {
	case "profile":
		return e.profileCmd(ctx, args[1:], stdout)
	case "sso":
		return e.ssoCmd(ctx, args[1:], stdout)
	case "whoami":
		name := ""
		if len(args) > 1 {
			name = args[1]
		}
		return e.whoami(ctx, name, stdout)
	}
	return fmt.Errorf("aws: unknown %q (profile, sso or whoami)", args[0])
}

// --- profiles ----------------------------------------------------------------

// flags splits args into its positional ones and the flags named in
// withValue (which take the next arg) or bools.
func flags(args []string, withValue ...string) (pos []string, f map[string]string) {
	f = map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		k := strings.TrimLeft(a, "-")
		if k2, v, ok := strings.Cut(k, "="); ok {
			f[k2] = v
			continue
		}
		if slices.Contains(withValue, k) && i+1 < len(args) {
			f[k] = args[i+1]
			i++
			continue
		}
		f[k] = "1"
	}
	return pos, f
}

func (e *awsEnv) profileCmd(ctx context.Context, args []string, stdout io.Writer) error {
	pos, f := flags(args, "out")
	sub := ""
	if len(pos) > 0 {
		sub, pos = pos[0], pos[1:]
	}
	arg := func(i int) string {
		if i < len(pos) {
			return pos[i]
		}
		return ""
	}
	switch sub {
	case "", "list":
		return e.profileList(ctx, f["out"], stdout, false)
	case "use":
		return e.profileUse(arg(0), f["out"], stdout)
	case "add":
		return e.profileAdd(ctx, arg(0), arg(1))
	case "manage":
		return e.manageProfile(ctx, arg(0))
	case "login", "identity":
		c, err := e.load()
		if err != nil {
			return err
		}
		name := arg(0)
		if _, ok := c.Profile(name); !ok {
			return fmt.Errorf("no active AWS profile %q", name)
		}
		if sub == "login" {
			return e.profileLogin(ctx, c, name)
		}
		return e.whoami(ctx, name, stdout)
	case "enable", "disable":
		return e.profileToggle(arg(0), sub == "disable", f["yes"] != "" || f["y"] != "")
	case "edit":
		return e.profileEdit(ctx, arg(0), arg(1), arg(2))
	case "rm", "delete", "remove":
		return e.profileRm(arg(0), f["yes"] != "" || f["y"] != "")
	}
	// aws-profile NAME: switch to it.
	return e.profileUse(sub, f["out"], stdout)
}

// profileNames are the profiles' names.
func profileNames(c *awsconf.Config) []string {
	var out []string
	for _, p := range c.Profiles() {
		out = append(out, p.Name)
	}
	return out
}

// awsWhen is a time as the user reads it: the hour today, else the day too.
func awsWhen(t, now time.Time) string {
	t = t.Local()
	if y, m, d := t.Date(); y == now.Local().Year() && m == now.Local().Month() && d == now.Local().Day() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

// left is how long until t, short: 40m, 3h10m.
func left(t, now time.Time) string {
	d := t.Sub(now).Round(time.Minute)
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	h := int(d.Hours())
	if m := int(d.Minutes()) - h*60; m > 0 {
		return fmt.Sprintf("%dh%dm", h, m)
	}
	return fmt.Sprintf("%dh", h)
}

// loginSays is a login's state in a few words.
func (e *awsEnv) loginSays(l awsconf.Login) string {
	s := awsconf.LoginState(e.home, l, e.now())
	switch {
	case !s.LoggedIn:
		return "not logged in"
	case !s.Valid:
		return "login ran out"
	case s.Renews:
		return "logged in, renews itself"
	}
	return "logged in until " + awsWhen(s.Expires, e.now())
}

// profileRow is a profile's line in the list.
func (e *awsEnv) profileRow(c *awsconf.Config, p awsconf.Profile) string {
	parts := []string{p.Name, p.Kind}
	if p.Account != "" {
		a := p.Account
		if p.Role != "" {
			a += " " + p.Role
		}
		parts = append(parts, a)
	}
	if p.Region != "" {
		parts = append(parts, p.Region)
	}
	if l, ok := c.LoginOf(p.Name); ok {
		parts = append(parts, e.loginSays(l))
	}
	row := strings.Join(parts, "  ·  ")
	if os.Getenv("AWS_PROFILE") == p.Name {
		row += "  ← this shell"
	}
	return row
}

var profileActions = []ui.Action{{Key: "enter", Label: "switch"}, {Key: "n", Label: "new"}, {Key: "e", Label: "edit"},
	{Key: "d", Label: "delete"}, {Key: "l", Label: "log in"}, {Key: "w", Label: "who"}, {Key: "x", Label: "on/off"}}

// profileList is the list of profiles to act on; switching writes the
// profile picked for the shell (to out, else stdout).
func (e *awsEnv) profileList(ctx context.Context, out string, stdout io.Writer, manage bool) error {
	actions := profileActions
	if manage {
		actions = slices.Clone(profileActions)
		actions[0].Label = "manage"
	}
	if !e.tty {
		c, err := e.load()
		if err != nil {
			return err
		}
		for _, p := range c.Profiles() {
			fmt.Fprintln(stdout, e.profileRow(c, p))
		}
		for _, name := range c.DisabledProfiles() {
			fmt.Fprintln(stdout, name+"  ·  disabled")
		}
		return nil
	}
	for {
		c, err := e.load()
		if err != nil {
			return err
		}
		ps := c.Profiles()
		disabled := c.DisabledProfiles()
		rows := make([]string, len(ps))
		for i, p := range ps {
			rows[i] = e.profileRow(c, p)
		}
		for _, name := range disabled {
			rows = append(rows, name+"  ·  disabled  ·  Enter to manage")
		}
		note := "AWS CLI profiles in ~/.aws"
		if len(rows) == 0 {
			note = "No profiles yet: n adds one."
		}
		key, row, err := e.list("AWS profiles", note, rows, actions)
		if err != nil || key == "" {
			return err
		}
		name := ""
		if row >= 0 && row < len(ps) {
			name = ps[row].Name
		}
		off := row >= len(ps) && row < len(rows)
		if off {
			name = disabled[row-len(ps)]
		}
		if (manage || off) && key == "enter" {
			key = "manage"
		}
		if off && (key == "e" || key == "l" || key == "w") {
			e.say("%s is disabled. Press x to enable it first.", name)
			continue
		}
		switch key {
		case "enter":
			return e.profileUse(name, out, stdout)
		case "n":
			err = e.profileAdd(ctx, "", "")
		case "e":
			err = e.profileEdit(ctx, name, "", "")
		case "d":
			err = e.profileRm(name, false)
		case "x":
			err = e.profileToggle(name, !off, false)
		case "manage":
			err = e.manageProfile(ctx, name)
		case "l":
			err = e.profileLogin(ctx, c, name)
		case "w":
			err = e.whoami(ctx, name, e.out)
		}
		if err != nil && !errors.Is(err, errAWSCancelled) {
			e.say("%v", err)
		}
	}
}

// profileUse checks a profile and gives its name to the shell: to the
// file out (aws-profile's), else stdout.
func (e *awsEnv) profileUse(name, out string, stdout io.Writer) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	name, err = e.need(name, "a profile name", "Switch this shell to", profileNames(c))
	if err != nil {
		return err
	}
	p, ok := c.Profile(name)
	if !ok {
		if slices.Contains(c.DisabledProfiles(), name) {
			return fmt.Errorf("%s is disabled. Enable it in Accounts first", name)
		}
		return fmt.Errorf("no AWS profile %s (aws-profile lists them)", name)
	}
	if p.Region == "" && os.Getenv("AWS_REGION")+os.Getenv("AWS_DEFAULT_REGION") == "" {
		s := "profile " + name
		if name == "default" {
			s = name
		}
		e.say("No region for %s: aws-profile edit %s region (or add 'region = <region>' under [%s] in ~/.aws/config).", name, name, s)
	}
	if l, ok := c.LoginOf(name); ok {
		if st := awsconf.LoginState(e.home, l, e.now()); !st.Valid {
			e.say("%s's SSO login %s: aws-sso login %s", name, e.loginSays(l), l.ID())
		}
	}
	if out != "" {
		return os.WriteFile(out, []byte(name+"\n"), 0o600)
	}
	_, err = fmt.Fprintln(stdout, name)
	return err
}

// Kinds of profile to add, as offered.
const (
	addSSO  = "SSO (IAM Identity Center): accounts and roles from a login"
	addKeys = "Keys: an IAM user's access key"
	addRole = "Role: assumed from another profile"
)

func (e *awsEnv) profileAdd(ctx context.Context, kind, name string) error {
	switch strings.ToLower(kind) {
	case "sso":
		kind = addSSO
	case "keys", "key":
		kind = addKeys
	case "role":
		kind = addRole
	case "":
	default:
		return fmt.Errorf("add: sso, keys or role, not %q", kind)
	}
	kind, err := e.need(kind, "what to add (sso, keys or role)", "Add an AWS profile", []string{addSSO, addKeys, addRole})
	if err != nil {
		return err
	}
	c, err := e.load()
	if err != nil {
		return err
	}
	switch kind {
	case addSSO:
		return e.addSSO(ctx, c)
	case addKeys:
		return e.addKeys(ctx, c, name)
	}
	return e.addRole(ctx, c, name)
}

var profileNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+@=-]*$`)

// newName asks for a profile's name until it's free (the next free one
// offered for one taken); taken are names this run will also write.
func (e *awsEnv) newName(c *awsconf.Config, name, def string, taken []string) (string, error) {
	free := func(n string) bool { return !c.Has(n) && !slices.Contains(taken, n) }
	next := func(n string) string {
		if free(n) {
			return n
		}
		for i := 2; ; i++ {
			if m := fmt.Sprintf("%s-%d", n, i); free(m) {
				return m
			}
		}
	}
	desc := "Letters, digits and - _ . only."
	for {
		if name == "" && !e.tty {
			return "", errors.New("a profile name needed")
		}
		if name == "" {
			n, err := asked(e.ask.Input("Profile name", desc, def))
			if err != nil {
				return "", err
			}
			name = strings.TrimSpace(n)
		}
		switch {
		case !profileNameRE.MatchString(name):
			desc = fmt.Sprintf("%q can't be a profile name: letters, digits and - _ . only.", name)
		case !free(name):
			desc = fmt.Sprintf("%s is taken: pick another (%s is free).", name, next(name))
			def = next(name)
		default:
			return name, nil
		}
		if !e.tty {
			return "", errors.New(desc)
		}
		name = ""
	}
}

func defaultRegion() string {
	for _, k := range []string{"AWS_REGION", "AWS_DEFAULT_REGION"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return "us-east-1"
}

func (e *awsEnv) addKeys(ctx context.Context, c *awsconf.Config, name string) error {
	if !e.tty {
		return errors.New("adding keys asks for them: run it in a terminal")
	}
	name, err := e.newName(c, name, "", nil)
	if err != nil {
		return err
	}
	id, err := e.text("", "an access key ID", "Access key ID", "AKIA…, from the IAM user's Security credentials.", "")
	if err != nil {
		return err
	}
	secret, err := asked(e.ask.Password("Secret access key", "not shown as you type"))
	if err != nil {
		return err
	}
	if strings.TrimSpace(secret) == "" {
		return errors.New("no secret given: nothing changed")
	}
	region, err := e.text("", "a region", "Region", "The default region of what this profile does.", defaultRegion())
	if err != nil {
		return err
	}
	if err := c.AddKeys(name, id, strings.TrimSpace(secret), region); err != nil {
		return err
	}
	if _, err := c.Save(false); err != nil {
		return err
	}
	e.say("Added %s.", name)
	return e.whoami(ctx, name, e.out)
}

var roleARN = regexp.MustCompile(`^arn:aws[a-z-]*:iam::\d{12}:role/.+`)

func (e *awsEnv) addRole(ctx context.Context, c *awsconf.Config, name string) error {
	if !e.tty {
		return errors.New("adding a role asks for it: run it in a terminal")
	}
	var sources []string
	for _, p := range c.Profiles() {
		if p.Kind != awsconf.KindOther {
			sources = append(sources, p.Name)
		}
	}
	if len(sources) == 0 {
		return errors.New("a role is assumed from another profile, and there's none yet: add SSO or keys first")
	}
	name, err := e.newName(c, name, "", nil)
	if err != nil {
		return err
	}
	source, err := e.need("", "the profile it's assumed from", "Assumed from", sources)
	if err != nil {
		return err
	}
	desc := "arn:aws:iam::<account>:role/<name>"
	arn := ""
	for {
		if arn, err = e.text("", "a role ARN", "Role ARN", desc, ""); err != nil {
			return err
		}
		if roleARN.MatchString(arn) {
			break
		}
		desc = fmt.Sprintf("%q isn't a role's ARN: arn:aws:iam::<account>:role/<name>", arn)
	}
	mfa, err := asked(e.ask.Input("MFA device (optional)", "Its ARN, when the role asks for MFA; empty for none.", ""))
	if err != nil {
		return err
	}
	ext, err := asked(e.ask.Input("External ID (optional)", "When the role's trust policy asks for one; empty for none.", ""))
	if err != nil {
		return err
	}
	src, _ := c.Profile(source)
	def := src.Region
	if def == "" {
		def = defaultRegion()
	}
	region, err := e.text("", "a region", "Region", "The default region of what this profile does.", def)
	if err != nil {
		return err
	}
	if region == src.Region {
		region = "" // its source's, followed
	}
	if err := c.AddRole(name, source, arn, strings.TrimSpace(mfa), strings.TrimSpace(ext), region); err != nil {
		return err
	}
	if _, err := c.Save(false); err != nil {
		return err
	}
	e.say("Added %s.", name)
	return e.whoami(ctx, name, e.out)
}

// Fields of a profile that edit changes.
const (
	editRegion = "region"
	editOutput = "output"
	editName   = "name"
)

func (e *awsEnv) profileEdit(_ context.Context, name, field, value string) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	if name, err = e.need(name, "a profile name", "Edit which profile", profileNames(c)); err != nil {
		return err
	}
	p, ok := c.Profile(name)
	if !ok {
		return fmt.Errorf("no AWS profile %s", name)
	}
	if field, err = e.need(field, "what to change (region, output or name)", "Change "+name+"'s", []string{editRegion, editOutput, editName}); err != nil {
		return err
	}
	switch field {
	case editRegion:
		def := p.Region
		if def == "" {
			def = defaultRegion()
		}
		if value, err = e.text(value, "a region", "Region", "", def); err != nil {
			return err
		}
		c.Set(name, "region", value)
	case editOutput:
		if value, err = e.need(value, "an output format", "Output", []string{"json", "yaml", "text", "table", "(the CLI's default)"}); err != nil {
			return err
		}
		if strings.HasPrefix(value, "(") {
			value = ""
		}
		c.Set(name, "output", value)
	case editName:
		if value == "" && !e.tty {
			return errors.New("a new name needed")
		}
		if value, err = e.newName(c, value, name, nil); err != nil {
			return err
		}
		e.usedBy(name)
		if err := c.Rename(name, value); err != nil {
			return err
		}
	default:
		return fmt.Errorf("edit: region, output or name, not %q", field)
	}
	baks, err := c.Save(true)
	if err != nil {
		return err
	}
	e.say("Changed %s.%s", name, backupsSay(baks))
	return nil
}

func backupsSay(baks []string) string {
	if len(baks) == 0 {
		return ""
	}
	return " The files as they were: " + strings.Join(baks, ", ")
}

func (e *awsEnv) profileRm(name string, yes bool) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	if name, err = e.need(name, "a profile name", "Delete which profile", append(profileNames(c), c.DisabledProfiles()...)); err != nil {
		return err
	}
	if !yes && !e.tty {
		return fmt.Errorf("deleting %s asks first: run it in a terminal, or add --yes", name)
	}
	if err := c.CheckRemoval(name); err != nil {
		return err
	}
	login, hasLogin := c.LoginOf(name)
	e.usedBy(name)
	if !yes {
		ok, err := asked(e.ask.Confirm("Delete "+name+"?", profileImpact(name)+"Remove this local profile and its saved credentials. Backups stay beside the files. AWS access is not revoked.", false))
		if err != nil || !ok {
			if err == nil {
				err = errAWSCancelled
			}
			return err
		}
	}
	c.Remove(name)
	if hasLogin && login.Name != "" && !c.DisabledUsesSession(login.Name) {
		if l, ok := c.FindLogin(login.Name); ok && len(l.Profiles) == 0 {
			drop := yes
			if !yes && e.tty {
				drop, err = asked(e.ask.Confirm("No profile uses SSO login "+login.Name+" now. Delete it too?", "", true))
				if err != nil {
					return err
				}
			}
			if drop {
				c.RemoveSession(login.Name)
			}
		}
	}
	baks, err := c.Save(true)
	if err != nil {
		return err
	}
	e.say("Deleted %s.%s", name, backupsSay(baks))
	return nil
}

// awsServersCache is what yardo (as root) leaves in the user's
// ~/.cache/yardo of their MCP servers' AWS profiles: ~/.mcp isn't theirs
// to read.
const awsServersCache = ".cache/yardo/aws-servers.json"

// awsServerUse is a server and the AWS profiles it signs in with.
type awsServerUse struct {
	Name     string   `json:"name"`
	Profiles []string `json:"profiles"`
}

// awsServersOf are the MCP servers signing in with each AWS profile, by
// profile, from the index the status leaves in home (nil without one).
func awsServersOf(home string) map[string][]string {
	b, err := os.ReadFile(filepath.Join(home, awsServersCache))
	var servers []awsServerUse
	if err != nil || json.Unmarshal(b, &servers) != nil {
		return nil
	}
	by := map[string][]string{}
	for _, s := range servers {
		for _, p := range s.Profiles {
			by[p] = append(by[p], s.Name)
		}
	}
	return by
}

// usedBy says which kubeconfigs and MCP servers sign in with profile;
// nothing of theirs is changed.
func (e *awsEnv) usedBy(profile string) {
	var uses []string
	for _, k := range kubeContexts(e.home) {
		if k.awsProfile == profile {
			uses = append(uses, fmt.Sprintf("kubeconfig ~/.kube/%s (%s)", k.file, k.name))
		}
	}
	_, err := os.Stat(filepath.Join(e.home, awsServersCache))
	for _, s := range awsServersOf(e.home)[profile] {
		uses = append(uses, "MCP server "+s)
	}
	if len(uses) > 0 {
		e.say("%s is used by:\n  %s\nThey aren't changed: edit them after.", profile, strings.Join(uses, "\n  "))
	} else if err != nil {
		e.say("(Which MCP servers use %s: "+addonCLI()+" mcp status.)", profile)
	}
}

// --- who ---------------------------------------------------------------------

// whoami says who a profile signs in as: name's, else the shell's.
func (e *awsEnv) whoami(ctx context.Context, name string, w io.Writer) error {
	if name == "" {
		name = os.Getenv("AWS_PROFILE")
	}
	if name == "" {
		name = "default"
	}
	c, err := e.load()
	if err != nil {
		return err
	}
	id, err := e.callerIdentity(ctx, name)
	if err != nil {
		if l, ok := c.LoginOf(name); ok && e.tty && !awsconf.LoginState(e.home, l, e.now()).Valid {
			e.say("%s's SSO login %s.", name, e.loginSays(l))
			if ok, cerr := asked(e.ask.Confirm("Log in now?", "aws sso login --use-device-code: open the link it prints.", true)); cerr == nil && ok {
				if err = e.login(ctx, c, l); err == nil {
					id, err = e.callerIdentity(ctx, name)
				}
			}
		}
		if err != nil {
			return fmt.Errorf("%s doesn't sign in: %w", name, err)
		}
	}
	account := id.Account
	if alias := e.accountAlias(ctx, name); alias != "" {
		account += " (" + alias + ")"
	}
	fmt.Fprintf(w, "%s: account %s\n%s\n", name, account, id.Arn)
	if awsconf.IsAdmin(id.Arn) {
		fmt.Fprintln(w, tui.Warnf("An admin role: it can change or delete anything in the account."))
	}
	return nil
}

type callerID struct{ Account, Arn string }

func (e *awsEnv) callerIdentity(ctx context.Context, profile string) (callerID, error) {
	b, err := e.aws(ctx, "sts", "get-caller-identity", "--profile", profile, "--output", "json")
	if err != nil {
		return callerID{}, err
	}
	var id callerID
	if err := json.Unmarshal(b, &id); err != nil {
		return callerID{}, err
	}
	return id, nil
}

// accountAlias is the account's alias, when the profile may read it.
func (e *awsEnv) accountAlias(ctx context.Context, profile string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, err := e.aws(ctx, "iam", "list-account-aliases", "--profile", profile, "--output", "json")
	if err != nil {
		return ""
	}
	var r struct{ AccountAliases []string }
	if json.Unmarshal(b, &r) != nil || len(r.AccountAliases) == 0 {
		return ""
	}
	return r.AccountAliases[0]
}
