//go:build windows

package main

import (
	"errors"
	"fmt"
)

// The symlink-safe directory handling behind spawn and websearch relies on
// openat/O_NOFOLLOW, which Windows does not have. Those two opt-in modules are
// therefore unavailable there; everything else works.
var errUnsupportedOS = errors.New("this feature is not supported on Windows")

var (
	errNotRegular = fmt.Errorf("not a regular file")
	errTooBig     = fmt.Errorf("oversized file")
)

// syscallNoFollow has no meaning on Windows; os.OpenFile ignores a zero flag.
const syscallNoFollow = 0

type safeDir struct{ path string }

func openSafeDir(root string, parts ...string) (*safeDir, error) { return nil, errUnsupportedOS }
func (d *safeDir) Close()                                        {}
func (d *safeDir) names() ([]string, error)                      { return nil, errUnsupportedOS }
func (d *safeDir) readRegular(name string, max int64) ([]byte, error) {
	return nil, errUnsupportedOS
}
func (d *safeDir) isRegular(name string) bool                 { return false }
func (d *safeDir) remove(name string) error                   { return errUnsupportedOS }
func (d *safeDir) writeAtomic(name string, data []byte) error { return errUnsupportedOS }
