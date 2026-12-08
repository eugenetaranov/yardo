package steps

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"gopkg.in/yaml.v3"
)

// The gateway in OpenCode (~/.config/opencode/opencode.json, "mcp.servers") and
// Goose (~/.config/goose/config.yaml, "extensions"), each file's other
// settings kept.
const (
	openCodeConfig = "~/.config/opencode/opencode.json"
	gooseConfig    = "~/.config/goose/config.yaml"
)

func readOrEmpty(e *Env, p string) ([]byte, error) {
	b, err := os.ReadFile(e.Path(p))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// openCodeJSON reads an OpenCode config (none: an empty one with the
// schema), for what.
func openCodeJSON(cur []byte, what string) (map[string]any, error) {
	doc := map[string]any{}
	if len(bytes.TrimSpace(cur)) == 0 {
		doc["$schema"] = "https://opencode.ai/config.json"
		return doc, nil
	}
	if err := json.Unmarshal(cur, &doc); err != nil {
		return nil, fmt.Errorf("%s isn't plain JSON (comments?): %s yourself: %w", openCodeConfig, what, err)
	}
	return doc, nil
}

// openCodeWired returns OpenCode's config with the mcpjungle remote server
// in mcp.servers at url, sending hdr (none: no headers), and whether that
// changes it. The older form's mcp.mcpjungle (OpenCode before 1.14) goes.
func openCodeWired(cur []byte, url string, hdr map[string]string) ([]byte, bool, error) {
	doc, err := openCodeJSON(cur, "add the mcpjungle server")
	if err != nil {
		return nil, false, err
	}
	m, _ := doc["mcp"].(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	servers, _ := m["servers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	_, old := m["mcpjungle"]
	if s, _ := servers["mcpjungle"].(map[string]any); !old && s != nil && s["url"] == url && sameHeaders(s["headers"], hdr) && s["disabled"] != true {
		return cur, false, nil
	}
	want := map[string]any{"type": "remote", "url": url}
	if len(hdr) > 0 {
		h := map[string]any{}
		for k, v := range hdr {
			h[k] = v
		}
		want["headers"] = h
	}
	delete(m, "mcpjungle")
	servers["mcpjungle"] = want
	m["servers"] = servers
	doc["mcp"] = m
	b, err := json.MarshalIndent(doc, "", "  ")
	return append(b, '\n'), true, err
}

// gooseWired returns Goose's config with the mcpjungle extension at url,
// sending hdr, and whether that changes it. It edits the YAML tree, so
// comments and the order of the rest stay.
func gooseWired(cur []byte, url string, hdr map[string]string) ([]byte, bool, error) {
	var doc yaml.Node
	if len(bytes.TrimSpace(cur)) > 0 {
		if err := yaml.Unmarshal(cur, &doc); err != nil {
			return nil, false, fmt.Errorf("%s: %w", gooseConfig, err)
		}
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, false, fmt.Errorf("%s: not a mapping", gooseConfig)
	}
	exts := mapGet(root, "extensions")
	if exts == nil || exts.Kind != yaml.MappingNode {
		exts = &yaml.Node{Kind: yaml.MappingNode}
		mapSet(root, "extensions", exts)
	}
	if ext := mapGet(exts, "mcpjungle"); ext != nil {
		var got struct {
			Headers map[string]string `yaml:"headers"`
		}
		if uri := mapGet(ext, "uri"); uri != nil && uri.Value == url && ext.Decode(&got) == nil && sameHeaders(got.Headers, hdr) {
			return cur, false, nil
		}
	}
	want := map[string]any{
		"enabled": true, "name": "mcpjungle", "type": "streamable_http", "uri": url, "timeout": 300,
		"description": "MCPJungle gateway (yardo): every MCP server registered in it",
	}
	if len(hdr) > 0 {
		want["headers"] = hdr
	}
	var ext yaml.Node
	if err := ext.Encode(want); err != nil {
		return nil, false, err
	}
	mapSet(exts, "mcpjungle", &ext)
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, false, err
	}
	return out.Bytes(), true, enc.Close()
}

func mapGet(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func mapSet(m *yaml.Node, key string, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = v
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
}

// writeAgentConfig writes an agent's config file as the user's, keeping
// its mode.
func writeAgentConfig(e *Env, p string, b []byte) error {
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(e.Path(p)); err == nil {
		mode = fi.Mode().Perm()
	}
	dir := p[:len(p)-len("/"+lastElem(p))]
	if err := (mcpWireStep{}).userDir(e, "~/.config"); err != nil {
		return err
	}
	if err := (mcpWireStep{}).userDir(e, dir); err != nil {
		return err
	}
	if err := writeFile(e.Path(p), b, mode); err != nil {
		return err
	}
	return e.chown(e.Path(p), e.UID, e.GID)
}

func lastElem(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}

// sameHeaders reports whether a config's headers (a JSON or YAML map, or
// nothing) are exactly want.
func sameHeaders(got any, want map[string]string) bool {
	m := map[string]string{}
	switch g := got.(type) {
	case map[string]string:
		m = g
	case map[string]any:
		for k, v := range g {
			s, ok := v.(string)
			if !ok {
				return false
			}
			m[k] = s
		}
	case nil:
	default:
		return false
	}
	if len(m) != len(want) {
		return false
	}
	for k, v := range want {
		if m[k] != v {
			return false
		}
	}
	return true
}
