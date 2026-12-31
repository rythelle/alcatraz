//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// execReplace replaces this process with c, so the interactive program gets
// the host TTY directly. Keeping the Go process in between can break raw
// input mode for CLIs like opencode, where Enter stops working.
func execReplace(c *exec.Cmd) error {
	path, err := exec.LookPath(c.Path)
	if err != nil {
		return fmt.Errorf("%s not found: %v", c.Path, err)
	}
	if err := syscall.Exec(path, c.Args, inheritEnv(c)); err != nil {
		return fmt.Errorf("failed to exec %s: %v", path, err)
	}
	return nil
}

// restoreTerminal puts the terminal back in a sane cooked state. The TUI puts
// it in raw mode; if it exited uncleanly the next interactive command would
// inherit a state where Enter is not processed.
func restoreTerminal() {
	if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return // not a terminal
	}
	c := exec.Command("stty", "sane")
	c.Stdin = os.Stdin
	_ = c.Run()
}
