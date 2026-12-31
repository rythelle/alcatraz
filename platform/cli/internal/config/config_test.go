package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSavedWorkspaceHasNoDefault(t *testing.T) {
	t.Setenv("ALCATRAZ_WORKSPACE", "")
	os.Unsetenv("ALCATRAZ_WORKSPACE")
	root := t.TempDir()
	s := NewState(root)
	if ws, ok := s.SavedWorkspace(); ok || ws != "" {
		t.Fatalf("fresh install reported a saved workspace: %q", ws)
	}
	if got := s.GetWorkspace(); got != filepath.Join(root, "project") {
		t.Fatalf("GetWorkspace default = %q", got)
	}
	if err := os.WriteFile(s.StateFile, []byte("ALCATRAZ_WORKSPACE=/w/p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ws, ok := s.SavedWorkspace(); !ok || ws != "/w/p" {
		t.Fatalf("SavedWorkspace = %q %v", ws, ok)
	}
}

func clearAPIKeys(t *testing.T) {
	t.Helper()
	for _, k := range []string{"ANTHROPIC_API_KEY", "GOOGLE_API_KEY", "OPENAI_API_KEY", "OPENCODE_API_KEY"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
}

// A key's VALUE must never be part of what is handed to `docker exec`: argv is
// readable by every local user (ps, /proc/<pid>/cmdline).
func TestCollectAPIEnvArgsReturnsNamesNotValues(t *testing.T) {
	clearAPIKeys(t)
	t.Setenv("OPENAI_API_KEY", "sk-secret-2")
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret-1")
	got := CollectAPIEnvArgs()
	want := []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CollectAPIEnvArgs = %v, want %v", got, want)
	}
	for _, a := range got {
		if strings.Contains(a, "sk-secret") || strings.Contains(a, "=") {
			t.Errorf("%q carries a value", a)
		}
	}
}

func TestCollectAPIEnvArgsSkipsUnsetAndEmpty(t *testing.T) {
	clearAPIKeys(t)
	t.Setenv("GOOGLE_API_KEY", "")
	if got := CollectAPIEnvArgs(); len(got) != 0 {
		t.Errorf("CollectAPIEnvArgs = %v, want none", got)
	}
}

func TestGetWorkspacePrecedence(t *testing.T) {
	t.Setenv("ALCATRAZ_WORKSPACE", "")
	os.Unsetenv("ALCATRAZ_WORKSPACE")
	root := t.TempDir()
	s := NewState(root)
	if got := s.GetWorkspace(); got != filepath.Join(root, "project") {
		t.Fatalf("default = %q", got)
	}
	t.Setenv("ALCATRAZ_WORKSPACE", "/from/env")
	if got := s.GetWorkspace(); got != "/from/env" {
		t.Fatalf("env = %q", got)
	}
	if err := os.WriteFile(s.StateFile, []byte("ALCATRAZ_WORKSPACE=/from/state\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.GetWorkspace(); got != "/from/state" {
		t.Fatalf("the state file must win over the environment, got %q", got)
	}
}

// The state file is data. A path with spaces or $(…) is returned verbatim and
// nothing runs.
func TestStateFileIsParsedNeverExecuted(t *testing.T) {
	t.Setenv("ALCATRAZ_WORKSPACE", "")
	os.Unsetenv("ALCATRAZ_WORKSPACE")
	root, pwn := t.TempDir(), filepath.Join(t.TempDir(), "PWNED")
	s := NewState(root)
	hostile := "/w/My Proj/a$(touch " + pwn + ")b`touch " + pwn + "`;touch " + pwn
	if err := os.WriteFile(s.StateFile, []byte("ALCATRAZ_WORKSPACE="+hostile+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.GetWorkspace(); got != hostile {
		t.Errorf("GetWorkspace = %q, want the literal line", got)
	}
	if _, err := os.Stat(pwn); err == nil {
		t.Fatal("the state file's contents were executed")
	}
}

func TestLoadEnvWorkspace(t *testing.T) {
	root := t.TempDir()
	if got := LoadEnvWorkspace(root); got != "" {
		t.Errorf("no .env -> %q", got)
	}
	for body, want := range map[string]string{
		"ALCATRAZ_WORKSPACE=/abs/project\n": "/abs/project",
		"ALCATRAZ_WORKSPACE=project\n":      filepath.Join(root, "project"),
		"OTHER_VAR=value\n":                 "",
	} {
		if err := os.WriteFile(filepath.Join(root, ".env"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := LoadEnvWorkspace(root); got != want {
			t.Errorf("%q -> %q, want %q", body, got, want)
		}
	}
}

func TestSetWorkspaceRoundTrips(t *testing.T) {
	t.Setenv("ALCATRAZ_WORKSPACE", "")
	os.Unsetenv("ALCATRAZ_WORKSPACE")
	s := NewState(t.TempDir())
	if err := s.SetWorkspace("/w/p"); err != nil {
		t.Fatal(err)
	}
	if got := s.GetWorkspace(); got != "/w/p" {
		t.Errorf("GetWorkspace = %q", got)
	}
}
