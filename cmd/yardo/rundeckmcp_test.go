package main

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// Editing a Rundeck server picks its Rundeck's version, whose API version
// goes in its env, then opens its settings (the URL and the token).
func TestMCPDoRundeck(t *testing.T) {
	specs := map[string]*mcp.Spec{"rundeck": {Keys: []string{"RUNDECK_URL", "RUNDECK_TOKEN", "RUNDECK_API_VERSION"}}}
	var set [][2]string
	var edited []string
	k := &asker{a: &answers.Answers{User: "ada", MCPServers: []string{"rundeck"}}, out: io.Discard,
		edit: func(n string) (bool, error) { edited = append(edited, n); return true, nil },
		choose: func(_ string, opts []string, _ string) (string, error) {
			for _, o := range opts {
				if strings.HasPrefix(o, "Rundeck 4.x") {
					return o, nil
				}
			}
			t.Fatalf("no 4.x in %v", opts)
			return "", nil
		},
		mcpEnv: func(n string, kv [][2]string) error { set = append(set, kv...); return nil }}
	out, err := k.mcpDo(context.Background(), ui.MCPAct{Do: "edit", Entry: "rundeck"}, specs)
	if err != nil || out.sync != "rundeck" || len(edited) != 1 {
		t.Errorf("edit: %+v %v, edited %v", out, err, edited)
	}
	if len(set) != 1 || set[0] != [2]string{"RUNDECK_API_VERSION", "41"} {
		t.Errorf("set %v", set)
	}
}
