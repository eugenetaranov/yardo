package steps

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"sync"
)

// OSExec runs commands on this machine. AsUser commands run as User,
// from their home, with mise's shims first on PATH. On Linux yardo is
// root and steps down with runuser; on a Mac it is the user, and goes up
// with sudo for the commands that run as root.
type OSExec struct{ User string }

// System is the system commands run on, as runtime.GOOS names it: how
// they go up to root or down to the user. Tests pin it.
var System = runtime.GOOS

// UserShell is how AsUser commands start: cd home, mise shims on PATH,
// then the command and its arguments as given.
const UserShell = `cd && PATH="$HOME/.local/share/mise/shims:$PATH" && exec "$@"`

// Run runs c and returns its combined output.
func (x OSExec) Run(ctx context.Context, c Cmd) ([]byte, error) {
	argv := wrap(System, me(), x.User, c)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), c.Env...)
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	return cmd.CombinedOutput()
}

// wrap is the command line that runs c on the system goos, where yardo
// runs as self, for the target user target.
func wrap(goos, self, target string, c Cmd) []string {
	argv := append([]string{c.Name}, c.Args...)
	switch {
	case c.AsUser:
		return asUser(goos, self, target, append([]string{"sh", "-c", UserShell, "_"}, argv...))
	case c.As != "":
		return asUser(goos, self, c.As, argv)
	case goos == "darwin" && self != "root":
		// A Mac's run asked for sudo once before it started (see run).
		return append([]string{"sudo", "-n", "--"}, argv...)
	}
	return argv
}

// asUser is argv run as the user name, by self on the system goos.
func asUser(goos, self, name string, argv []string) []string {
	switch {
	case goos != "darwin":
		return append([]string{"runuser", "-u", name, "--"}, argv...)
	case name == self:
		return argv
	}
	return append([]string{"sudo", "-n", "-u", name, "--"}, argv...)
}

// UserCommand is name with args, run as the user name.
func UserCommand(ctx context.Context, name string, argv ...string) *exec.Cmd {
	a := asUser(System, me(), name, argv)
	return exec.CommandContext(ctx, a[0], a[1:]...)
}

// UserCmd is UserCommand for a quick look that needs no context.
func UserCmd(name string, argv ...string) *exec.Cmd {
	a := asUser(System, me(), name, argv)
	return exec.Command(a[0], a[1:]...)
}

// Me is the user yardo runs as.
func Me() string { return me() }

var me = sync.OnceValue(func() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return os.Getenv("USER")
})
