package modules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEnv(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDefaultsWhenNoEnv(t *testing.T) {
	dir := t.TempDir() // no .env at all
	if !Enabled(dir, "checkpoints") {
		t.Error("checkpoints should default on")
	}
	if Enabled(dir, "spawn") {
		t.Error("spawn should default off")
	}
}

func TestEnvFileOverridesDefault(t *testing.T) {
	dir := writeEnv(t, "ALCATRAZ_MOD_SPAWN=on\nALCATRAZ_MOD_STATS=off\n")
	if !Enabled(dir, "spawn") {
		t.Error(".env should turn spawn on")
	}
	if Enabled(dir, "stats") {
		t.Error(".env should turn stats off")
	}
}

func TestProcessEnvWinsOverFile(t *testing.T) {
	dir := writeEnv(t, "ALCATRAZ_MOD_SPAWN=on\n")
	t.Setenv("ALCATRAZ_MOD_SPAWN", "off")
	if Enabled(dir, "spawn") {
		t.Error("process env (off) must beat .env (on)")
	}
}

func TestInlineCommentIgnored(t *testing.T) {
	dir := writeEnv(t, "ALCATRAZ_MOD_MEGABRAIN=on   # opt-in\n")
	if !Enabled(dir, "megabrain") {
		t.Error("inline comment must not defeat the value")
	}
}

func TestEnsureBlockInjectsOnce(t *testing.T) {
	dir := writeEnv(t, "X=1\n")
	injected, err := EnsureBlock(dir)
	if err != nil || !injected {
		t.Fatalf("expected injection, got injected=%v err=%v", injected, err)
	}
	if !HasBlock(dir) {
		t.Error("block should be present after injection")
	}
	// Second call is a no-op.
	injected2, _ := EnsureBlock(dir)
	if injected2 {
		t.Error("second EnsureBlock should not re-inject")
	}
	// Injected safety net is on, opt-in off.
	if !Enabled(dir, "sessions") || Enabled(dir, "spawn") {
		t.Error("injected defaults wrong")
	}
}

func TestEnsureBlockSkipsMissingEnv(t *testing.T) {
	dir := t.TempDir() // no .env
	injected, err := EnsureBlock(dir)
	if err != nil || injected {
		t.Errorf("no .env should mean no injection, got injected=%v err=%v", injected, err)
	}
}

func TestSetInEnvUpdatesAndAppends(t *testing.T) {
	dir := writeEnv(t, "ALCATRAZ_MOD_SPAWN=off\n")
	if err := SetInEnv(dir, "spawn", true); err != nil {
		t.Fatal(err)
	}
	if !Enabled(dir, "spawn") {
		t.Error("SetInEnv should have turned spawn on")
	}
	// megabrain line doesn't exist yet — should be appended.
	if err := SetInEnv(dir, "megabrain", true); err != nil {
		t.Fatal(err)
	}
	if !Enabled(dir, "megabrain") {
		t.Error("SetInEnv should append and enable megabrain")
	}
}

func TestSetInEnvUpdatesTheProcessEnvironment(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ALCATRAZ_MOD_WEBSEARCH", "")
	Export(root) // websearch defaults off: the process env now says off
	if Enabled(root, "websearch") {
		t.Fatal("precondition: websearch should start off")
	}
	if err := SetInEnv(root, "websearch", true); err != nil {
		t.Fatal(err)
	}
	if !Enabled(root, "websearch") {
		t.Fatal("toggle saved to .env but the exported env still says off")
	}
	if got := os.Getenv("ALCATRAZ_MOD_WEBSEARCH"); got != "on" {
		t.Fatalf("ALCATRAZ_MOD_WEBSEARCH = %q", got)
	}
}

// unsetEnv clears a variable for this test and restores it afterwards.
func unsetEnv(t *testing.T, names ...string) {
	t.Helper()
	for _, n := range names {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
}

func TestRemovedModulesAreNoLongerModules(t *testing.T) {
	for _, key := range []string{"shakedown", "routing"} {
		if _, ok := Get(key); ok {
			t.Errorf("%s was removed but is still a module", key)
		}
		if !IsRemoved(key) {
			t.Errorf("IsRemoved(%q) = false", key)
		}
	}
	if IsRemoved("spawn") {
		t.Error("spawn is a live module, not a removed one")
	}
}

func TestRemovedMessage(t *testing.T) {
	want := "module 'routing' was removed; you can delete ALCATRAZ_MOD_ROUTING from .env"
	if got := RemovedMessage("routing"); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestLeftoverRemovedFromEnvFile(t *testing.T) {
	unsetEnv(t, "ALCATRAZ_MOD_SHAKEDOWN", "ALCATRAZ_MOD_ROUTING")
	dir := writeEnv(t, "ALCATRAZ_MOD_SPAWN=on\nALCATRAZ_MOD_ROUTING=on   # opt-in\n")
	got := LeftoverRemoved(dir)
	if len(got) != 1 || got[0] != "routing" {
		t.Errorf("LeftoverRemoved = %v, want [routing]", got)
	}
}

func TestLeftoverRemovedFromProcessEnv(t *testing.T) {
	unsetEnv(t, "ALCATRAZ_MOD_ROUTING")
	t.Setenv("ALCATRAZ_MOD_SHAKEDOWN", "off")
	got := LeftoverRemoved(t.TempDir()) // no .env at all
	if len(got) != 1 || got[0] != "shakedown" {
		t.Errorf("LeftoverRemoved = %v, want [shakedown]", got)
	}
}

// A commented-out line is not a setting: nothing to warn about.
func TestLeftoverRemovedIgnoresCommentedOutLine(t *testing.T) {
	unsetEnv(t, "ALCATRAZ_MOD_SHAKEDOWN", "ALCATRAZ_MOD_ROUTING")
	dir := writeEnv(t, "#ALCATRAZ_MOD_ROUTING=on\n# ALCATRAZ_MOD_SHAKEDOWN=on\n")
	if got := LeftoverRemoved(dir); len(got) != 0 {
		t.Errorf("LeftoverRemoved = %v, want none for commented-out lines", got)
	}
}

func TestLeftoverRemovedNoneWhenClean(t *testing.T) {
	unsetEnv(t, "ALCATRAZ_MOD_SHAKEDOWN", "ALCATRAZ_MOD_ROUTING")
	dir := writeEnv(t, "ALCATRAZ_MOD_SPAWN=on\n")
	if got := LeftoverRemoved(dir); len(got) != 0 {
		t.Errorf("LeftoverRemoved = %v, want none", got)
	}
}

func TestEnsureBlockOmitsRemovedModules(t *testing.T) {
	dir := writeEnv(t, "X=1\n")
	if _, err := EnsureBlock(dir); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".env"))
	for _, unwanted := range []string{"SHAKEDOWN", "ROUTING"} {
		if strings.Contains(string(data), unwanted) {
			t.Errorf("fresh module block still names %s:\n%s", unwanted, data)
		}
	}
}

// .env holds the user's keys. Created by the CLI, it is private to the user.
func TestEnvFileIsCreatedPrivate(t *testing.T) {
	dir := t.TempDir() // no .env yet
	if err := SetInEnv(dir, "spawn", true); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(dir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf(".env mode = %v, want 0600", st.Mode().Perm())
	}
}
