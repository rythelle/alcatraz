package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSavedWorkspaceHasNoDefault(t *testing.T) {
	root := t.TempDir()
	s := NewState(root)
	if ws, ok := s.SavedWorkspace(); ok || ws != "" {
		t.Fatalf("fresh install reported a saved workspace: %q", ws)
	}
	if got := s.GetWorkspace(); got != filepath.Join(root, "project") {
		t.Fatalf("GetWorkspace default = %q", got)
	}
	if err := os.WriteFile(s.StateFile, []byte("ALCATRAZ_WORKSPACE=/w/p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ws, ok := s.SavedWorkspace(); !ok || ws != "/w/p" {
		t.Fatalf("SavedWorkspace = %q %v", ws, ok)
	}
}
