package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAWSToggle(t *testing.T) {
	e, _, _, _ := awsTestEnv(t, twoProfiles, "", false, true, true)
	run := func(args ...string) error {
		return e.run(context.Background(), append([]string{"profile"}, args...), &bytes.Buffer{})
	}
	for _, verb := range []string{"disable", "delete"} {
		if err := run(verb, "prod", "--yes"); err == nil || !strings.Contains(err.Error(), "dev") {
			t.Fatalf("%s: %v", verb, err)
		}
	}
	if err := run("disable", "dev"); !errors.Is(err, errAWSCancelled) {
		t.Fatal(err)
	}
	if err := run("disable", "dev"); err != nil {
		t.Fatal(err)
	}
	if err := run("use", "dev"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatal(err)
	}
	if err := run("enable", "dev"); err != nil {
		t.Fatal(err)
	}
	if readAWS(t, e, "config") != twoProfiles {
		t.Fatal("profile changed")
	}
}

func TestDisabledProfileDeletion(t *testing.T) {
	e, _, _, _ := awsTestEnv(t, "[profile --yes]\nregion = east\n", "", true, true)
	for _, verb := range []string{"disable", "delete"} {
		if err := e.run(context.Background(), []string{"profile", verb, "--", "--yes"}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	if readAWS(t, e, "config") != "" {
		t.Fatal("disabled profile still present")
	}
}

func TestAWSManageSelected(t *testing.T) {
	e, _, _, _ := awsTestEnv(t, "[profile first]\nregion = west\n[profile second]\nregion = east\n", "",
		"Edit profile", editRegion, "eu-west-2", "Disable profile", true, "Enable profile", true, "Delete profile", true)
	manage := func() {
		if err := e.run(context.Background(), []string{"profile", "manage", "--", "second"}, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	manage()
	if !strings.Contains(readAWS(t, e, "config"), "[profile second]\nregion = eu-west-2") {
		t.Fatal("wrong profile edited")
	}
	manage()
	c, _ := e.load()
	if _, ok := c.Profile("second"); ok {
		t.Fatal("still active")
	}
	manage()
	c, _ = e.load()
	if _, ok := c.Profile("second"); !ok {
		t.Fatal("still disabled")
	}
	manage()
	if readAWS(t, e, "config") != "[profile first]\nregion = west\n" {
		t.Fatal("wrong remaining profile")
	}
}

func TestAWSManageLoginUsesSelectedSession(t *testing.T) {
	e, _, f, _ := awsTestEnv(t, twoProfiles+"[sso-session prod]\nsso_region = eu-west-1\n", "", "Log in with SSO")
	if err := e.manageProfile(context.Background(), "prod"); err != nil {
		t.Fatal(err)
	}
	if len(f.ran) != 1 || !strings.Contains(strings.Join(f.ran[0], " "), "--sso-session acme") {
		t.Fatalf("%v", f.ran)
	}
}

func TestAWSProfileDirectActions(t *testing.T) {
	e, _, f, _ := awsTestEnv(t, twoProfiles+"[sso-session prod]\nsso_region = eu-west-1\n", "")
	f.replies["sts get-caller-identity"] = `{"Account": "111111111111", "Arn": "arn:aws:sts::111111111111:assumed-role/example/me"}`
	var out bytes.Buffer
	for _, action := range []string{"login", "identity"} {
		if err := e.run(context.Background(), []string{"profile", action, "--", "prod"}, &out); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(strings.Join(f.ran[0], " "), "--sso-session acme") || !strings.Contains(out.String(), "prod: account 111111111111") {
		t.Fatalf("%v %s", f.ran, out.String())
	}
}
