//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

// execReplace replaces the process, so it is exercised from a re-executed copy
// of the test binary. The child must see the parent's environment (API keys
// are passed by name) and its exit status must be the command's.
func TestExecReplaceRunsTheCommandWithTheInheritedEnvironment(t *testing.T) {
	if os.Getenv("ALCATRAZ_EXEC_HELPER") == "1" {
		_ = execReplace(exec.Command("sh", "-c", `printf '%s' "$ALCATRAZ_PROBE"; exit 7`))
		os.Exit(99) // only reached when the exec itself failed
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestExecReplaceRunsTheCommandWithTheInheritedEnvironment$")
	cmd.Env = append(os.Environ(), "ALCATRAZ_EXEC_HELPER=1", "ALCATRAZ_PROBE=hello")
	out, err := cmd.Output()
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 7 {
		t.Fatalf("err = %v, want exit status 7", err)
	}
	if string(out) != "hello" {
		t.Errorf("output = %q, want the inherited variable", out)
	}
}
