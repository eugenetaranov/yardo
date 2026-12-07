package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// macSupported says why yardo can't set up this Mac, or nil when it can:
// macOS 13 or later (version is sw_vers -productVersion), with Homebrew.
func macSupported(version string, brew bool) error {
	major, _ := strconv.Atoi(strings.SplitN(strings.TrimSpace(version), ".", 2)[0])
	if major < 13 {
		return fmt.Errorf("yardo sets up macOS 13 or later; this is macOS %s", strings.TrimSpace(version))
	}
	if !brew {
		return fmt.Errorf("yardo installs with Homebrew, which isn't installed; install it first:\n" +
			`  /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"`)
	}
	return nil
}

// supported says why yardo can't set up this system, or nil when it can.
func supported() error {
	if goos == "darwin" {
		out, _ := exec.Command("sw_vers", "-productVersion").Output()
		_, err := exec.LookPath("brew")
		return macSupported(string(out), err == nil)
	}
	return readOSRelease("/etc/os-release").supported()
}

// macUser is the user a run on a Mac sets up: the one running yardo. It
// sets up no one else (Homebrew is that user's).
func macUser(flag, me string) (string, error) {
	if flag != "" && flag != me {
		return "", fmt.Errorf("--user %s: on a Mac yardo sets up the user running it (%s); run it as %s", flag, me, flag)
	}
	return me, nil
}

// macNeedsSudo reports whether a Mac's run of items has a step that runs
// as root: a command not run as the user, a file outside the home, the
// login shell.
func macNeedsSudo(items []*catalog.Item) bool {
	for _, it := range items {
		for _, s := range it.Steps {
			switch s.Type {
			case "run":
				if !s.AsUser {
					return true
				}
			case "file", "template", "line", "block", "link":
				if !strings.HasPrefix(s.To, "~/") {
					return true
				}
			case "user_shell":
				if os.Getenv("SHELL") != s.Shell {
					return true
				}
			}
		}
	}
	return false
}

// sudoAhead asks for the sudo password once, before the run, so the
// steps that run as root (through sudo -n) don't stop to ask.
func sudoAhead(ctx context.Context) error {
	fmt.Fprintln(os.Stderr, "Some steps run as root: sudo asks for your password once.")
	c := exec.CommandContext(ctx, "sudo", "-v")
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("sudo: %w", err)
	}
	return nil
}
