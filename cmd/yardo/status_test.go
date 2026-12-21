package main

import (
	"bytes"
	"testing"
)

// Registering says each server as it's done, two spaces in; up to date
// ones are left out, a line split across writes comes out whole.
func TestIndented(t *testing.T) {
	var b bytes.Buffer
	d := &indented{w: &b}
	for _, s := range []string{"aws-prod: up to date\naws-dev: regis", "tered\njira: waiting for credentials\n"} {
		if _, err := d.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := b.String(), "  aws-dev: registered\n  jira: waiting for credentials\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
