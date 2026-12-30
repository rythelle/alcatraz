// Package checkpoint triggers the automatic workspace snapshots. The snapshot
// logic itself lives in alcatraz.sh (host-only shadow repo); this is the one
// place the Go CLI and TUI call it from.
package checkpoint

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/alcatraz/alcatraz/cli/internal/modules"
)

// Auto takes a quiet snapshot of the active workspace, labelled msg, unless
// the checkpoints module is off or ALCATRAZ_AUTO_CHECKPOINT=0. It never fails
// the caller: a workspace that isn't a git repo is simply skipped.
func Auto(projectRoot, msg string) {
	if !modules.Enabled(projectRoot, "checkpoints") || os.Getenv("ALCATRAZ_AUTO_CHECKPOINT") == "0" {
		return
	}
	c := exec.Command("bash", filepath.Join(projectRoot, "alcatraz.sh"), "checkpoint", msg)
	c.Dir = projectRoot
	_ = c.Run()
}
