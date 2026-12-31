// Package checkpoint snapshots a workspace into a host-only shadow git
// repository, lists the snapshots and rolls the files back to one.
//
// The workspace is mounted read-write in the sandbox, so its .git/config is
// attacker-controlled. Every git call here therefore points GIT_DIR at the
// shadow repo (never at the project's .git), drops every inherited GIT_*
// variable, ignores system and global config, and pins the settings that can
// run a command (fsmonitor, hooks, pager) off.
package checkpoint

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Ref is the ref inside the shadow repo that holds the snapshot chain.
const Ref = "refs/alcatraz/checkpoints"

// ErrNoGit means git is not installed on the host.
var ErrNoGit = errors.New("git not found on the host - checkpoints unavailable")

// ErrNoCheckpoints means the shadow repo has no snapshot yet.
var ErrNoCheckpoints = errors.New("no checkpoints yet")

// NotRepoError means the workspace has no .git, so checkpoints are off for it.
type NotRepoError struct{ Workspace string }

func (e *NotRepoError) Error() string {
	return fmt.Sprintf("Not a git repository: %s (run 'git init' there to enable checkpoints)", e.Workspace)
}

// Store is the shadow repository of one workspace.
type Store struct {
	Home      string // directory that holds every shadow repo
	Workspace string // absolute path of the workspace
}

// DefaultHome is $ALCATRAZ_CHECKPOINT_HOME, else ~/.alcatraz/checkpoints.
func DefaultHome() string {
	if h := os.Getenv("ALCATRAZ_CHECKPOINT_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".alcatraz", "checkpoints")
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// Dir is the shadow git dir: <name>-<first 16 hex of sha256(workspace)>.git.
// Same naming as the bash implementation, so existing snapshots stay visible.
func (s Store) Dir() string {
	sum := sha256.Sum256([]byte(s.Workspace))
	name := unsafeName.ReplaceAllString(filepath.Base(s.Workspace), "_")
	// Absolute: git runs with -C <workspace>, so a relative GIT_DIR would be
	// resolved inside the workspace, which the sandbox can write to.
	home, err := filepath.Abs(s.Home)
	if err != nil {
		home = s.Home
	}
	return filepath.Join(home, name+"-"+hex.EncodeToString(sum[:])[:16]+".git")
}

// cleanEnv is the process environment without any GIT_* variable.
func cleanEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			out = append(out, kv)
		}
	}
	return out
}

func (s Store) git(extraEnv []string, args ...string) (string, error) {
	full := []string{
		"-C", s.Workspace,
		"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.pager=cat",
		"-c", "core.untrackedCache=false", "-c", "gc.auto=0", "-c", "maintenance.auto=false",
		"-c", "core.quotePath=false",
	}
	cmd := exec.Command("git", append(full, args...)...)
	cmd.Env = append(cleanEnv(),
		"GIT_DIR="+s.Dir(), "GIT_WORK_TREE="+s.Workspace,
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(cmd.Env, extraEnv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// usable checks git and the workspace, and creates the shadow repo on first use.
func (s Store) usable() error {
	if _, err := exec.LookPath("git"); err != nil {
		return ErrNoGit
	}
	if _, err := os.Stat(filepath.Join(s.Workspace, ".git")); err != nil {
		return &NotRepoError{Workspace: s.Workspace}
	}
	if within(s.Workspace, s.Home) {
		return fmt.Errorf("the checkpoint store %s is inside the workspace %s: the sandbox could rewrite it", s.Home, s.Workspace)
	}
	if err := s.initShadow(); err != nil {
		return fmt.Errorf("could not create the checkpoint store in %s: %w", s.Home, err)
	}
	return nil
}

func (s Store) initShadow() error {
	dir := s.Dir()
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return nil
	}
	if err := os.MkdirAll(s.Home, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(s.Home, 0o700)
	init := exec.Command("git", "init", "-q", "--bare", dir)
	init.Env = append(cleanEnv(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := init.CombinedOutput(); err != nil {
		return fmt.Errorf("git init: %w: %s", err, strings.TrimSpace(string(out)))
	}
	cfg := exec.Command("git", "--git-dir="+dir, "config", "core.bare", "false")
	cfg.Env = append(cleanEnv(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cfg.CombinedOutput(); err != nil {
		return fmt.Errorf("git config: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return os.WriteFile(filepath.Join(dir, "alcatraz-workspace"), []byte(s.Workspace+"\n"), 0o600)
}

// head returns the commit Ref points at, or "" when there is none yet.
func (s Store) head() string {
	out, err := s.git(nil, "rev-parse", "-q", "--verify", Ref)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Result is the outcome of Create.
type Result struct {
	Commit  string // full hash of the new snapshot (or of the unchanged latest one)
	Skipped bool   // true when nothing changed since the last snapshot
}

// Create snapshots the workspace (respecting its .gitignore) onto Ref.
func (s Store) Create(msg string) (Result, error) {
	if err := s.usable(); err != nil {
		return Result{}, err
	}
	if _, err := s.git(nil, "add", "-A"); err != nil {
		return Result{}, fmt.Errorf("checkpoint failed while reading the workspace: %w", err)
	}
	treeOut, err := s.git(nil, "write-tree")
	if err != nil {
		return Result{}, err
	}
	tree := strings.TrimSpace(treeOut)

	parent := s.head()
	if parent != "" {
		pt, err := s.git(nil, "rev-parse", parent+"^{tree}")
		if err == nil && strings.TrimSpace(pt) == tree {
			return Result{Commit: parent, Skipped: true}, nil
		}
	}
	args := []string{"commit-tree", tree}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	args = append(args, "-m", msg)
	commitOut, err := s.git([]string{
		"GIT_AUTHOR_NAME=alcatraz", "GIT_AUTHOR_EMAIL=checkpoint@alcatraz.local",
		"GIT_COMMITTER_NAME=alcatraz", "GIT_COMMITTER_EMAIL=checkpoint@alcatraz.local",
	}, args...)
	if err != nil {
		return Result{}, err
	}
	commit := strings.TrimSpace(commitOut)
	if _, err := s.git(nil, "update-ref", Ref, commit); err != nil {
		return Result{}, err
	}
	return Result{Commit: commit}, nil
}

// Entry is one line of List.
type Entry struct {
	Index   int // 1 = most recent
	Hash    string
	Date    string
	Subject string
}

// List returns the snapshots, newest first. ErrNoCheckpoints when there is none.
func (s Store) List() ([]Entry, error) {
	if err := s.usable(); err != nil {
		return nil, err
	}
	if s.head() == "" {
		return nil, ErrNoCheckpoints
	}
	out, err := s.git(nil, "log", "--format=%h%x1f%ad%x1f%s", "--date=format:%Y-%m-%d %H:%M", Ref)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for i, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		f := strings.SplitN(line, "\x1f", 3)
		if len(f) != 3 {
			continue
		}
		entries = append(entries, Entry{Index: i + 1, Hash: f[0], Date: f[1], Subject: f[2]})
	}
	return entries, nil
}

// Line renders an entry the way `alcatraz checkpoints` prints it.
func (e Entry) Line() string {
	return fmt.Sprintf("%3d. %s  %s  %s", e.Index, e.Hash, e.Date, e.Subject)
}

// RollbackResult is the outcome of Rollback.
type RollbackResult struct {
	Target  string   // full hash restored
	Safety  string   // full hash of the snapshot taken first; roll back to it to undo
	Skipped []string // files left alone because a parent directory is a symlink
}

// Rollback restores the workspace files to a snapshot: "1" (default) is the
// latest, N counts back, anything else is a commit hash. Only files change;
// the project's branches, index and history are never touched. A snapshot of
// the current state is taken first, so a rollback can itself be undone.
func (s Store) Rollback(sel string) (RollbackResult, error) {
	if sel == "" {
		sel = "1"
	}
	if err := s.usable(); err != nil {
		return RollbackResult{}, err
	}
	if s.head() == "" {
		return RollbackResult{}, errors.New("No checkpoints to roll back to.")
	}

	var target string
	if n, err := strconv.Atoi(sel); err == nil && !strings.HasPrefix(sel, "-") && !strings.HasPrefix(sel, "+") {
		out, gerr := "", error(nil)
		if n >= 1 {
			out, gerr = s.git(nil, "rev-parse", "-q", "--verify", fmt.Sprintf("%s~%d", Ref, n-1))
		}
		if n < 1 || gerr != nil {
			return RollbackResult{}, fmt.Errorf("Checkpoint #%s not found. See: alcatraz checkpoints", sel)
		}
		target = strings.TrimSpace(out)
	} else {
		// A name that starts with '-' would be read as an option.
		out, gerr := "", error(errors.New("option-like"))
		if !strings.HasPrefix(sel, "-") {
			out, gerr = s.git(nil, "rev-parse", "-q", "--verify", sel+"^{commit}")
		}
		if gerr != nil {
			return RollbackResult{}, fmt.Errorf("Commit not found: %s", sel)
		}
		target = strings.TrimSpace(out)
	}

	if _, err := s.Create("auto: before rollback to " + short(target)); err != nil {
		return RollbackResult{}, fmt.Errorf("could not take the safety checkpoint, nothing was changed: %w", err)
	}
	safety := s.head()

	if _, err := s.git(nil, "restore", "--source="+target, "--worktree", "--", ":/"); err != nil {
		return RollbackResult{}, err
	}

	// Delete files that exist now but were not in the target. The safety
	// snapshot just captured "now" (untracked, non-ignored files included),
	// so its tree is the authoritative list.
	now, err := s.names(safety)
	if err != nil {
		return RollbackResult{}, err
	}
	then, err := s.names(target)
	if err != nil {
		return RollbackResult{}, err
	}
	keep := make(map[string]bool, len(then))
	for _, f := range then {
		keep[f] = true
	}
	res := RollbackResult{Target: target, Safety: safety}
	rootReal, rerr := filepath.EvalSymlinks(s.Workspace)
	for _, f := range now {
		if keep[f] {
			continue
		}
		path := filepath.Join(s.Workspace, filepath.FromSlash(f))
		if _, err := os.Lstat(path); err != nil {
			continue // already gone
		}
		if rerr != nil || !parentInside(rootReal, filepath.Dir(filepath.FromSlash(f))) {
			res.Skipped = append(res.Skipped, f)
			continue
		}
		_ = os.Remove(path)
	}
	return res, nil
}

// names lists every file recorded in a commit's tree (NUL-separated, so any
// file name round-trips).
func (s Store) names(commit string) ([]string, error) {
	out, err := s.git(nil, "ls-tree", "-r", "-z", "--name-only", commit)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range strings.Split(out, "\x00") {
		if n != "" {
			names = append(names, n)
		}
	}
	return names, nil
}

// parentInside reports whether relDir, taken from the real workspace root,
// resolves to itself: no component of it is a symlink, so deleting a file in
// it cannot reach outside the workspace.
func parentInside(rootReal, relDir string) bool {
	want := filepath.Join(rootReal, relDir)
	got, err := filepath.EvalSymlinks(want)
	return err == nil && got == want
}

func short(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// Short is the 7-character form used in messages.
func Short(hash string) string { return short(hash) }

// within reports whether child is parent or lies under it, symlinks resolved
// (a path that does not exist yet is resolved through its nearest parent).
func within(parent, child string) bool {
	p, c := resolve(parent), resolve(child)
	rel, err := filepath.Rel(p, c)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolve(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	rest := ""
	for {
		if r, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return filepath.Join(path, rest)
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = parent
	}
}
