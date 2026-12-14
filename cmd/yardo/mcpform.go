package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// A server's settings are asked for in a form built from its spec: its
// KEY= lines the fields, the comment above each how to get it, its
// #KEY= ones behind Advanced; secrets without echo, and one set already
// kept unless typed over. Its file in the editor stays, for the rest.

// acronyms are the words a field's label keeps in capitals.
var acronyms = map[string]bool{"URL": true, "API": true, "ID": true, "AWS": true, "SSH": true, "MCP": true, "SQL": true,
	"DB": true, "HTTP": true, "HTTPS": true, "TLS": true, "SSL": true, "CA": true, "PAT": true, "DSN": true, "IP": true}

// fieldLabel is key in words, without its spec's prefix: JIRA_API_TOKEN
// of jira is "API token".
func fieldLabel(spec, key string) string {
	words := strings.Split(key, "_")
	if len(words) > 1 && strings.EqualFold(words[0], spec) {
		words = words[1:]
	}
	for n, w := range words {
		switch {
		case acronyms[w]:
		case n == 0:
			words[n] = w[:1] + strings.ToLower(w[1:])
		default:
			words[n] = strings.ToLower(w)
		}
	}
	return strings.Join(words, " ")
}

// helpLines are at most this many of a field's help.
const helpLines = 6

// mcpFields are spec's fields, with the values of env (its file now).
func mcpFields(s *mcp.Spec, env []byte) []*ui.Field {
	var out []*ui.Field
	field := func(key string, advanced bool) {
		help := strings.Split(strings.TrimSpace(s.Help[key]), "\n")
		if len(help) > helpLines {
			help = append(help[:helpLines-1], "… (the rest: Open its settings file)")
		}
		f := &ui.Field{Key: key, Label: fieldLabel(s.Name, key), Help: strings.Join(help, "\n"), Advanced: advanced,
			Secret: mcp.IsSecret(key), Required: slices.Contains(s.Required, key), URL: strings.HasSuffix(key, "_URL")}
		v := steps.EnvGet(env, key)
		if f.Secret {
			f.Kept = v != ""
		} else {
			f.Value = v
		}
		out = append(out, f)
	}
	for _, k := range s.Keys {
		field(k, false)
	}
	for _, k := range s.Optional {
		if !slices.Contains(s.Keys, k) {
			field(k, true)
		}
	}
	return out
}

// missing are the required fields left empty.
func missing(fields []*ui.Field) []string {
	var out []string
	for _, f := range fields {
		if f.Required && strings.TrimSpace(f.Value) == "" && !f.Kept {
			out = append(out, f.Label)
		}
	}
	return out
}

// mcpChanges are the fields' values that differ from env's: a secret
// left empty is kept, an advanced one never set stays commented out.
func mcpChanges(fields []*ui.Field, env []byte) [][2]string {
	var out [][2]string
	for _, f := range fields {
		v := strings.TrimSpace(f.Value)
		if f.Secret && v == "" || v == steps.EnvGet(env, f.Key) {
			continue
		}
		out = append(out, [2]string{f.Key, v})
	}
	return out
}

// Choices when required values are left empty.
const (
	fillInNow   = "Go back and fill them in"
	finishLater = "Save; finish later"
)

// askForm asks for server name's settings of spec s in a form; ok false:
// there's nothing to ask (no keys, or no env yet), its file opens instead.
// Esc keeps the file as it was.
func (k *asker) askForm(ctx context.Context, s *mcp.Spec, name string) (kv [][2]string, says string, ok bool, err error) {
	if s == nil || len(s.Keys)+len(s.Optional) == 0 {
		return nil, "", false, nil
	}
	env, err := k.readEnv(ctx, name)
	if err != nil {
		return nil, "", false, nil
	}
	fields := mcpFields(s, env)
	form := k.form
	if form == nil {
		form = ui.Form
	}
	intro := strings.TrimSpace(s.Description + "\n\nEsc leaves its settings as they were. For every option at once: Open its settings file, on its screen.")
	for {
		if err := form(name+": its settings", intro, fields); err != nil {
			return nil, "", false, err
		}
		miss := missing(fields)
		if len(miss) == 0 {
			break
		}
		choose := k.choose
		if choose == nil {
			choose = ui.Choose
		}
		pick, err := choose(fmt.Sprintf("%s: %s still empty. It won't register until filled in.", name, strings.Join(miss, ", ")), []string{fillInNow, finishLater}, fillInNow)
		if err != nil {
			return nil, "", false, err
		}
		if pick == finishLater {
			return mcpChanges(fields, env), fmt.Sprintf("○ %s: saved; %s still empty (Edit its settings to finish).", name, strings.Join(miss, ", ")), true, nil
		}
	}
	return mcpChanges(fields, env), fmt.Sprintf("✓ %s: settings saved.", name), true, nil
}

// configure asks for server name's settings: a picker (an AWS profile, a
// Kubernetes context), else the form; ok false: its file opens instead.
func (k *asker) configure(ctx context.Context, s *mcp.Spec, spec, name string) ([][2]string, string, bool, error) {
	env, says, ok, err := k.askPick(ctx, spec, name)
	if err != nil || ok {
		return env, says, ok, err
	}
	return k.askForm(ctx, s, name)
}

// readEnv is server name's env file.
func (k *asker) readEnv(ctx context.Context, name string) ([]byte, error) {
	if k.envRead != nil {
		return k.envRead(name)
	}
	return steps.UserCommand(ctx, mcpOwner(k.a.User), "cat", filepath.Join(homeOf(k.a.User), ".mcp", name, "env")).Output()
}
