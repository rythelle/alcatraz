//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
)

// Windows has no exec(2): run the command as a child process attached to this
// terminal and exit with its status.
func execReplace(c *exec.Cmd) error {
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if c.Env == nil {
		c.Env = os.Environ()
	}
	if err := c.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		return err
	}
	return nil
}

func restoreTerminal() {}
