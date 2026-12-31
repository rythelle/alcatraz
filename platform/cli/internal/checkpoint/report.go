package checkpoint

import (
	"errors"
	"fmt"
	"io"
)

// The Write* functions print what the old alcatraz.sh printed for each
// command ([INFO]/[✓]/[WARN] lines). Failures are returned, not printed: the
// CLI turns them into an error exit, the TUI shows them as "[✗] …".

// WriteCreate snapshots the workspace and reports it.
func WriteCreate(w io.Writer, s Store, msg string) error {
	if msg == "" {
		msg = "manual checkpoint"
	}
	res, err := s.Create(msg)
	if err != nil {
		return err
	}
	if res.Skipped {
		fmt.Fprintln(w, "[INFO] Checkpoint skipped - no changes since the last one")
		return nil
	}
	fmt.Fprintf(w, "[✓] Checkpoint created: %s - %s\n", Short(res.Commit), msg)
	return nil
}

// WriteList prints the snapshots, newest first.
func WriteList(w io.Writer, s Store) error {
	entries, err := s.List()
	if errors.Is(err, ErrNoCheckpoints) {
		fmt.Fprintln(w, "[WARN] No checkpoints yet. Create one with: alcatraz checkpoint")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "[INFO] Checkpoints for %s (1 = most recent):\n", s.Workspace)
	for _, e := range entries {
		fmt.Fprintln(w, e.Line())
	}
	return nil
}

// WriteRollback restores the workspace and reports how to undo it.
func WriteRollback(w io.Writer, s Store, sel string) error {
	res, err := s.Rollback(sel)
	if err != nil {
		return err
	}
	for _, f := range res.Skipped {
		fmt.Fprintf(w, "[WARN] Skipped (parent is a link): %s\n", f)
	}
	fmt.Fprintf(w, "[✓] Workspace restored to checkpoint %s\n", Short(res.Target))
	fmt.Fprintf(w, "[INFO] Undo with: alcatraz rollback %s\n", Short(res.Safety))
	return nil
}
