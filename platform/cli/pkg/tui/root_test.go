package tui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindRootFromWalksUp(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "docker-compose.go.yml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, "platform", "cli")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindRootFrom(deep); got != root {
		t.Errorf("FindRootFrom(%s) = %q, want %q", deep, got, root)
	}
	if got := FindRootFrom(t.TempDir()); got != "" {
		t.Errorf("no compose file above: got %q", got)
	}
}
