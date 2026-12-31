package checkpoint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// projectWith builds a project root (no alcatraz.sh anywhere) whose saved
// workspace is a git repo, and points the checkpoint store at a temp dir.
func projectWith(t *testing.T, env string) (root, ws string) {
	t.Helper()
	root = t.TempDir()
	ws = filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	sh(t, ws, "git", "init", "-q")
	write(t, filepath.Join(ws, "a.txt"), "v1")
	write(t, filepath.Join(root, ".env"), env)
	write(t, filepath.Join(root, ".alcatraz-state"), "ALCATRAZ_WORKSPACE="+ws+"\n")
	t.Setenv("ALCATRAZ_CHECKPOINT_HOME", filepath.Join(t.TempDir(), "cp"))
	t.Setenv("ALCATRAZ_MOD_CHECKPOINTS", "")
	os.Unsetenv("ALCATRAZ_MOD_CHECKPOINTS")
	t.Setenv("ALCATRAZ_AUTO_CHECKPOINT", "1")
	return root, ws
}

func TestAutoSnapshotsTheSavedWorkspace(t *testing.T) {
	root, ws := projectWith(t, "")
	Auto(root, "auto: session start")
	entries, err := (Store{Home: DefaultHome(), Workspace: ws}).List()
	if err != nil || len(entries) != 1 || entries[0].Subject != "auto: session start" {
		t.Fatalf("List = %+v, %v", entries, err)
	}
}

func TestAutoRespectsTheSwitches(t *testing.T) {
	root, ws := projectWith(t, "ALCATRAZ_MOD_CHECKPOINTS=off\n")
	Auto(root, "x")
	if _, err := (Store{Home: DefaultHome(), Workspace: ws}).List(); err == nil {
		t.Fatal("ran with the module off")
	}
	root, ws = projectWith(t, "")
	t.Setenv("ALCATRAZ_AUTO_CHECKPOINT", "0")
	Auto(root, "x")
	if _, err := (Store{Home: DefaultHome(), Workspace: ws}).List(); err == nil {
		t.Fatal("ran with ALCATRAZ_AUTO_CHECKPOINT=0")
	}
}

func TestAutoIsQuietForANonGitWorkspace(t *testing.T) {
	root, ws := projectWith(t, "")
	if err := os.RemoveAll(filepath.Join(ws, ".git")); err != nil {
		t.Fatal(err)
	}
	Auto(root, "x") // must neither panic nor create a store
	if m, _ := filepath.Glob(filepath.Join(DefaultHome(), "*")); len(m) != 0 {
		t.Fatalf("a store was created for a non-git workspace: %v", m)
	}
}

func TestWriteCreateListRollback(t *testing.T) {
	_, ws := projectWith(t, "")
	s := Store{Home: DefaultHome(), Workspace: ws}
	var b strings.Builder

	if err := WriteList(&b, s); err != nil || !strings.Contains(b.String(), "[WARN] No checkpoints yet. Create one with: alcatraz checkpoint") {
		t.Fatalf("empty list: %q, %v", b.String(), err)
	}
	b.Reset()
	if err := WriteCreate(&b, s, "first"); err != nil || !strings.Contains(b.String(), "[✓] Checkpoint created: ") || !strings.HasSuffix(strings.TrimSpace(b.String()), " - first") {
		t.Fatalf("create: %q, %v", b.String(), err)
	}
	b.Reset()
	if err := WriteCreate(&b, s, "again"); err != nil || strings.TrimSpace(b.String()) != "[INFO] Checkpoint skipped - no changes since the last one" {
		t.Fatalf("skip: %q, %v", b.String(), err)
	}
	b.Reset()
	if err := WriteList(&b, s); err != nil || !strings.Contains(b.String(), "[INFO] Checkpoints for "+ws+" (1 = most recent):") || !strings.Contains(b.String(), "  1. ") {
		t.Fatalf("list: %q, %v", b.String(), err)
	}
	write(t, filepath.Join(ws, "a.txt"), "v2")
	b.Reset()
	if err := WriteRollback(&b, s, ""); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[✓] Workspace restored to checkpoint ", "[INFO] Undo with: alcatraz rollback "} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("rollback output lacks %q:\n%s", want, b.String())
		}
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(got) != "v1" {
		t.Errorf("a.txt = %q", got)
	}
}
