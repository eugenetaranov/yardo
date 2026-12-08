package steps

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// launchdExec answers launchctl print with state (none: not loaded).
func launchdExec(state *string) *fakeExec {
	return &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "launchctl" && c.Args[0] == "print" {
			if *state == "" {
				return nil, errors.New("Could not find service")
			}
			return []byte("gui/501/dev.yardo.mcpjungle = {\n\tactive count = 1\n\tstate = " + *state + "\n}\n"), nil
		}
		return nil, nil
	}}
}

func macEnv(t *testing.T, x *fakeExec) *Env {
	e := testEnv(t, x)
	e.OS, e.Home, e.User, e.UID = "darwin", "/Users/ada", "ada", 501
	return e
}

func TestMacGateway(t *testing.T) {
	state := ""
	x := launchdExec(&state)
	e := macEnv(t, x)
	st := step(t, catalog.Step{Type: "go:mcpjungle_unit"})
	if done, _ := st.Check(context.Background(), e); done {
		t.Error("check passed with no agent")
	}
	apply(t, e, st)
	got := strings.Join(x.commands(), "\n")
	for _, want := range []string{"launchctl bootstrap gui/501 /Users/ada/Library/LaunchAgents/dev.yardo.mcpjungle.plist",
		"launchctl kickstart gui/501/dev.yardo.mcpjungle"} {
		if !strings.Contains(got, want) {
			t.Errorf("ran no %q:\n%s", want, got)
		}
	}
	for _, c := range x.ran {
		if !c.AsUser {
			t.Errorf("%s %v not as the user", c.Name, c.Args)
		}
	}
	plist := read(t, e.Path("/Users/ada/Library/LaunchAgents/dev.yardo.mcpjungle.plist"))
	for _, want := range []string{"<string>/Users/ada/.local/bin/mcpjungle</string>", "<string>--host=127.0.0.1</string>", "<string>8080</string>",
		"<string>/Users/ada/.mcp/mcpjungle.db</string>", "<key>SERVER_MODE</key>\n\t\t<string>development</string>", "<key>KeepAlive</key>",
		"/Users/ada/.orbstack/bin", "<string>/Users/ada/Library/Logs/yardo-mcpjungle.log</string>"} {
		if !strings.Contains(plist, want) {
			t.Errorf("plist has no %q:\n%s", want, plist)
		}
	}
	// mcp-sync's settings: the port, in the home (no /etc on a Mac).
	if env := read(t, e.Path("/Users/ada/.config/yardo/mcpjungle/ada.env")); !strings.Contains(env, "MCP_PORT=8080\n") || !strings.Contains(env, "MCP_HOST=127.0.0.1\n") {
		t.Errorf("env = %q", env)
	}
	if fi, err := os.Stat(e.Path("/Users/ada/.mcp")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("~/.mcp: %v %v", fi, err)
	}

	state = "running"
	if done, _ := st.Check(context.Background(), e); !done {
		t.Error("check failed with the agent running")
	}
	if down, _ := new(mcpUnitStep).Down(context.Background(), e); down {
		t.Error("running, but down")
	}
	state = "not running"
	if done, _ := st.Check(context.Background(), e); done {
		t.Error("check passed with the gateway stopped")
	}
	// Loaded, the plist unchanged: only started.
	x.ran = nil
	apply(t, e, st)
	if got := strings.Join(x.commands(), "\n"); strings.Contains(got, "bootstrap") || strings.Contains(got, "bootout") || !strings.Contains(got, "kickstart") {
		t.Errorf("ran:\n%s", got)
	}
}

func TestMacMCPFiles(t *testing.T) {
	e := macEnv(t, &fakeExec{})
	if got := (mcpFilesStep{}).Plan(e)[1].Target; got != "/Users/ada/.local/bin/mcp-sync" {
		t.Errorf("mcp-sync goes to %s", got)
	}
	if MCPUser(e) != "ada" || mcpjungleBin(e) != "/Users/ada/.local/bin/mcpjungle" {
		t.Errorf("user %s, bin %s", MCPUser(e), mcpjungleBin(e))
	}
}

func TestMacAWSLoginWatch(t *testing.T) {
	state := ""
	x := launchdExec(&state)
	e := macEnv(t, x)
	if err := ensureAWSLogin(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	plist := read(t, e.Path("/Users/ada/Library/LaunchAgents/dev.yardo.aws-login.plist"))
	if !strings.Contains(plist, "<key>WatchPaths</key>") || !strings.Contains(plist, "<string>/Users/ada/.aws/") ||
		!strings.Contains(plist, "<string>relogin</string>") || strings.Contains(plist, "KeepAlive") {
		t.Errorf("plist:\n%s", plist)
	}
	if got := strings.Join(x.commands(), "\n"); !strings.Contains(got, "bootstrap") || strings.Contains(got, "kickstart") || strings.Contains(got, "systemctl") {
		t.Errorf("ran:\n%s", got)
	}
	state = "not running"
	if !awsLoginThere(context.Background(), e) {
		t.Error("a loaded watch isn't there")
	}
}
