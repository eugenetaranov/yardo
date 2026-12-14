//go:build unix

package tui

import (
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// queryWait is how long the terminal has to answer.
const queryWait = 300 * time.Millisecond

// queryBackground asks the terminal its background colour, with a device
// attributes request after it that every terminal answers: one that
// doesn't know the first stops the wait at once.
func queryBackground() (r, g, b int, ok bool) {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return 0, 0, 0, false
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return 0, 0, 0, false
	}
	defer tty.Close()
	fd := int(tty.Fd())
	st, err := term.MakeRaw(fd)
	if err != nil {
		return 0, 0, 0, false
	}
	defer func() { _ = term.Restore(fd, st) }()
	if _, err := tty.WriteString("\x1b]11;?\x07\x1b[c"); err != nil {
		return 0, 0, 0, false
	}
	var got strings.Builder
	buf := make([]byte, 256)
	deadline := time.Now().Add(queryWait)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			break
		}
		fds := &unix.FdSet{}
		fds.Set(fd)
		tv := unix.NsecToTimeval(left.Nanoseconds())
		n, err := unix.Select(fd+1, fds, nil, nil, &tv)
		if err != nil || n == 0 {
			break
		}
		m, err := tty.Read(buf)
		if err != nil || m == 0 {
			break
		}
		got.Write(buf[:m])
		// The device attributes' answer, ESC [ ? … c, comes last.
		if s := got.String(); strings.Contains(s, "\x1b[?") && strings.HasSuffix(s, "c") {
			break
		}
	}
	return parseOSC11(got.String())
}
