package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/awsconf"
)

// yardo --user U aws relogin (root; yardo-aws-login@U.service runs it when
// U's SSO cache changes; on a Mac, as the user, by launchd's
// dev.yardo.aws-login): the AWS and Kubernetes servers whose login is
// valid again restart, those that need it only. A refresh written from a
// working container (its login hadn't run out) restarts nothing.

// reloginWait lets a login finish writing the cache: it's written in bursts.
var reloginWait = 2 * time.Second

// reloginRestarts are the servers to restart: those on a login valid now
// that fail, or that started before the login's previous expiry, which has
// passed (they lived through it, and a running one stays broken). next are
// the expiries to keep for the next time.
func reloginRestarts(logins []serverLogin, states map[string]awsconf.State, prev map[string]time.Time,
	started map[string]time.Time, failing map[string]bool, now time.Time) (restart []string, next map[string]time.Time) {
	next = map[string]time.Time{}
	for id, s := range states {
		if s.LoggedIn && !s.Renews { // a renewing one's servers renew it too
			next[id] = s.Expires
		}
	}
	for _, l := range logins {
		if l.login == "" || !states[l.login].Valid || slices.Contains(restart, l.name) {
			continue
		}
		p := prev[l.login]
		t, running := started[l.name]
		if failing[l.name] || (running && !p.IsZero() && p.Before(now) && t.Before(p)) {
			restart = append(restart, l.name)
		}
	}
	return restart, next
}

// reloginFile keeps each login's last seen expiry, per user.
func (o *options) reloginFile(user string) string {
	return filepath.Join(o.state, "aws-logins", user+".json")
}

func (o *options) awsRelogin(ctx context.Context, stdout io.Writer, st *answers.Store) error {
	if os.Geteuid() != 0 && goos != "darwin" {
		return errors.New("yardo aws relogin is run by systemd, as root")
	}
	u, err := o.userFor(st)
	if err != nil {
		return err
	}
	a, _, err := st.Load(u)
	if err != nil {
		return err
	}
	a.User = u
	time.Sleep(reloginWait)
	home := homeOf(u)
	c, err := awsconf.Load(home)
	if err != nil {
		return err
	}
	now := time.Now()
	states := map[string]awsconf.State{}
	for _, l := range c.Logins() {
		states[l.ID()] = awsconf.LoginState(home, l, now)
	}
	prev := map[string]time.Time{}
	if b, err := os.ReadFile(o.reloginFile(u)); err == nil {
		_ = json.Unmarshal(b, &prev)
	}
	logins := mcpLogins(ctx, u, findMCP(ctx, u, o.mcpSpecs(ctx)))
	started := map[string]time.Time{}
	for _, ct := range mcpContainers(ctx, u) {
		if t, ok := started[ct.name]; !ok || ct.created.Before(t) {
			started[ct.name] = ct.created
		}
	}
	failing := map[string]bool{}
	sync, _ := o.mcpStatus(ctx, a)
	for n, s := range sync {
		failing[n] = s.state == "failed"
	}
	restart, next := reloginRestarts(logins, states, prev, started, failing, now)
	if b, err := json.Marshal(next); err == nil {
		p := o.reloginFile(u)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err == nil {
			_ = os.WriteFile(p+".tmp", b, 0o600)
			_ = os.Rename(p+".tmp", p)
		}
	}
	if len(restart) == 0 {
		return nil
	}
	fmt.Fprintf(stdout, "Logged in again: restarting %v\n", restart)
	cmd := mcpSyncCmd(ctx, o.share(), a, append([]string{"restart"}, restart...)...)
	cmd.Stdout, cmd.Stderr = stdout, stdout
	return cmd.Run()
}
