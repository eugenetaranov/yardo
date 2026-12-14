package answers

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// openDir opens acct.Home/dirs... without following a symlink below the
// home. Import must never create or change anything there.
func openDir(acct Account, dirs []string) (int, error) {
	fd, err := unix.Open(acct.Home, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, &fs.PathError{Op: "open", Path: acct.Home, Err: err}
	}
	for _, d := range dirs {
		flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		nfd, err := unix.Openat(fd, d, flags, 0)
		_ = unix.Close(fd)
		if err != nil {
			return -1, noFollowErr(d, err)
		}
		fd = nfd
	}
	return fd, nil
}

func noFollowErr(name string, err error) error {
	switch {
	case errors.Is(err, unix.ENOENT):
		return fs.ErrNotExist
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.ENOTDIR), errors.Is(err, unix.EMLINK):
		return fmt.Errorf("%s is a symlink or not a directory; yardo won't follow it", name)
	}
	return fmt.Errorf("%s: %w", name, err)
}

// readNoFollow reads acct.Home/path..., refusing symlinks, anything but a
// regular file, a file owned by someone other than the user or root, and
// files over maxUserFile.
func readNoFollow(acct Account, path []string) ([]byte, error) {
	dfd, err := openDir(acct, path[:len(path)-1])
	if err != nil {
		return nil, err
	}
	defer func() { _ = unix.Close(dfd) }()
	name := path[len(path)-1]
	// O_NONBLOCK: a FIFO planted there can't hang the run.
	fd, err := unix.Openat(dfd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.EMLINK) {
			return nil, errors.New("is a symlink; yardo won't follow it")
		}
		return nil, noFollowErr(name, err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return nil, err
	}
	switch {
	case st.Mode&unix.S_IFMT != unix.S_IFREG:
		return nil, errors.New("not a regular file")
	case int(st.Uid) != acct.UID && st.Uid != 0:
		return nil, fmt.Errorf("owned by uid %d, not the user", st.Uid)
	case st.Size > maxUserFile:
		return nil, fmt.Errorf("larger than %d bytes", maxUserFile)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxUserFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxUserFile {
		return nil, fmt.Errorf("larger than %d bytes", maxUserFile)
	}
	return b, nil
}
