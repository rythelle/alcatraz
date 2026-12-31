package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alcatraz/alcatraz/cli/internal/guard"
)

// Each pending value is asked about on its own; only an explicit yes
// approves it, and EOF (no answer) approves nothing more.
func TestApprovePendingMocksAsksPerValue(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	proj := t.TempDir()
	for _, v := range []string{"a@acme.test", "b@acme.test", "c@acme.test"} {
		if _, err := guard.AddProjectMock(proj, "email", v); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join("..", "..")
	origins := guard.EffectiveMocks(root, []string{proj})

	devnull, _ := os.Open(os.DevNull)
	defer devnull.Close()
	stdout := os.Stdout
	os.Stdout = devnull
	err := approvePendingMocks(origins, strings.NewReader("y\nn\n"))
	os.Stdout = stdout
	if err != nil {
		t.Fatal(err)
	}

	p := guard.EffectiveMocks(root, []string{proj})[2].Pending
	if p["a@acme.test"] || !p["b@acme.test"] || !p["c@acme.test"] {
		t.Errorf("only the value answered y may be approved; pending now %v", p)
	}
}
