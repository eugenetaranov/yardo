package main

import (
	"fmt"
	"os"
	"slices"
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
