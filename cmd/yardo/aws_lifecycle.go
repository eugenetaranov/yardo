package main

import (
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/eugenetaranov/yardo/internal/awsconf"
)

func profileImpact(name string) string {
	if name == "default" {
		return "Commands without an explicit profile may use other credentials or stop working. "
	}
	if os.Getenv("AWS_PROFILE") == name || os.Getenv("AWS_DEFAULT_PROFILE") == name {
		return "This shell will still point to this profile. "
	}
	return ""
}

func (e *awsEnv) profileToggle(name string, disable, yes bool) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	action, desc, names := "Enable", "Restore this profile in the local AWS CLI files.", c.DisabledProfiles()
	if disable {
		action, desc, names = "Disable", "Comment out the local profile and credentials. Existing sessions and AWS permissions remain active.", profileNames(c)
	}
	if name, err = e.need(name, "a profile name", action+" which profile", names); err != nil {
		return err
	}
	if !slices.Contains(names, name) {
		return fmt.Errorf("no profile named %s to %s", name, action)
	}
	if err := c.SetDisabled(name, disable); err != nil {
		return err
	}
	if disable {
		desc = profileImpact(name) + desc
		e.usedBy(name)
	}
	if !yes {
		if !e.tty {
			return fmt.Errorf("%s %s in a terminal or add --yes", action, name)
		}
		ok, err := asked(e.ask.Confirm(action+" "+name+"?", desc, false))
		if err != nil {
			return err
		}
		if !ok {
			return errAWSCancelled
		}
	}
	baks, err := c.Save(true)
	if err != nil {
		return err
	}
	e.say("%sd %s.%s", action, name, backupsSay(baks))
	return nil
}

// Resolve the selected profile before looking at session names. A profile
// and an unrelated SSO session may have the same name.
func (e *awsEnv) profileLogin(ctx context.Context, c *awsconf.Config, name string) error {
	l, ok := c.LoginOf(name)
	if !ok {
		return fmt.Errorf("%s does not use AWS SSO", name)
	}
	return e.login(ctx, c, l)
}

func (e *awsEnv) manageProfile(ctx context.Context, name string) error {
	c, err := e.load()
	if err != nil {
		return err
	}
	if !c.Has(name) {
		return fmt.Errorf("no AWS profile %s", name)
	}
	const (
		identity = "Check identity"
		edit     = "Edit profile"
		login    = "Log in with SSO"
		disable  = "Disable profile"
		enable   = "Enable profile"
		remove   = "Delete profile"
	)
	title := name + " · disabled"
	actions := []string{enable, remove}
	if p, ok := c.Profile(name); ok {
		title = e.profileRow(c, p)
		actions = []string{edit, identity}
		if _, ok := c.LoginOf(name); ok {
			actions = append([]string{login}, actions...)
		}
		actions = append(actions, disable, remove)
	}
	action, err := e.need("", "an action", title, append(actions, "Back"))
	if err != nil {
		return err
	}
	switch action {
	case identity:
		return e.whoami(ctx, name, e.out)
	case edit:
		return e.profileEdit(ctx, name, "", "")
	case login:
		return e.profileLogin(ctx, c, name)
	case disable, enable:
		return e.profileToggle(name, action == disable, false)
	case remove:
		return e.profileRm(name, false)
	default:
		return errAWSCancelled
	}
}
