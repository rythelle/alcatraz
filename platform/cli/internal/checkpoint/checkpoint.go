// Package checkpoint snapshots the active workspace into a host-only shadow
// repository. This file is the one place the Go CLI and TUI trigger the
// automatic snapshots from.
package checkpoint

import (
	"os"

	"github.com/alcatraz/alcatraz/cli/internal/config"
	"github.com/alcatraz/alcatraz/cli/internal/modules"
)

// ForProject is the store of the project's active workspace.
func ForProject(projectRoot string) Store {
	return Store{Home: DefaultHome(), Workspace: config.NewState(projectRoot).GetWorkspace()}
}

// Auto takes a quiet snapshot of the active workspace, labelled msg, unless
// the checkpoints module is off or ALCATRAZ_AUTO_CHECKPOINT=0. It never fails
// the caller: a workspace that isn't a git repo is simply skipped.
func Auto(projectRoot, msg string) {
	if !modules.Enabled(projectRoot, "checkpoints") || os.Getenv("ALCATRAZ_AUTO_CHECKPOINT") == "0" {
		return
	}
	_, _ = ForProject(projectRoot).Create(msg)
}
