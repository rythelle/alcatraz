package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func clearRemovedEnv(t *testing.T) {
	t.Helper()
	for _, n := range []string{"ALCATRAZ_MOD_SHAKEDOWN", "ALCATRAZ_MOD_ROUTING"} {
		t.Setenv(n, "")
		os.Unsetenv(n)
	}
}

// withProjectRoot points the package-level projectRoot at dir for one test.
func withProjectRoot(t *testing.T, dir string) {
	t.Helper()
	old := projectRoot
	projectRoot = dir
	t.Cleanup(func() { projectRoot = old })
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	return string(out)
}

func TestWarnRemovedModulesOneLinePerModule(t *testing.T) {
	clearRemovedEnv(t)
	t.Setenv("ALCATRAZ_MOD_SHAKEDOWN", "on")
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("ALCATRAZ_MOD_ROUTING=off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	warnRemovedModules(&buf, root)
	want := "module 'shakedown' was removed; you can delete ALCATRAZ_MOD_SHAKEDOWN from .env\n" +
		"module 'routing' was removed; you can delete ALCATRAZ_MOD_ROUTING from .env\n"
	if buf.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestWarnRemovedModulesSilentWhenClean(t *testing.T) {
	clearRemovedEnv(t)
	var buf bytes.Buffer
	warnRemovedModules(&buf, t.TempDir())
	if buf.Len() != 0 {
		t.Errorf("no leftover keys, yet printed %q", buf.String())
	}
}

func TestModulesCmdRejectsRemovedModule(t *testing.T) {
	clearRemovedEnv(t)
	withProjectRoot(t, t.TempDir())
	cmd := modulesCmd()
	cmd.SetArgs([]string{"routing", "on"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	var err error
	captureStdout(t, func() { err = cmd.Execute() })
	want := "module 'routing' was removed; you can delete ALCATRAZ_MOD_ROUTING from .env"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	if _, statErr := os.Stat(filepath.Join(projectRoot, ".env")); !os.IsNotExist(statErr) {
		t.Error("a removed module must not be written to .env")
	}
}

func TestModulesCmdListOmitsRemovedModules(t *testing.T) {
	clearRemovedEnv(t)
	withProjectRoot(t, t.TempDir())
	cmd := modulesCmd()
	cmd.SetArgs(nil)
	out := captureStdout(t, func() {
		if err := cmd.Execute(); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "spawn") {
		t.Fatalf("list looks empty:\n%s", out)
	}
	for _, unwanted := range []string{"shakedown", "routing"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("list still shows %s:\n%s", unwanted, out)
		}
	}
}
