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
