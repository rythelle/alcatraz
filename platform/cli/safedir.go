package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"
)

// safeDir is a directory inside a project, opened one component at a time
// without following symlinks. The project folder is mounted read-write in the
// sandbox, so anything under it (.alcatraz/, requests/, results/) may have been
// swapped for a symlink to a host path by a hostile sandbox. Every operation
// below goes through the directory's file descriptor (openat/unlinkat/
// renameat) with O_NOFOLLOW, so it can never land outside that directory.
type safeDir struct {
	fd   int
	path string
}

// openSafeDir opens root/parts[0]/parts[1]/..., creating missing components
// (mode 0755). root itself is a host path chosen by the operator and is trusted;
// every component below it must be a real directory, never a symlink.
func openSafeDir(root string, parts ...string) (*safeDir, error) {
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", root, err)
	}
	path := root
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.ContainsRune(p, '/') {
			unix.Close(fd)
			return nil, fmt.Errorf("bad path component %q", p)
		}
		path = filepath.Join(path, p)
		if err := unix.Mkdirat(fd, p, 0755); err != nil && err != unix.EEXIST {
			unix.Close(fd)
			return nil, fmt.Errorf("mkdir %s: %w", path, err)
		}
		next, err := unix.Openat(fd, p, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		unix.Close(fd)
		if err != nil {
			return nil, fmt.Errorf("%s is not a plain directory (symlink?): %w", path, err)
		}
		fd = next
	}
	return &safeDir{fd: fd, path: path}, nil
}

func (d *safeDir) Close() { unix.Close(d.fd) }

// names lists the directory's entries.
func (d *safeDir) names() ([]string, error) {
	dup, err := unix.Dup(d.fd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(dup), d.path)
	defer f.Close()
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	return f.Readdirnames(-1)
}

// errNotRegular reports an entry that is a symlink, FIFO, directory or device.
var errNotRegular = fmt.Errorf("not a regular file")

// errTooBig reports a file larger than the caller's cap.
var errTooBig = fmt.Errorf("oversized file")

// readRegular reads a regular file of at most max bytes. Symlinks, FIFOs and
// devices are refused without blocking.
func (d *safeDir) readRegular(name string, max int64) ([]byte, error) {
	fd, err := unix.Openat(d.fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		if err == unix.ELOOP {
			return nil, errNotRegular
		}
		return nil, err
	}
	f := os.NewFile(uintptr(fd), filepath.Join(d.path, name))
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	if info.Size() > max {
		return nil, errTooBig
	}
	buf := make([]byte, info.Size()+1)
	n, _ := f.Read(buf)
	if int64(n) > max {
		return nil, errTooBig
	}
	return buf[:n], nil
}

// isRegular reports whether name is a regular file (not following symlinks).
func (d *safeDir) isRegular(name string) bool {
	var st unix.Stat_t
	if err := unix.Fstatat(d.fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return false
	}
	return st.Mode&unix.S_IFMT == unix.S_IFREG
}

// remove unlinks name. On a symlink this removes the link, never its target.
func (d *safeDir) remove(name string) error {
	return unix.Unlinkat(d.fd, name, 0)
}

// writeAtomic writes data to name via a fresh O_EXCL temp file and a rename, so
// readers never see a partial file and a pre-planted symlink at either name is
// replaced rather than followed.
func (d *safeDir) writeAtomic(name string, data []byte) error {
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return err
	}
	tmp := ".tmp-" + hex.EncodeToString(rnd[:])
	fd, err := unix.Openat(d.fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0644)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), filepath.Join(d.path, tmp))
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = unix.Unlinkat(d.fd, tmp, 0)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := unix.Renameat(d.fd, tmp, d.fd, name); err != nil {
		_ = unix.Unlinkat(d.fd, tmp, 0)
		return err
	}
	return nil
}

// stripControl drops control characters (ESC, BEL, CR, ...) so text from the
// sandbox or the web can't drive the operator's terminal. Newlines and tabs are
// turned into spaces when keepNewlines is false.
func stripControl(s string, keepNewlines bool) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' && keepNewlines {
			return r
		}
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
}

// syscallNoFollow makes os.OpenFile refuse a symlink at the final component.
const syscallNoFollow = unix.O_NOFOLLOW
