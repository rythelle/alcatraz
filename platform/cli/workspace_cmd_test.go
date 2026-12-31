package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alcatraz/alcatraz/cli/internal/config"
	"github.com/alcatraz/alcatraz/cli/internal/workspace"
)

func withWorkspaceGlobals(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	withProjectRoot(t, root)
	oldMgr, oldState := wsMgr, state
	wsMgr, state = workspace.NewManager(root), config.NewState(root)
	t.Cleanup(func() { wsMgr, state = oldMgr, oldState })
	return root
}

func TestSaveListRemoveCommands(t *testing.T) {
	root := withWorkspaceGlobals(t)
	proj := filepath.Join(root, "project")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := runCobra(t, saveCmd, "sp1", proj); err != nil || !strings.Contains(out, "sp1") {
		t.Fatalf("save: %q, %v", out, err)
	}
	if out, err := runCobra(t, listCmd); err != nil || !strings.Contains(out, "sp1") || !strings.Contains(out, proj) {
		t.Fatalf("list: %q, %v", out, err)
	}
	if out, err := runCobra(t, removeCmd, "sp1"); err != nil || !strings.Contains(out, "removed") {
		t.Fatalf("remove: %q, %v", out, err)
	}
	if out, _ := runCobra(t, listCmd); !strings.Contains(out, "No workspaces found") {
		t.Errorf("empty list: %q", out)
	}
}

func TestSaveRefusesAMissingDirectoryAndMissingArguments(t *testing.T) {
	withWorkspaceGlobals(t)
	if _, err := runCobra(t, saveCmd, "x", "/path/does/not/exist"); err == nil {
		t.Error("a missing directory must be refused")
	}
	if _, err := runCobra(t, saveCmd); err == nil {
		t.Error("save without a name must fail")
	}
	if _, err := runCobra(t, removeCmd); err == nil {
		t.Error("remove without a name must fail")
	}
	if _, err := runCobra(t, execCmd); err == nil {
		t.Error("exec without a command must fail")
	}
}
