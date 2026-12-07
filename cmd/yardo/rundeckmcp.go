package main

import (
	"context"
	"fmt"
	"slices"
)

// The Rundeck MCP server (Rundeck's own, rundeck/mcp) calls Rundeck's API
// at version 59, which Rundeck 6.1 brought: an older Rundeck answers every
// call with 400. Adding or editing it picks the Rundeck's major version,
// whose API version goes in its env; its settings (the URL and the token)
// open after.

// rundeckVersions are the majors offered, newest first, each with the
// newest API version all its releases have (4.0.0 has 41, 5.0.0 46, 6.0.0
// 58; 6.1.0 59).
var rundeckVersions = [][2]string{
	{"6.1 or newer", "59"},
	{"6.0", "58"},
	{"5.x", "46"},
	{"4.x", "41"},
}

// askRundeck picks the Rundeck's version and sets the API version the
// server calls in name's env.
func (k *asker) askRundeck(ctx context.Context, name string) error {
	opts := make([]string, len(rundeckVersions))
	for i, v := range rundeckVersions {
		opts[i] = fmt.Sprintf("Rundeck %s  ·  API %s", v[0], v[1])
	}
	pick, err := k.chooseOne(name+": your Rundeck's version (Rundeck's footer, or System › System Report)", opts, opts[0])
	if err != nil {
		return err
	}
	v := rundeckVersions[slices.Index(opts, pick)]
	if err := k.setEnv(ctx, name, [][2]string{{"RUNDECK_API_VERSION", v[1]}}); err != nil {
		return err
	}
	fmt.Fprintf(k.out, "%s calls Rundeck's API version %s (Rundeck %s). Its URL and token next.\n", name, v[1], v[0])
	return nil
}
