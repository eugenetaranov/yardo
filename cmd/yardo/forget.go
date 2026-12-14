package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/steps"
)

type cleanup struct {
	answers.Created
	scope, user string
}

func (o *options) forget(st *answers.Store, in io.Reader, out io.Writer) error {
	users, _, err := st.Users()
	if err != nil {
		return err
	}
	owner := o.user
	if owner != "" && !slices.Contains(users, owner) {
		return errors.New("choose a registered --user")
	}
	if owner == "" && len(users) == 1 {
		owner = users[0]
	}
	var list []cleanup
	for _, scope := range append([]string{""}, users...) {
		if o.user != "" && scope != "" && scope != o.user {
			continue
		}
		entries, err := (answers.Ledger{DB: st.DB, Scope: scope}).Read()
		if err != nil {
			return err
		}
		for _, c := range entries {
			if !validResource(c) {
				return errors.New("invalid resource record")
			}
			user := scope
			if scope == "" && c.Kind != "tailscale" && c.Kind != "netbird" {
				if owner == "" {
					return errors.New("legacy records have no account: give --user NAME before cleanup")
				}
				user = owner
			}
			list = append(list, cleanup{c, scope, user})
		}
	}
	fmt.Fprintln(out, "Check older GitHub keys at https://github.com/settings/keys")
	if len(list) == 0 {
		fmt.Fprintln(out, "No recorded resources.")
		return nil
	}
	order := []string{"gh_key", "registry", "file", "block", "gh_login", "tailscale", "netbird"}
	slices.SortStableFunc(list, func(a, b cleanup) int { return slices.Index(order, a.Kind) - slices.Index(order, b.Kind) })
	for _, c := range list {
		fmt.Fprintf(out, "%s: %s %s\n", c.user, c.Kind, c.Value)
	}
	if o.dryRun || o.verify {
		return nil
	}
	if !o.yes {
		fmt.Fprint(out, "Remove them? [y/N] ")
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil {
			return errors.New("forget needs confirmation or --yes")
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "yes", "y":
		default:
			fmt.Fprintln(out, "Nothing removed.")
			return nil
		}
	}
	var failures []error
	for _, c := range list {
		x := o.exec
		if x == nil {
			x = steps.OSExec{User: c.user}
		}
		if err := c.remove(x, out); err != nil {
			failures = append(failures, fmt.Errorf("%s %s: %w", c.Kind, c.Value, err))
			continue
		}
		if err := (answers.Ledger{DB: st.DB, Scope: c.scope}).Drop(c.Created); err != nil {
			return err
		}
	}
	return errors.Join(failures...)
}

func (c cleanup) remove(x steps.Execer, out io.Writer) error {
	run := func(name string, args ...string) ([]byte, error) {
		return x.Run(context.Background(), steps.Cmd{Name: name, Args: args, AsUser: c.user != ""})
	}
	var err error
	switch c.Kind {
	case "gh_key":
		fields := strings.Split(c.Value, "\t")
		api := "user/keys/"
		if fields[2] == "signing" {
			api = "user/ssh_signing_keys/"
		}
		b, e := run("gh", "api", "-X", "DELETE", api+fields[0])
		if !strings.Contains(string(b), "HTTP 404") {
			err = e
		}
	case "registry":
		_, err = run("docker", "logout", c.Value)
	case "file", "block":
		acct, e := answers.LookupAccount(c.user)
		if e != nil {
			return e
		}
		return c.clear(acct.Home, out)
	case "gh_login":
		_, err = run("gh", "auth", "logout", "-h", "github.com")
	case "netbird", "tailscale":
		if c.Kind == "netbird" {
			_, _ = run("netbird", "down")
		}
		_, err = run(c.Kind, "logout")
	}
	return err
}

var assignment = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func (c cleanup) clear(home string, out io.Writer) error {
	rel, err := filepath.Rel(home, c.Value)
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("file is outside the selected account")
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(rel, os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() || fi.Sys().(*syscall.Stat_t).Nlink != 1 {
		return errors.New("not a private regular file")
	}
	scan := bufio.NewScanner(f)
	var b strings.Builder
	block := false
	for scan.Scan() {
		line := scan.Text()
		switch line {
		case "# >>> yardo npmrc":
			block = true
			continue
		case "# <<< yardo npmrc":
			block = false
			continue
		}
		if block {
			continue
		}
		if c.Kind == "file" {
			if strings.HasPrefix(line, "AGE-SECRET-KEY-") {
				continue
			}
			if key, val, ok := strings.Cut(line, "="); ok && assignment.MatchString(key) {
				if val != "" {
					link := map[string]string{"ANTHROPIC_API_KEY": "https://console.anthropic.com/settings/keys", "OPENAI_API_KEY": "https://platform.openai.com/api-keys", "GEMINI_API_KEY": "https://aistudio.google.com/apikey"}[key]
					if link == "" {
						link = "revoke at its source"
					}
					fmt.Fprintf(out, "%s: %s\n", key, link)
				}
				line = key + "="
			}
		}
		b.WriteString(line + "\n")
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if block {
		return errors.New("unterminated managed block")
	}
	if _, err := f.WriteAt([]byte(b.String()), 0); err != nil {
		return err
	}
	return f.Truncate(int64(b.Len()))
}
