package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/awsconf"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// The AWS MCP server signs with a profile of the AWS CLI's: mcp-sync
// mounts ~/.aws (aws.spec's MOUNT_AWS), and the server's env names the
// profile. Adding or editing it picks one, checks it (an expired SSO login
// renewed there and then), and writes it to the env.

// awsProfile is a profile in ~/.aws: how it gets its credentials (sso,
// role, keys) and its region.
type awsProfile struct {
	name, kind, region, role string
	servers                  []string // the MCP servers signing in with it
}

// awsOwnKeys is the choice of keys of the server's own, in its env.
const awsOwnKeys = "Keys of its own: open its settings"

// awsProfiles are the profiles in home's ~/.aws (config, then
// credentials), default first. Those the server can't use are left out:
// credential_process (its program isn't in the container), a web identity
// token file (nor is that), and ones with no credentials at all.
func awsProfiles(home string) []awsProfile {
	c, err := awsconf.Load(home)
	if err != nil {
		return nil
	}
	servers := awsServersOf(home)
	var out []awsProfile
	for _, p := range c.Profiles() {
		if p.Kind != awsconf.KindOther {
			out = append(out, awsProfile{name: p.Name, kind: p.Kind, region: p.Region, role: p.Role, servers: servers[p.Name]})
		}
	}
	return out
}

func (p awsProfile) label() string {
	l := fmt.Sprintf("%s  ·  %s", p.name, p.kind)
	if p.region != "" {
		l += "  ·  " + p.region
	}
	if t := roleTag(p.role); t != "" {
		l += "  (" + t + ")"
	}
	if len(p.servers) > 0 {
		l += "  " + ui.Configured + " " + strings.Join(p.servers, ", ")
	}
	return l
}

// asUser is a command as user, from their home, mise's shims on PATH
// (the AWS CLI is often mise's).
func asUser(ctx context.Context, user string, args ...string) *exec.Cmd {
	return steps.UserCommand(ctx, user, append([]string{"sh", "-c", steps.UserShell, "_"}, args...)...)
}

// awsWho is who profile signs in as (its ARN), or why it can't.
func awsWho(ctx context.Context, user, profile string) (string, error) {
	out, err := asUser(ctx, user, "aws", "sts", "get-caller-identity", "--profile", profile, "--query", "Arn", "--output", "text").CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		lines := strings.Split(s, "\n")
		return "", fmt.Errorf("%s", strings.TrimSpace(lines[len(lines)-1]))
	}
	return s, nil
}

// awsChoice is how the AWS server signs in and what it may do: its
// profile and region, and apis: AWS's API tool shown (run_script; else
// read-only, docs and guides only).
type awsChoice struct {
	profile, region string
	apis            bool
}

// env are the choice's lines in the server's env.
func (c awsChoice) env() [][2]string {
	ro := "true"
	if c.apis {
		ro = "false"
	}
	return [][2]string{{"AWS_PROFILE", c.profile}, {"AWS_REGION", c.region}, {"READ_OPERATIONS_ONLY", ro}}
}

// says is the choice, in a line.
func (c awsChoice) says(name string) string {
	what := "AWS's docs and guides only (read-only)"
	if c.apis {
		what = "AWS APIs in your account, as the profile's role allows"
	}
	return fmt.Sprintf("%s signs with the AWS profile %s, in %s: %s. (Later: "+addonCLI()+" mcp edit %s)", name, c.profile, c.region, what, name)
}

// awsMode is what an AWS server registered read-only (or not) can do, for
// its screen.
func awsMode(readOnly bool) string {
	if readOnly {
		return "Read-only: AWS's docs and guides only, not your account (its API tool is hidden). To let the agent call AWS APIs: Edit its settings, and say yes."
	}
	return "Calls AWS APIs in your account: whatever its profile's role allows, the agent can do."
}

const createAWSProfile = "+ Create AWS profile"

// Reload after creation. SSO can create several profiles, so let the user
// confirm the account before granting the server access to it.
func chooseMCPProfile(name, current string, load func() []awsProfile, create func() error, choose func(string, []string, string) (string, error)) (awsProfile, bool, error) {
	ps := load()
	preferred := ""
	for {
		var opts []string
		for _, p := range ps {
			opts = append(opts, p.label())
		}
		opts = append(opts, createAWSProfile, awsOwnKeys)
		if preferred == "" {
			preferred = opts[0]
			// A saved or explicitly chosen account takes precedence over the
			// instance name. Never silently substitute the first account.
			if current != "" {
				preferred = awsOwnKeys
			}
			for _, p := range ps {
				if current == p.name || current == "" && namedAfter(name, "aws", p.name) {
					preferred = p.label()
				}
			}
		}
		pick, err := choose(name+": choose an AWS profile", opts, preferred)
		if err != nil || pick == awsOwnKeys {
			return awsProfile{}, false, err
		}
		if pick != createAWSProfile {
			return ps[slices.Index(opts, pick)], true, nil
		}
		if err := create(); err != nil {
			return awsProfile{}, false, fmt.Errorf("AWS profile setup incomplete: %w", err)
		}
		had := ps
		ps = load()
		preferred = ""
		for _, p := range ps {
			if !slices.ContainsFunc(had, func(h awsProfile) bool { return h.name == p.name }) {
				preferred = p.label()
				break
			}
		}
		if len(ps) == 0 {
			return awsProfile{}, false, fmt.Errorf("no usable AWS profile found after setup")
		}
	}
}

// askAWS picks the profile the AWS server signs with, its region, and
// whether the agent may call AWS APIs; ok is false for keys of its own
// (or no profiles to pick from): its settings open instead.
func (k *asker) askAWS(ctx context.Context, name string) (awsChoice, bool, error) {
	if k.awsPick != nil {
		return k.awsPick(name)
	}
	env, _ := k.readEnv(ctx, name)
	saved := steps.EnvGet(env, "AWS_PROFILE")
	current := k.mcpAccount
	if current == "" {
		current = saved
	}
	if steps.EnvGet(env, "AWS_ACCESS_KEY_ID") != "" || steps.EnvGet(env, "AWS_SECRET_ACCESS_KEY") != "" {
		// These credentials override AWS_PROFILE. Preserve them unless
		// the user explicitly removes them in the advanced editor.
		return awsChoice{}, false, nil
	}
	p, ok, err := chooseMCPProfile(name, current, func() []awsProfile { return awsProfiles(homeOf(k.a.User)) }, func() error {
		return userAWS(ctx, k.a.User, "profile", "add")
	}, ui.Choose)
	if err != nil || !ok {
		return awsChoice{}, false, err
	}
	who, err := k.awsSignIn(ctx, p)
	if err != nil {
		return awsChoice{}, false, err
	}
	role := "A read-only role (ReadOnlyAccess) keeps it to reading."
	if awsconf.IsAdmin(who) {
		role = "This one is an admin role: it can change or delete anything you can."
	}
	if who == "" {
		role = "Sign-in failed. Check the profile and retry before enabling API access."
	}
	apis, err := ui.Confirm("Let the agent call AWS APIs using "+p.name+"?",
		fmt.Sprintf("Yes: it does what the role allows. %s No: read-only, AWS's docs and guides only.", role), who != "" && saved == p.name && steps.EnvGet(env, "READ_OPERATIONS_ONLY") == "false")
	if err != nil {
		return awsChoice{}, false, err
	}
	c := awsChoice{profile: p.name, region: p.region, apis: apis}
	if region := steps.EnvGet(env, "AWS_REGION"); saved == p.name && region != "" {
		c.region = region
	}
	if c.region == "" {
		c.region = "us-east-1"
	}
	return c, true, nil
}

// awsSignIn is who profile p signs in as ("" when it doesn't, said with
// why), an SSO login that's missing or run out offered there and then;
// err is only the prompt's.
func (k *asker) awsSignIn(ctx context.Context, p awsProfile) (string, error) {
	who, err := awsWho(ctx, k.a.User, p.name)
	if err != nil && p.kind == "SSO" {
		fmt.Fprintf(k.out, "%s: %v\n", p.name, err)
		login, cerr := ui.Confirm("Log in to AWS now?", fmt.Sprintf("aws sso login --profile %s --use-device-code: open the link it shows, on any device.", p.name), true)
		if cerr != nil {
			return "", cerr
		}
		if login {
			c := asUser(ctx, k.a.User, "aws", "sso", "login", "--profile", p.name, "--use-device-code")
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			_ = c.Run()
			who, err = awsWho(ctx, k.a.User, p.name)
		}
	}
	if err != nil {
		fmt.Fprintf(k.out, "%s doesn't sign in yet (%v): the server won't register until it does. Then: Try again, on its screen.\n", p.name, err)
		return "", nil
	}
	fmt.Fprintf(k.out, "%s is %s\n", p.name, who)
	return who, nil
}

// askPick picks a server's settings when its spec has a picker (AWS: a
// profile; Kubernetes: a context): its env's lines, and a line saying
// them; ok false: its settings open instead (Rundeck: after its version
// is picked and set).
func (k *asker) askPick(ctx context.Context, spec, name string) (env [][2]string, says string, ok bool, err error) {
	switch spec {
	case "aws":
		c, ok, err := k.askAWS(ctx, name)
		return c.env(), c.says(name), ok, err
	case "k8s":
		c, ok, err := k.askKube(ctx, name)
		return c.env(), c.says(name), ok, err
	case "rundeck":
		// Its version, set; its settings open after, for the rest.
		return nil, "", false, k.askRundeck(ctx, name)
	}
	return nil, "", false, nil
}

// setMCPEnv sets keys in server name's env, as ~/.mcp's owner.
func setMCPEnv(ctx context.Context, user, name string, kv [][2]string) error {
	env := filepath.Join(homeOf(user), ".mcp", name, "env")
	b, err := steps.UserCommand(ctx, mcpOwner(user), "cat", env).Output()
	if err != nil {
		return fmt.Errorf("reading ~/.mcp/%s/env: %w", name, err)
	}
	for _, p := range kv {
		b = steps.EnvSet(b, p[0], p[1])
	}
	c := steps.UserCommand(ctx, mcpOwner(user), "sh", "-c", `cat > "$1"`, "_", env)
	c.Stdin = bytes.NewReader(b)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("writing ~/.mcp/%s/env: %w: %s", name, err, out)
	}
	return nil
}

// namedAfter says whether server name is spec's named after account, as
// the menu suggests another one's name (aws-production, k8s-staging).
func namedAfter(name, spec, account string) bool {
	l := mcp.Label(account)
	return l != "" && name == spec+"-"+l
}

// mcpAccounts are what another server of spec can be named after: an AWS
// server's profiles, a Kubernetes one's contexts.
func mcpAccounts(user, spec string) []string {
	var out []string
	switch spec {
	case "aws":
		for _, p := range awsProfiles(homeOf(user)) {
			out = append(out, p.name)
		}
	case "k8s":
		for _, c := range kubeContexts(homeOf(user)) {
			out = append(out, c.name)
		}
	}
	return out
}

// mcpSpecOf is the spec of the server named name among entries.
func mcpSpecOf(entries []string, name string) string {
	for _, e := range entries {
		if spec, n, err := mcp.Instance(e); err == nil && n == name {
			return spec
		}
	}
	return ""
}

// awsLoginNeeded: a failed AWS server's reason is its login, missing or
// run out. With no SSO login the proxy answers the gateway's first
// request with only "Invalid request parameters" (its log has
// SSOTokenLoadError).
var awsLoginNeeded = regexp.MustCompile(`(?i)no aws credentials|invalid request parameters|token (has|is) expired|expiredtoken|unauthorizedssotoken|ssotokenloaderror|sso.*(expired|invalid)`)

// awsHint is a failed server's reason, with what to do when it's an AWS
// server's login.
func awsHint(spec, detail string) string {
	if spec != "aws" || !awsLoginNeeded.MatchString(detail) {
		return detail
	}
	return fmt.Sprintf("no AWS login: run aws-sso login here (as you), then Try again. (%s)", detail)
}

// accounts are the Accounts tab's AWS profiles, each with its SSO login
// (logged out: ran out, or never logged in), and Kubernetes contexts, in
// home at now.
func accounts(home string, now time.Time) (aws, kube []ui.Account) {
	if c, err := awsconf.Load(home); err == nil {
		for _, p := range c.Profiles() {
			note := p.Kind
			if p.Region != "" {
				note += " · " + p.Region
			}
			state := "ok"
			l, sso := c.LoginOf(p.Name)
			if p.Kind == awsconf.KindOther {
				state = "external"
			}
			if sso && !awsconf.LoginState(home, l, now).Valid {
				state = "expired"
			}
			aws = append(aws, ui.Account{Name: p.Name, Note: note, State: state, SSO: sso, Detail: strings.TrimSpace(p.Account + " " + p.Role)})
		}
		for _, name := range c.DisabledProfiles() {
			aws = append(aws, ui.Account{Name: name, State: "disabled"})
		}
	}
	for _, c := range kubeContexts(home) {
		a := ui.Account{Name: c.short(), Note: "~/.kube/" + c.file, Context: c.name, Kubeconfig: "~/.kube/" + c.file}
		if c.current {
			a.State = "current"
		}
		kube = append(kube, a)
	}
	return aws, kube
}
