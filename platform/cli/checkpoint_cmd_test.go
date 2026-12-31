package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func runCobra(t *testing.T, mk func() *cobra.Command, args ...string) (string, error) {
	t.Helper()
	cmd := mk()
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	var err error
	out := captureStdout(t, func() { err = cmd.Execute() })
	return out, err
}

// The checkpoint commands must work in a project root that has no
// alcatraz.sh at all: nothing may shell out to the script any more.
func TestCheckpointCommandsNeedNoScript(t *testing.T) {
	clearRemovedEnv(t)
	t.Setenv("ALCATRAZ_MOD_CHECKPOINTS", "")
	os.Unsetenv("ALCATRAZ_MOD_CHECKPOINTS")
	t.Setenv("ALCATRAZ_WORKSPACE", "")
	os.Unsetenv("ALCATRAZ_WORKSPACE")
	root, ws := t.TempDir(), filepath.Join(t.TempDir(), "proj")
	if out, err := exec.Command("git", "init", "-q", ws).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".alcatraz-state"), []byte("ALCATRAZ_WORKSPACE="+ws+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ALCATRAZ_CHECKPOINT_HOME", filepath.Join(t.TempDir(), "cp"))
	withProjectRoot(t, root)

	if out, err := runCobra(t, checkpointCmd, "first"); err != nil || !strings.Contains(out, "Checkpoint created:") {
		t.Fatalf("checkpoint: %q, %v", out, err)
	}
	if out, err := runCobra(t, checkpointsCmd); err != nil || !strings.Contains(out, "first") {
		t.Fatalf("checkpoints: %q, %v", out, err)
	}
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runCobra(t, rollbackCmd); err != nil || !strings.Contains(out, "Workspace restored to checkpoint") {
		t.Fatalf("rollback: %q, %v", out, err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(b) != "v1" {
		t.Errorf("a.txt = %q, want v1", b)
	}
	if _, err := runCobra(t, rollbackCmd, "99"); err == nil {
		t.Error("an unknown checkpoint must exit non-zero")
	}
}
