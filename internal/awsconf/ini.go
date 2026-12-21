// Package awsconf reads and edits the AWS CLI's files in a home: its
// profiles (~/.aws/config, ~/.aws/credentials), its SSO logins and their
// cache (~/.aws/sso/cache). Edits keep each file as it was but for the
// sections changed: comments, blank lines and other sections stay.
package awsconf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// file is an INI file as its lines: what comes before the first section,
// then each section with its own lines, header first.
type file struct {
	path     string
	pre      []string
	sections []*section
}

// section is one [name] and the lines up to the next.
type section struct {
	disabled bool
	trailing []string // unmarked comments after a disabled section
	name     string   // inside the brackets, trimmed: "profile x", "default", "sso-session y"
	lines    []string
}

func readFile(path string) (*file, error) {
	f := &file{path: path}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	s := string(b)
	if s == "" {
		return f, nil
	}
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	var cur *section
	for _, l := range lines {
		line, disabled := strings.CutPrefix(l, disabledPrefix)
		if name, ok := header(line); ok {
			cur = &section{name: name, disabled: disabled}
			f.sections = append(f.sections, cur)
		}
		if cur == nil {
			f.pre = append(f.pre, l)
		} else {
			if cur.disabled {
				if !disabled || len(cur.trailing) > 0 {
					cur.trailing = append(cur.trailing, l)
					continue
				}
				l = line
			}
			cur.lines = append(cur.lines, l)
		}
	}
	return f, nil
}

// header is a line's section name, when it's a [section] line.
func header(l string) (string, bool) {
	t := strings.TrimSpace(l)
	if len(t) < 2 || t[0] != '[' || t[len(t)-1] != ']' {
		return "", false
	}
	return strings.Join(strings.Fields(t[1:len(t)-1]), " "), true
}

func (f *file) text() string {
	var all []string
	all = append(all, f.pre...)
	for _, s := range f.sections {
		for _, line := range s.lines {
			if s.disabled {
				line = disabledPrefix + line
			}
			all = append(all, line)
		}
		all = append(all, s.trailing...)
	}
	if len(all) == 0 {
		return ""
	}
	return strings.Join(all, "\n") + "\n"
}

func (f *file) find(name string) *section {
	for _, s := range f.sections {
		if s.name == name {
			return s
		}
	}
	return nil
}

// keys are a section's settings, names in lower case (the last wins).
func (s *section) keys() map[string]string {
	m := map[string]string{}
	for _, l := range s.lines[1:] {
		t := strings.TrimSpace(l)
		if t == "" || t[0] == '#' || t[0] == ';' || l[0] == ' ' || l[0] == '\t' {
			continue // comments, and nested values (s3 =\n  max_concurrent_requests)
		}
		if k, v, ok := strings.Cut(t, "="); ok {
			m[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return m
}

// set sets key in s: its line changed where it is, else added after the
// last setting.
func (s *section) set(key, value string) {
	last := 0
	for i, l := range s.lines[1:] {
		t := strings.TrimSpace(l)
		if t == "" || t[0] == '#' || t[0] == ';' {
			continue
		}
		last = i + 1
		if k, _, ok := strings.Cut(t, "="); ok && strings.EqualFold(strings.TrimSpace(k), key) && l[0] != ' ' && l[0] != '\t' {
			s.lines[i+1] = key + " = " + value
			return
		}
	}
	s.lines = append(s.lines[:last+1], append([]string{key + " = " + value}, s.lines[last+1:]...)...)
}

// rekey turns old's line into key = value where it is, or sets key when
// s has no old.
func (s *section) rekey(old, key, value string) {
	for i, l := range s.lines[1:] {
		if k, _, ok := strings.Cut(strings.TrimSpace(l), "="); ok && strings.EqualFold(strings.TrimSpace(k), old) && l != "" && l[0] != ' ' && l[0] != '\t' {
			s.lines[i+1] = key + " = " + value
			s.unset(old)
			return
		}
	}
	s.set(key, value)
}

// unset deletes key's lines from s.
func (s *section) unset(key string) {
	out := s.lines[:1]
	for _, l := range s.lines[1:] {
		if k, _, ok := strings.Cut(strings.TrimSpace(l), "="); ok && strings.EqualFold(strings.TrimSpace(k), key) && l != "" && l[0] != ' ' && l[0] != '\t' {
			continue
		}
		out = append(out, l)
	}
	s.lines = out
}

// add appends a section, a blank line before it when the file has any.
func (f *file) add(name string, kv [][2]string) *section {
	s := &section{name: name, lines: []string{"[" + name + "]"}}
	for _, p := range kv {
		if p[1] != "" {
			s.lines = append(s.lines, p[0]+" = "+p[1])
		}
	}
	if n := len(f.sections); n > 0 {
		last := f.sections[n-1]
		if strings.TrimSpace(last.lines[len(last.lines)-1]) != "" {
			last.lines = append(last.lines, "")
		}
	} else if len(f.pre) > 0 && strings.TrimSpace(f.pre[len(f.pre)-1]) != "" {
		f.pre = append(f.pre, "")
	}
	f.sections = append(f.sections, s)
	return s
}

// remove deletes the section named name; a blank line it ended with goes
// with it only when the one before also ends blank.
func (f *file) remove(name string) bool {
	for i, s := range f.sections {
		if s.name == name {
			if i == 0 {
				f.pre = append(f.pre, s.trailing...)
			} else {
				prev := f.sections[i-1]
				prev.trailing = append(prev.trailing, s.trailing...)
			}
			f.sections = append(f.sections[:i], f.sections[i+1:]...)
			return true
		}
	}
	return false
}

// rename renames a section, its header line rewritten.
func (s *section) rename(name string) {
	s.name = name
	s.lines[0] = "[" + name + "]"
}

// save writes the file atomically, 0600, its folder made 0700.
func (f *file) save() error {
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(f.path)+".")
	if err != nil {
		return err
	}
	_, werr := tmp.WriteString(f.text())
	cerr := tmp.Close()
	if err := firstErr(werr, cerr, os.Chmod(tmp.Name(), 0o600)); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), f.path)
}

// backup copies the file beside itself as <name>.bak-<time>; "" when
// there's nothing to copy.
func (f *file) backup(now time.Time) (string, error) {
	b, err := os.ReadFile(f.path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	p := fmt.Sprintf("%s.bak-%s", f.path, now.Format("20060102-150405.000000000"))
	if err := os.WriteFile(p, b, 0o600); err != nil {
		return "", err
	}
	return p, nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
