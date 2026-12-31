package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// One CLI implementation: nothing may call the old script or leave its wrapper.
func TestThereIsNoBashCLI(t *testing.T) {
	repo := filepath.Join("..", "..")
	for _, f := range []string{"alcatraz.sh", "alcatraz"} {
		if _, err := os.Stat(filepath.Join(repo, f)); err == nil {
			t.Errorf("%s still exists", f)
		}
	}
	_ = filepath.WalkDir(filepath.Join(repo, "platform"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "no_bash_cli_test.go") {
			return nil
		}
		if b, _ := os.ReadFile(path); strings.Contains(string(b), "alcatraz.sh") && !strings.HasSuffix(path, "help_test.go") {
			t.Errorf("%s still mentions alcatraz.sh", path)
		}
		return nil
	})
}
