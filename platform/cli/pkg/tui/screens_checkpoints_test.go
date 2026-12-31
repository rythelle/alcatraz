package tui

import (
	"strings"
	"testing"

	"github.com/alcatraz/alcatraz/cli/internal/checkpoint"
)

// A failure is shown on the screen in the script's own style, not swallowed.
func TestCheckpointsTextShowsFailures(t *testing.T) {
	st := checkpoint.Store{Home: t.TempDir(), Workspace: t.TempDir()} // not a git repo
	if got := checkpointsText(st); !strings.Contains(got, "[✗] Not a git repository") {
		t.Errorf("got %q", got)
	}
	if got := rollbackText(st, ""); !strings.Contains(got, "[✗] Not a git repository") {
		t.Errorf("rollback: %q", got)
	}
}
