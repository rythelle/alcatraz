package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// exitCode is returned by a command that has already printed its own message
// and only wants the process to exit with this status.
type exitCode int

func (e exitCode) Error() string { return "exit status " + strconv.Itoa(int(e)) }

// execTimeout is the per-command limit: $TIMEOUT_SECONDS, default 300.
func execTimeout() time.Duration {
	n, err := strconv.Atoi(os.Getenv("TIMEOUT_SECONDS"))
	if err != nil || n <= 0 {
		n = 300
	}
	return time.Duration(n) * time.Second
}

// runBounded runs c and stops it (SIGTERM, then kill after 2s) once limit has
// passed. It prints what the old alcatraz.sh printed and returns the exit
// status: 0, the command's own, or 124 for a timeout.
func runBounded(c *exec.Cmd, limit time.Duration, out, errw io.Writer) int {
	if err := c.Start(); err != nil {
		fmt.Fprintf(errw, "[✗] %v\n", err)
		return 1
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()

	var err error
	timedOut := false
	select {
	case err = <-done:
	case <-time.After(limit):
		timedOut = true
		_ = c.Process.Signal(syscall.SIGTERM)
		select {
		case err = <-done:
		case <-time.After(2 * time.Second):
			_ = c.Process.Kill()
			err = <-done
		}
	}

	switch {
	case timedOut:
		fmt.Fprintf(errw, "[✗] Command exceeded timeout of %ds!\n", int(limit.Seconds()))
		return 124
	case err == nil:
		fmt.Fprintln(out, "[✓] Command executed")
		return 0
	default:
		code := 1
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		}
		fmt.Fprintf(errw, "[✗] Command failed with code %d\n", code)
		return code
	}
}
