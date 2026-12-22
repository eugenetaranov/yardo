package main

import (
	"strings"
	"testing"
	"time"

	"github.com/eugenetaranov/yardo/internal/awsconf"
)

// After a login, only the servers that lived through its expiry (or fail)
// restart; a refresh from a working container restarts nothing.
func TestReloginRestarts(t *testing.T) {
	now := testNow
	logins := []serverLogin{
		{name: "aws-prod", login: "acme"}, {name: "k8s-prod", login: "acme"},
		{name: "aws-old", login: "old"}, {name: "aws-keys"}, {name: "github"},
	}
	valid := awsconf.State{LoggedIn: true, Valid: true, Expires: now.Add(8 * time.Hour)}
	states := map[string]awsconf.State{"acme": valid, "old": valid}

	// A refresh: acme's previous expiry hasn't passed; nothing fails.
	prev := map[string]time.Time{"acme": now.Add(10 * time.Minute), "old": now.Add(time.Hour)}
	started := map[string]time.Time{"aws-prod": now.Add(-3 * time.Hour), "k8s-prod": now.Add(-3 * time.Hour), "aws-old": now.Add(-time.Hour)}
	if r, next := reloginRestarts(logins, states, prev, started, nil, now); len(r) != 0 || !next["acme"].Equal(valid.Expires) {
		t.Errorf("refresh restarts %v, next %v", r, next)
	}

	// acme ran out an hour ago, then a login: its two servers, started
	// before, restart; old's (its expiry ahead) doesn't.
	prev["acme"] = now.Add(-time.Hour)
	if r, _ := reloginRestarts(logins, states, prev, started, nil, now); strings.Join(r, ",") != "aws-prod,k8s-prod" {
		t.Errorf("after expiry restarts %v", r)
	}

	// One started after the expiry (failing at its start) restarts for
	// failing; a failing server on a login still run out doesn't.
	started["aws-prod"] = now.Add(-30 * time.Minute)
	states["old"] = awsconf.State{LoggedIn: true, Expires: now.Add(-time.Minute)}
	r, _ := reloginRestarts(logins, states, prev, started, map[string]bool{"aws-prod": true, "aws-old": true, "github": true}, now)
	if strings.Join(r, ",") != "aws-prod,k8s-prod" {
		t.Errorf("failing restarts %v", r)
	}

	// A renewing login's token runs out hourly and its servers renew it:
	// its expiry isn't kept, so living through one restarts nothing.
	states = map[string]awsconf.State{"acme": {LoggedIn: true, Valid: true, Renews: true, Expires: now.Add(-2 * time.Hour)}}
	r, next := reloginRestarts(logins, states, map[string]time.Time{}, started, nil, now)
	if len(r) != 0 || len(next) != 0 {
		t.Errorf("renewing restarts %v, next %v", r, next)
	}
}
