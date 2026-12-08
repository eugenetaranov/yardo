package steps

import (
	"errors"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

func TestAgentSafe(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "sh" && (strings.HasSuffix(c.Args[1], " claude") || strings.HasSuffix(c.Args[1], " codex")) {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	e := testEnv(t, x)
	put(t, e.Path("~/.claude/settings.json"), `{"env": {"FOO": "1"}, "permissions": {"deny": ["Bash(rm -rf /:*)"]}}`)
	put(t, e.Path("~/.codex/config.toml"), "model = \"o4\"\napproval_policy = \"never\"\n\n[mcp_servers.mcpjungle]\nurl = \"x\"\n")
	put(t, e.Path("~/.claude/CLAUDE.md"), "# This machine\n")
	st := step(t, catalog.Step{Type: "go:agentsafe"})
	if check(t, e, st) {
		t.Fatal("Check = true before Apply")
	}
	apply(t, e, st)
	cs := read(t, e.Path("~/.claude/settings.json"))
	for _, want := range []string{`"FOO": "1"`, `"Bash(rm -rf /:*)"`, `"Bash(git push --force:*)"`, `"Read(~/.mcp/**)"`, `"Bash(sudo:*)"`, `"Read(~/.aws/**)"`, `"Read(~/.kube/**)"`, `"Read(~/.git-credentials)"`,
		`"attribution": {`, `"commit": ""`, `"pr": ""`} {
		if !strings.Contains(cs, want) {
			t.Errorf("settings.json lacks %s:\n%s", want, cs)
		}
	}
	if got := read(t, e.Path("~/.codex/config.toml")); got != "sandbox_mode = \"workspace-write\"\nmodel = \"o4\"\napproval_policy = \"on-request\"\n\n[mcp_servers.mcpjungle]\nurl = \"x\"\n" {
		t.Errorf("config.toml = %q", got)
	}
	md := read(t, e.Path("~/.claude/CLAUDE.md"))
	if !strings.HasPrefix(md, "# This machine\n\n"+pushBegin) || !strings.HasSuffix(md, pushEnd+"\n") {
		t.Errorf("CLAUDE.md = %q", md)
	}
	// MCP servers first, the CLI a fallback that's said.
	for _, want := range []string{"## MCP servers", "use its tools first, not the CLI", "say so in the answer", "aws___run_script"} {
		if !strings.Contains(md, want) {
			t.Errorf("CLAUDE.md lacks %q", want)
		}
	}
	if got := read(t, e.Path("~/.codex/AGENTS.md")); got != pushing {
		t.Errorf("AGENTS.md = %q", got)
	}
	if !check(t, e, st) {
		t.Error("Check = false after Apply")
	}
	// The section is refreshed in place, not added twice.
	put(t, e.Path("~/.claude/CLAUDE.md"), "# This machine\n\n"+pushBegin+"\nold\n"+pushEnd+"\nmine\n")
	apply(t, e, st)
	if got := read(t, e.Path("~/.claude/CLAUDE.md")); got != "# This machine\n\n"+pushing+"mine\n" {
		t.Errorf("refreshed CLAUDE.md = %q", got)
	}
}

// Attribution is turned off over a value the user had, keeping its other
// keys; a settings file already right is left as it is.
func TestClaudeNoAttribution(t *testing.T) {
	b, changed, err := claudeDeny([]byte(`{"attribution": {"commit": "🤖 by Claude", "sessionUrl": false}}`))
	if err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	for _, want := range []string{`"commit": ""`, `"pr": ""`, `"sessionUrl": false`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("lacks %s:\n%s", want, b)
		}
	}
	if _, changed, _ := claudeDeny(b); changed {
		t.Error("a second merge changed it again")
	}
	if !strings.Contains(pushing, "Co-authored-by") {
		t.Error("the notes don't say no agent trailer")
	}
}

// OpenCode gets the same commands and credentials denied, merged into its
// own rules; a rule that was one action stays that action for the rest.
func TestAgentSafeOpenCode(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "sh" && strings.HasSuffix(c.Args[1], " opencode") {
			return nil, nil
		}
		return nil, errors.New("no")
	}}
	e := testEnv(t, x)
	put(t, e.Path(openCodeConfig), `{"model": "m", "permission": {"edit": "ask", "bash": "allow"}}`)
	st := step(t, catalog.Step{Type: "go:agentsafe"})
	if check(t, e, st) {
		t.Fatal("Check = true before Apply")
	}
	apply(t, e, st)
	oc := read(t, e.Path(openCodeConfig))
	for _, want := range []string{`"model": "m"`, `"edit": "ask"`, `"*": "allow"`, `"git push --force*": "deny"`, `"sudo *": "deny"`,
		`"external_directory": {`, `"~/.ssh/**": "deny"`, `"~/.mcp/**": "deny"`, `"~/.config/yardo/agent.env": "deny"`} {
		if !strings.Contains(oc, want) {
			t.Errorf("opencode.json lacks %s:\n%s", want, oc)
		}
	}
	if got := read(t, e.Path(openCodeNotes)); got != pushing {
		t.Errorf("AGENTS.md = %q", got)
	}
	if !check(t, e, st) {
		t.Error("Check = false after Apply")
	}
	if _, changed, err := openCodeSafe([]byte("// mine\n{}")); err == nil || changed {
		t.Errorf("JSONC: changed %v, err %v", changed, err)
	}
}
