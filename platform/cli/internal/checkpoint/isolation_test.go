package checkpoint

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// serviceBlock returns the lines of one top-level service of the compose file.
func serviceBlock(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docker-compose.go.yml"))
	if err != nil {
		t.Skipf("compose file not reachable: %v", err)
	}
	var block []string
	in := false
	top := regexp.MustCompile(`^  [A-Za-z0-9_-]+:\s*$`)
	for _, line := range strings.Split(string(b), "\n") {
		if top.MatchString(line) {
			in = strings.TrimSpace(line) == name+":"
			continue
		}
		if in {
			block = append(block, line)
		}
	}
	return strings.Join(block, "\n")
}

// The shadow repos live under ~/.alcatraz/checkpoints. The compose file mounts
// ~/.alcatraz read-only into the Guard only: the sandbox must never see it,
// or it could rewrite the snapshots.
func TestShadowStoreIsNotMountedInTheSandbox(t *testing.T) {
	sandbox := serviceBlock(t, "alcatraz")
	if sandbox == "" {
		t.Fatal("service alcatraz not found in docker-compose.go.yml")
	}
	for _, bad := range []string{"${HOME}/.alcatraz", "$HOME/.alcatraz", "/checkpoints"} {
		if strings.Contains(sandbox, bad) {
			t.Errorf("the sandbox service mounts %q", bad)
		}
	}
	if guard := serviceBlock(t, "guard"); !strings.Contains(guard, ".alcatraz") {
		t.Error("expected the Guard to be the service holding ~/.alcatraz")
	}
	t.Setenv("ALCATRAZ_CHECKPOINT_HOME", "")
	os.Unsetenv("ALCATRAZ_CHECKPOINT_HOME")
	home, _ := os.UserHomeDir()
	if !strings.HasPrefix(DefaultHome(), filepath.Join(home, ".alcatraz")+string(os.PathSeparator)) {
		t.Errorf("DefaultHome = %s, want it under ~/.alcatraz", DefaultHome())
	}
}

// A store inside the workspace would be mounted read-write into the sandbox.
func TestStoreInsideTheWorkspaceIsRefused(t *testing.T) {
	ws, _ := poisonedProject(t, filepath.Join(t.TempDir(), "PWNED"))
	s := Store{Home: filepath.Join(ws, ".checkpoints"), Workspace: ws}
	if _, err := s.Create("x"); err == nil || !strings.Contains(err.Error(), "inside the workspace") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if _, err := os.Stat(s.Home); err == nil {
		t.Error("the store directory was created inside the workspace")
	}
}

// A relative home must not be resolved against the workspace (git runs with
// -C <workspace>).
func TestRelativeHomeStaysOutsideTheWorkspace(t *testing.T) {
	ws, _ := poisonedProject(t, filepath.Join(t.TempDir(), "PWNED"))
	cwd := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(cwd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(old) })
	s := Store{Home: "rel-home", Workspace: ws}
	if _, err := s.Create("x"); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(ws, "rel-home")) {
		t.Error("the shadow repo ended up inside the workspace")
	}
	if !exists(filepath.Join(cwd, "rel-home")) {
		t.Error("the shadow repo should be relative to the process cwd")
	}
}
