// Package mcp reads the MCP server specs yardo offers (the shell
// files mcp-sync uses: DESCRIPTION, IMAGE or URL, REQUIRED, and a
// skeleton() that prints the env file template).
package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/eugenetaranov/yardo/internal/paths"
)

// Spec is one MCP server.
type Spec struct {
	Name, Description, Image, URL string
	Required                      []string
	// Keys are the skeleton's active KEY= lines; Optional its commented
	// #KEY= ones. Defaults has a value the skeleton sets.
	Keys, Optional []string
	Defaults       map[string]string
	// Help is the comment right above a KEY= line (how to get its value),
	// without the "# ".
	Help map[string]string
	// Skeleton is the env file a new server starts with.
	Skeleton string
	// Designs: it writes to the user's ~/designs (MOUNT_DESIGNS=1), which
	// yardo makes.
	Designs bool
	// AWS: it reads the user's ~/.aws (MOUNT_AWS=1), its SSO cache
	// writable, which yardo makes.
	AWS bool
}

// Dirs are where the specs are, first match wins: the installed catalog,
// then the copies yardo ships (tack-roles', then yardo's own).
func Dirs(share string) []string {
	return []string{paths.Here.MCPCatalog, filepath.Join(share, "mcp-catalog"), filepath.Join(share, "conf", "mcp-catalog")}
}

// Names lists every spec name in dirs, sorted.
func Names(dirs []string) []string {
	seen := map[string]bool{}
	for _, d := range dirs {
		m, _ := filepath.Glob(filepath.Join(d, "*.spec"))
		for _, f := range m {
			seen[strings.TrimSuffix(filepath.Base(f), ".spec")] = true
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// readerCmd is bash running script with nothing of the caller's: an empty
// environment, from /, and, when yardo is root, as nobody. A spec is shell,
// and one a team ships (or that came from elsewhere) is code yardo didn't
// write: reading its fields mustn't run it as root, nor hand it the
// caller's secrets.
func readerCmd(ctx context.Context, script string) (*exec.Cmd, error) {
	args := []string{"bash", "-c", script}
	if os.Geteuid() == 0 {
		sp, err := exec.LookPath("setpriv")
		if err != nil {
			return nil, errors.New("setpriv is missing: not reading a spec as root")
		}
		args = append([]string{sp, "--reuid=65534", "--regid=65534", "--clear-groups", "--no-new-privs"}, args...)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.Dir = "/"
	return cmd, nil
}

// Load reads spec name from the first dir that has it (bash sources it,
// through readerCmd).
func Load(ctx context.Context, dirs []string, name string) (*Spec, error) {
	path := ""
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, name+".spec")); err == nil {
			path = filepath.Join(d, name+".spec")
			break
		}
	}
	if path == "" {
		return nil, fmt.Errorf("no MCP spec %q", name)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	const script = `set -eu
eval "$(cat)"
printf '%s\0%s\0%s\0%s\0%s\0%s\0' "${DESCRIPTION:-}" "${IMAGE:-}" "${URL:-}" "${REQUIRED:-}" "${MOUNT_DESIGNS:-}" "${MOUNT_AWS:-}"
skeleton 2>/dev/null || true`
	cmd, err := readerCmd(ctx, script)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	cmd.Stdin = bytes.NewReader(b)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	f := strings.SplitN(string(out), "\x00", 7)
	if len(f) < 7 {
		return nil, fmt.Errorf("%s: unreadable", path)
	}
	s := &Spec{Name: name, Description: f[0], Image: f[1], URL: f[2], Required: strings.Fields(f[3]), Designs: f[4] == "1", AWS: f[5] == "1", Defaults: map[string]string{}, Help: map[string]string{}, Skeleton: f[6]}
	var comment []string // the comment lines since the last other line
	for _, line := range strings.Split(f[6], "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := strings.Cut(line, "=")
		if opt, isOpt := strings.CutPrefix(k, "#"); ok && isOpt && validKey(opt) {
			s.Optional = append(s.Optional, opt)
			comment = nil
			continue
		}
		if c, isComment := strings.CutPrefix(line, "#"); isComment {
			comment = append(comment, strings.TrimPrefix(c, " "))
			continue
		}
		if ok && validKey(k) {
			s.Keys = append(s.Keys, k)
			if v != "" {
				s.Defaults[k] = v
			}
			if len(comment) > 0 {
				s.Help[k] = strings.Join(comment, "\n")
			}
		}
		comment = nil
	}
	return s, nil
}

func validKey(k string) bool {
	if k == "" || k[0] < 'A' || k[0] > 'Z' {
		return false
	}
	for _, c := range k {
		if c != '_' && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// IsSecret says whether a key holds a secret (read without echo).
func IsSecret(k string) bool {
	return k == "DATABASE_URI" || strings.HasSuffix(k, "_PASS") ||
		strings.Contains(k, "TOKEN") || strings.Contains(k, "SECRET") || strings.Contains(k, "PASSWORD") ||
		strings.HasSuffix(k, "_KEY") || strings.HasSuffix(k, "_KEY_ID") || strings.Contains(k, "APIKEY")
}

// Instance splits a picked server into its spec and its name. "grafana" is
// the catalog's Grafana (spec and name grafana); "grafana:prod" is another
// one of the same spec, named grafana-prod: its ~/.mcp directory, the
// gateway's server name and its tools' prefix (grafana-prod__<tool>).
func Instance(entry string) (spec, name string, err error) {
	spec, label, ok := strings.Cut(entry, ":")
	if !ValidName(spec) {
		return "", "", fmt.Errorf("%q: not an MCP server", entry)
	}
	if !ok {
		return spec, spec, nil
	}
	if !ValidLabel(label) {
		return "", "", fmt.Errorf("%q: name it with lowercase letters, digits and '-' (e.g. %s:prod)", entry, spec)
	}
	return spec, fmt.Sprintf("%s-%s", spec, label), nil
}

// ValidLabel says whether l can name another instance of a server: short,
// lowercase letters, digits and inner dashes.
func ValidLabel(l string) bool {
	if l == "" || len(l) > 24 || l[0] == '-' || l[len(l)-1] == '-' || strings.Contains(l, "--") {
		return false
	}
	for _, c := range l {
		if c != '-' && (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// Label is an account's name (an AWS profile, a Kubernetes context) as a
// server's label: lowercase, '-' for the rest, an EKS context's cluster
// alone (arn:…:cluster/staging is staging); "" when nothing is left.
func Label(account string) string {
	if i := strings.LastIndex(account, "/"); i >= 0 {
		account = account[i+1:]
	}
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(account) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(c)
			dash = false
			continue
		}
		dash = true
	}
	l := b.String()
	if len(l) > 24 {
		l = strings.TrimRight(l[:24], "-")
	}
	if !ValidLabel(l) {
		return ""
	}
	return l
}

// ValidName says whether n is a server's name, as mcp-sync takes them: a
// directory in ~/.mcp, never a path.
func ValidName(n string) bool {
	if n == "" || len(n) > 40 || n[0] == '.' || n[0] == '-' || strings.Contains(n, "..") || strings.Contains(n, "__") {
		return false
	}
	for _, c := range n {
		if c != '.' && c != '_' && c != '-' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// EntryFor is the entry for a new server of spec, named typed: "jira"
// (the catalog's), or "work" or "jira-work" for another one (jira:work);
// or why it can't be. isSpec says which names are the catalog's, taken
// which servers there are.
func EntryFor(spec, typed string, isSpec func(string) bool, taken []string) (string, error) {
	typed = strings.TrimSpace(typed)
	entry := spec
	switch {
	case typed == "":
		return "", errors.New("give it a name")
	case typed != spec:
		label := strings.TrimPrefix(typed, spec+"-")
		switch {
		case label == spec:
			return "", fmt.Errorf("that's %s itself: name it %s", spec, spec)
		case !ValidLabel(label):
			return "", errors.New("use lowercase letters, digits and '-', such as work")
		case isSpec(fmt.Sprintf("%s-%s", spec, label)):
			return "", fmt.Errorf("%s-%s is a server of its own; name it otherwise", spec, label)
		}
		entry = fmt.Sprintf("%s:%s", spec, label)
	}
	if _, name, _ := Instance(entry); slices.Contains(taken, name) {
		return "", fmt.Errorf("there's a %s already", name)
	}
	return entry, nil
}

// RenameEntry is entry renamed to typed, as EntryFor names a new one; a
// server with its own spec (not the catalog's) takes any name.
func RenameEntry(entry, typed string, isSpec func(string) bool, taken []string) (string, error) {
	spec, name, err := Instance(entry)
	if err != nil {
		return "", err
	}
	typed = strings.TrimSpace(typed)
	if typed == name {
		return "", errors.New("that's its name already")
	}
	taken = slices.DeleteFunc(slices.Clone(taken), func(n string) bool { return n == name })
	if isSpec(spec) {
		return EntryFor(spec, typed, isSpec, taken)
	}
	switch {
	case typed == "":
		return "", errors.New("give it a name")
	case !ValidName(typed) || strings.Contains(typed, ":"):
		return "", errors.New("use letters, digits, '.', '_' and '-'")
	case isSpec(typed) || slices.Contains(taken, typed):
		return "", fmt.Errorf("there's a %s already", typed)
	}
	return typed, nil
}
