package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestSpawnRunArgsPassKeysByName(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-secret-value")
	withProjectRoot(t, t.TempDir())
	args := buildSpawnRunArgs("abc", t.TempDir(), "proj", "/workspace/projects/proj", false)
	found := false
	for i, a := range args {
		if strings.Contains(a, "sk-secret-value") {
			t.Errorf("argument %q carries the key's value", a)
		}
		if a == "-e" && i+1 < len(args) && args[i+1] == "OPENAI_API_KEY" {
			found = true
		}
	}
	if !found {
		t.Errorf("no `-e OPENAI_API_KEY` in %v", args)
	}
}

// syscall.Exec with a nil environment starts the new process with NO
// environment, so `docker exec -e NAME` would find no value for NAME.
func TestInheritEnvFallsBackToTheProcessEnvironment(t *testing.T) {
	t.Setenv("ALCATRAZ_PROBE", "yes")
	c := exec.Command("true") // Env is nil
	found := false
	for _, kv := range inheritEnv(c) {
		found = found || kv == "ALCATRAZ_PROBE=yes"
	}
	if !found {
		t.Error("a nil Env must resolve to os.Environ()")
	}
	c.Env = []string{"ONLY=this"}
	if got := inheritEnv(c); len(got) != 1 || got[0] != "ONLY=this" {
		t.Errorf("an explicit Env must be kept as is, got %v", got)
	}
}
