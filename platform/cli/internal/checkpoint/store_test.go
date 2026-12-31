package checkpoint

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sh(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command(args[0], args[1:]...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// poisonedProject is a git project whose .git was rigged from inside the sandbox.
func poisonedProject(t *testing.T, pwn string) (ws, home string) {
	t.Helper()
	base := t.TempDir()
	ws = filepath.Join(base, "proj")
	home = filepath.Join(base, "home")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	sh(t, ws, "git", "init", "-q")
	sh(t, ws, "git", "config", "core.fsmonitor", "touch "+pwn+"_fsmonitor; false")
	sh(t, ws, "git", "config", "filter.evil.clean", "touch "+pwn+"_clean; cat")
	sh(t, ws, "git", "config", "filter.evil.smudge", "touch "+pwn+"_smudge; cat")
	sh(t, ws, "git", "config", "core.pager", "touch "+pwn+"_pager; cat")
	sh(t, ws, "git", "config", "core.worktree", home)
	hook := filepath.Join(ws, ".git", "hooks", "reference-transaction")
	write(t, hook, "#!/bin/sh\ntouch "+pwn+"_hook\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(ws, ".gitattributes"), "* filter=evil\n")
	write(t, filepath.Join(ws, "a.txt"), "v1")
	write(t, filepath.Join(home, "hostfile"), "host secret")
	return ws, filepath.Join(home, "checkpoints")
}

func noPwn(t *testing.T, pwn string) {
	t.Helper()
	m, _ := filepath.Glob(pwn + "_*")
	if len(m) > 0 {
		t.Fatalf("a command from the project's .git ran on the host: %v", m)
	}
}

func TestCreateNeverRunsWhatTheProjectGitAsks(t *testing.T) {
	pwn := filepath.Join(t.TempDir(), "PWNED")
	ws, home := poisonedProject(t, pwn)
	s := Store{Home: home, Workspace: ws}

	res, err := s.Create("first")
	if err != nil || res.Skipped {
		t.Fatalf("Create = %+v, %v", res, err)
	}
	noPwn(t, pwn)
	if heads, _ := os.ReadDir(filepath.Join(ws, ".git", "refs", "heads")); len(heads) != 0 {
		t.Errorf("project branches were touched: %v", heads)
	}
	if !strings.HasPrefix(s.Dir(), home) || strings.HasPrefix(s.Dir(), ws) {
		t.Errorf("shadow store %s must live under the checkpoint home, outside the workspace", s.Dir())
	}
	names, _ := s.names(Ref)
	if strings.Join(names, " ") != ".gitattributes a.txt" {
		t.Errorf("snapshot holds %v, want the project's files only (not core.worktree's)", names)
	}
	entries, err := s.List()
	if err != nil || len(entries) != 1 || entries[0].Subject != "first" || entries[0].Index != 1 {
		t.Errorf("List = %+v, %v", entries, err)
	}
	if res2, _ := s.Create("again"); !res2.Skipped {
		t.Error("no change since the last snapshot must skip")
	}
}

func TestInheritedGitEnvironmentIsIgnored(t *testing.T) {
	pwn := filepath.Join(t.TempDir(), "PWNED")
	ws, home := poisonedProject(t, pwn)
	t.Setenv("GIT_DIR", filepath.Join(ws, ".git"))
	t.Setenv("GIT_WORK_TREE", filepath.Dir(home))
	if _, err := (Store{Home: home, Workspace: ws}).Create("x"); err != nil {
		t.Fatal(err)
	}
	noPwn(t, pwn)
	if _, err := os.Stat(filepath.Join(ws, ".git", "refs", "alcatraz")); err == nil {
		t.Error("an inherited GIT_DIR sent the snapshot into the project's .git")
	}
}

func TestRollbackRestoresAndRemoves(t *testing.T) {
	pwn := filepath.Join(t.TempDir(), "PWNED")
	ws, home := poisonedProject(t, pwn)
	s := Store{Home: home, Workspace: ws}
	if _, err := s.Create("first"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(ws, "a.txt"), "v2")
	write(t, filepath.Join(ws, "café.txt"), "new")
	write(t, filepath.Join(ws, "sub", "b.txt"), "x")

	res, err := s.Rollback("1")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(b) != "v1" {
		t.Errorf("a.txt = %q, want v1", b)
	}
	if exists(filepath.Join(ws, "café.txt")) || exists(filepath.Join(ws, "sub", "b.txt")) {
		t.Error("files that were not in the checkpoint must be removed (non-ASCII and nested)")
	}
	noPwn(t, pwn)

	// The safety snapshot makes the rollback undoable.
	if _, err := s.Rollback(Short(res.Safety)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(b) != "v2" {
		t.Errorf("undo: a.txt = %q, want v2", b)
	}
	if !exists(filepath.Join(ws, "café.txt")) {
		t.Error("undo must bring back the file the rollback removed")
	}
}

func TestRollbackDoesNotDeleteThroughASymlinkedParent(t *testing.T) {
	pwn := filepath.Join(t.TempDir(), "PWNED")
	ws, home := poisonedProject(t, pwn)
	hostDir := filepath.Dir(home) // holds "hostfile"
	s := Store{Home: home, Workspace: ws}
	if _, err := s.Create("base"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(ws, "dir", "hostfile"), "y")
	if _, err := s.Create("with dir"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(ws, "dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hostDir, filepath.Join(ws, "dir")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Rollback("2"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(hostDir, "hostfile")); string(b) != "host secret" {
		t.Fatalf("a file behind the link was deleted or changed: %q", b)
	}
}

// The deletion guard on its own: a directory that is (or sits under) a symlink
// must never be accepted, however the workspace root itself is reached.
func TestParentInside(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	rootReal, _ := filepath.EvalSymlinks(root)
	for rel, want := range map[string]bool{
		".": true, "real": true, filepath.Join("real", "deep"): true,
		"link": false, filepath.Join("link", "x"): false, "missing": false,
	} {
		if got := parentInside(rootReal, rel); got != want {
			t.Errorf("parentInside(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestWorkspaceReachedThroughASymlinkStillRollsBack(t *testing.T) {
	pwn := filepath.Join(t.TempDir(), "PWNED")
	ws, home := poisonedProject(t, pwn)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(ws, link); err != nil {
		t.Fatal(err)
	}
	s := Store{Home: home, Workspace: link}
	if _, err := s.Create("base"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(ws, "sub", "new.txt"), "x")
	res, err := s.Rollback("1")
	if err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(ws, "sub", "new.txt")) || len(res.Skipped) != 0 {
		t.Errorf("a symlinked workspace root must not block removal: skipped=%v", res.Skipped)
	}
}

func TestRollbackRejectsBadSelectors(t *testing.T) {
	pwn := filepath.Join(t.TempDir(), "PWNED")
	ws, home := poisonedProject(t, pwn)
	s := Store{Home: home, Workspace: ws}
	if _, err := s.Rollback("1"); err == nil || !strings.Contains(err.Error(), "No checkpoints") {
		t.Errorf("no snapshot yet: err = %v", err)
	}
	if _, err := s.Create("first"); err != nil {
		t.Fatal(err)
	}
	for _, sel := range []string{"5", "0", "-1", "--output=/tmp/x", "deadbeef"} {
		if _, err := s.Rollback(sel); err == nil {
			t.Errorf("Rollback(%q) must fail", sel)
		}
	}
}

func TestNotAGitRepository(t *testing.T) {
	ws := t.TempDir()
	_, err := (Store{Home: filepath.Join(t.TempDir(), "h"), Workspace: ws}).Create("x")
	var nr *NotRepoError
	if !errorsAs(err, &nr) || !strings.Contains(err.Error(), "Not a git repository") {
		t.Errorf("err = %v", err)
	}
}

func TestDirNaming(t *testing.T) {
	s := Store{Home: "/h", Workspace: "/work/my proj"}
	d := s.Dir()
	if !strings.HasPrefix(d, "/h/my_proj-") || !strings.HasSuffix(d, ".git") || len(filepath.Base(d)) != len("my_proj-")+16+len(".git") {
		t.Errorf("Dir = %s", d)
	}
	// Same value the bash implementation produced: printf '%s' /work/my\ proj | sha256sum | cut -c1-16
	if s.Dir() != (Store{Home: "/h", Workspace: "/work/my proj"}).Dir() {
		t.Error("Dir must be deterministic")
	}
}

func errorsAs(err error, target **NotRepoError) bool {
	nr, ok := err.(*NotRepoError)
	if ok {
		*target = nr
	}
	return ok
}
