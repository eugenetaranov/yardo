package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/awsconf"
	"github.com/eugenetaranov/yardo/internal/catalog"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// sudo yardo mcp aws [PROFILE…]: an AWS server for each profile, so an
// agent has each account as a server of its own (aws-<profile>). One
// server never switches accounts: what it signs in as is in its settings.

var notLabel = regexp.MustCompile(`[^a-z0-9]+`)

// awsServerLabel is profile made a server's label: lower case, other
// characters -, at most 24 long.
func awsServerLabel(profile string) string {
	l := strings.Trim(notLabel.ReplaceAllString(strings.ToLower(profile), "-"), "-")
	if len(l) > 24 {
		l = strings.TrimRight(l[:24], "-")
	}
	return l
}

// roleTag says what a profile's role is for: read-only (recommended for
// an agent), admin, or nothing known.
func roleTag(role string) string {
	switch {
	case awsconf.IsReadOnlyRole(role):
		return "read-only, recommended"
	case awsconf.IsAdminRole(role):
		return "admin"
	}
	return ""
}

// awsServerOption is a profile as offered for a server.
func awsServerOption(p awsconf.Profile) string {
	l := p.Name + "  ·  " + p.Kind
	if p.Account != "" {
		l += "  ·  " + p.Account
	}
	if p.Role != "" {
		l += " " + p.Role
	}
	if t := roleTag(p.Role); t != "" {
		l += "  (" + t + ")"
	}
	return l
}

// adminWarning is said for an agent on an admin role: it's let through.
func adminWarning(name, profile string) string {
	return fmt.Sprintf("▲ %s signs in with %s, an admin role: the agent can change or delete anything it can. A read-only role (ReadOnlyAccess, ViewOnlyAccess) keeps it to reading.", name, profile)
}

// awsServerPicks are the profiles to make servers of: those named, else
// picked from a list.
func awsServerPicks(c *awsconf.Config, names []string, tty bool, ask awsAsker) ([]awsconf.Profile, error) {
	var usable []awsconf.Profile
	for _, p := range c.Profiles() {
		if p.Kind != awsconf.KindOther {
			usable = append(usable, p)
		}
	}
	if len(names) == 0 {
		if !tty {
			return nil, errors.New("name the profiles: " + addonCLI() + " mcp aws PROFILE… (aws-profile lists them)")
		}
		if len(usable) == 0 {
			return nil, errors.New("no AWS profiles in ~/.aws: aws-profile add makes one")
		}
		opts := make([]string, len(usable))
		for i, p := range usable {
			opts[i] = awsServerOption(p)
		}
		picked, err := asked(ask.ChooseMany("Profiles to give agents, a server each (space picks)", opts, nil))
		if err != nil {
			return nil, err
		}
		var out []awsconf.Profile
		for _, p := range picked {
			out = append(out, usable[slices.Index(opts, p)])
		}
		return out, nil
	}
	var out []awsconf.Profile
	for _, n := range names {
		i := slices.IndexFunc(usable, func(p awsconf.Profile) bool { return p.Name == n })
		if i < 0 {
			return nil, fmt.Errorf("no AWS profile %s that a server can use (aws-profile lists them)", n)
		}
		out = append(out, usable[i])
	}
	return out, nil
}

// awsNewServers are the servers to add for ps: entry, name and choice,
// skipping a name taken (said in skipped).
func awsNewServers(entries []string, ps []awsconf.Profile, apis bool) (adds []string, choices map[string]awsChoice, skipped []string) {
	choices = map[string]awsChoice{}
	taken := map[string]bool{}
	for _, e := range entries {
		if _, n, err := mcp.Instance(e); err == nil {
			taken[n] = true
		}
	}
	for _, p := range ps {
		label := awsServerLabel(p.Name)
		entry := "aws:" + label
		_, name, err := mcp.Instance(entry)
		if label == "" || err != nil || taken[name] {
			skipped = append(skipped, fmt.Sprintf("%s (aws-%s is taken)", p.Name, label))
			continue
		}
		taken[name] = true
		region := p.Region
		if region == "" {
			region = "us-east-1"
		}
		adds = append(adds, entry)
		choices[name] = awsChoice{profile: p.Name, region: region, apis: apis}
	}
	return adds, choices, skipped
}

func (o *options) mcpAWS(ctx context.Context, stdout io.Writer, st *answers.Store, args []string) error {
	u, err := o.userFor(st)
	if err != nil {
		return err
	}
	a, _, err := st.Load(u)
	if err != nil {
		return err
	}
	a.User = u
	c, err := awsconf.Load(homeOf(u))
	if err != nil {
		return err
	}
	tty := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	ps, err := awsServerPicks(c, args, tty, uiAsker{})
	if err != nil {
		if errors.Is(err, errAWSCancelled) {
			return nil
		}
		return err
	}
	if len(ps) == 0 {
		return nil
	}
	apis := true
	if tty {
		if apis, err = ui.Confirm("Let the agents call AWS APIs in these accounts?",
			"Yes: they do what each profile's role allows. No: read-only, AWS's docs and guides only.", true); err != nil {
			return nil //nolint:nilerr // cancelled: nothing added
		}
	}
	adds, choices, skipped := awsNewServers(a.MCPServers, ps, apis)
	for _, s := range skipped {
		fmt.Fprintf(stdout, "Skipped %s.\n", s)
	}
	if len(adds) == 0 {
		return nil
	}
	if !slices.Contains(a.Picks, "mcpjungle") {
		return errors.New("the MCP gateway isn't installed: " + addonCLI() + ", then Tools › MCP gateway")
	}
	a.MCPServers = append(a.MCPServers, adds...)
	if err := st.Save(a); err != nil {
		return err
	}
	// Their folders and settings, as a run makes them; then each one's
	// profile, and they register.
	env, err := o.env(a, nil, nil)
	if err != nil {
		return err
	}
	step, err := steps.New("mcpjungle", catalog.Step{Type: "go:mcp_servers"})
	if err != nil {
		return err
	}
	if err := step.Apply(ctx, env); err != nil {
		return err
	}
	k := &asker{a: a, out: stdout}
	var names []string
	for _, entry := range adds {
		_, name, _ := mcp.Instance(entry)
		ch := choices[name]
		if err := k.setEnv(ctx, name, ch.env()); err != nil {
			return err
		}
		names = append(names, name)
		fmt.Fprintln(stdout, ch.says(name))
		if p, _ := c.Profile(ch.profile); awsconf.IsAdminRole(p.Role) {
			fmt.Fprintln(stdout, adminWarning(name, ch.profile))
		}
	}
	_ = o.mcpSyncNow(ctx, a, io.Discard)
	s, _ := o.mcpStatus(ctx, a)
	for _, n := range names {
		v, ok := s[n]
		fmt.Fprintln(stdout, mcpSays(n, "aws", v, ok))
	}
	return nil
}
