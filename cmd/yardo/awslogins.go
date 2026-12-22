package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/awsconf"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// The AWS logins of the AWS and Kubernetes (EKS) servers: which profile
// each signs in with, its SSO login's state, and what to run when that ran
// out. yardo reads them as root (~/.mcp is the gateway user's) and leaves
// the user an index of them (~/.cache/yardo/aws-servers.json), for
// aws-profile's warnings.

// serverLogin is a server's AWS login.
type serverLogin struct {
	name     string
	profiles []string // the AWS profiles it signs in with
	login    string   // its SSO login's ID ("" none)
	uses     string   // its AWS profile or Kubernetes context
	says     string   // for its screen
	out      string   // the command to log in, when its SSO login ran out
}

// kubeProfile is the AWS profile the Kubernetes server f signs in with:
// its context's exec plugin's, in its kubeconfig under ~/.kube.
func kubeProfile(home string, f foundServer) string {
	file := strings.TrimPrefix(strings.TrimPrefix(f.kubeconfig, "~/.kube/"), home+"/.kube/")
	for _, k := range kubeContexts(home) {
		if k.file == file && (k.name == f.kubeContext || (f.kubeContext == "" && k.current)) {
			return k.awsProfile
		}
	}
	return ""
}

// serverLogins are the AWS logins of found's AWS and Kubernetes servers.
func serverLogins(home string, found []foundServer, now time.Time) []serverLogin {
	c, err := awsconf.Load(home)
	if err != nil {
		return nil
	}
	var out []serverLogin
	for _, f := range found {
		spec, name, err := mcp.Instance(f.entry)
		if err != nil || f.own {
			continue
		}
		sl := serverLogin{name: name}
		profile := ""
		switch spec {
		case "aws":
			if f.ownKeys {
				sl.uses = "own keys"
				sl.says = "Signs in to AWS with keys of its own (in its settings)."
				out = append(out, sl)
				continue
			}
			profile = f.awsProfile
			if profile == "" {
				profile = "default"
			}
			sl.uses = profile
		case "k8s":
			sl.uses = f.kubeContext
			if profile = kubeProfile(home, f); profile == "" {
				out = append(out, sl) // not EKS, or its default profile: nothing to say
				continue
			}
		default:
			continue
		}
		sl.profiles = []string{profile}
		p, ok := c.Profile(profile)
		if !ok {
			sl.says = fmt.Sprintf("Signs in to AWS with profile %s, which isn't in ~/.aws (aws-profile lists them).", profile)
			out = append(out, sl)
			continue
		}
		who := "profile " + profile
		if p.Account != "" {
			who += " (account " + p.Account
			if p.Role != "" {
				who += " · " + p.Role
			}
			who += ")"
		}
		sl.says = "Signs in to AWS with " + who + "."
		if l, ok := c.LoginOf(profile); ok {
			sl.login = l.ID()
			s := awsconf.LoginState(home, l, now)
			switch {
			case s.Renews:
				sl.says += fmt.Sprintf(" SSO login %s, renewing itself.", l.ID())
			case s.Valid:
				sl.says += fmt.Sprintf(" SSO login %s until %s.", l.ID(), awsWhen(s.Expires, now))
			case s.LoggedIn:
				sl.says += fmt.Sprintf(" SSO login %s ran out %s.", l.ID(), awsWhen(s.Expires, now))
				sl.out = "aws-sso login " + l.ID()
			default:
				sl.says += fmt.Sprintf(" SSO login %s: not logged in.", l.ID())
				sl.out = "aws-sso login " + l.ID()
			}
		}
		out = append(out, sl)
	}
	return out
}

// withLogins puts each server's AWS login on its row. A server whose login
// ran out says so, whatever its registration says: it can't work until
// then (a running one answers "Unknown tool").
func withLogins(rows []ui.MCPServer, logins []serverLogin) {
	by := map[string]serverLogin{}
	for _, l := range logins {
		by[l.name] = l
	}
	for i := range rows {
		l, ok := by[rows[i].Name]
		if !ok {
			continue
		}
		rows[i].Login, rows[i].LoginOut, rows[i].Uses = l.says, l.out, l.uses
		if l.out != "" && rows[i].State == "failed" {
			rows[i].Detail = loginOutSays(l.out, rows[i].Detail)
		}
	}
}

// loginOutSays is a failure while the server's login ran out: the login,
// then what the server said.
func loginOutSays(cmd, detail string) string {
	s := "its AWS login ran out: run " + cmd + " (as you, here); the server comes back by itself."
	if detail != "" {
		s += " (" + detail + ")"
	}
	return s
}

// saveAWSServers leaves the user the index of their servers' AWS
// profiles, written as them.
func saveAWSServers(ctx context.Context, user string, logins []serverLogin) {
	idx := []awsServerUse{}
	for _, l := range logins {
		if len(l.profiles) > 0 {
			idx = append(idx, awsServerUse{Name: l.name, Profiles: l.profiles})
		}
	}
	b, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return
	}
	c := asUser(ctx, user, "sh", "-c", `umask 077 && mkdir -p "$HOME/.cache/yardo" && cat > "$HOME/`+awsServersCache+`.tmp" && mv -f "$HOME/`+awsServersCache+`.tmp" "$HOME/`+awsServersCache+`"`)
	c.Stdin = bytes.NewReader(append(b, '\n'))
	_ = c.Run()
}

// mcpLogins are user's servers' AWS logins, the index saved for them.
func mcpLogins(ctx context.Context, user string, found []foundServer) []serverLogin {
	ls := serverLogins(homeOf(user), found, time.Now())
	saveAWSServers(ctx, user, ls)
	return ls
}
