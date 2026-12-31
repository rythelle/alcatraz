package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeRootKeepsASourceCheckout(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "docker-compose.go.yml"), nil, 0o644)
	got, err := runtimeRoot(root, []string{"run"}, true, func() (string, error) {
		t.Fatal("must not download when a checkout is found")
		return "", nil
	})
	if err != nil || got != root {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestRuntimeRootUnpacksForAReleaseBinaryOutsideACheckout(t *testing.T) {
	got, err := runtimeRoot(t.TempDir(), []string{"run"}, true, func() (string, error) { return "/rt/v1", nil })
	if err != nil || got != "/rt/v1" {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := runtimeRoot(t.TempDir(), []string{"run"}, true, func() (string, error) { return "", errors.New("offline") }); err == nil {
		t.Error("a failed download must surface")
	}
}

func TestRuntimeRootIsSkippedForADevBuildAndForVersionAndHelp(t *testing.T) {
	cwd := t.TempDir()
	for name, c := range map[string]struct {
		args    []string
		release bool
	}{
		"dev":     {[]string{"run"}, false},
		"version": {[]string{"version"}, true},
		"help":    {[]string{"--help"}, true},
		"bare":    {nil, true}, // the TUI still needs a root, see below
	} {
		called := false
		got, _ := runtimeRoot(cwd, c.args, c.release, func() (string, error) { called = true; return "/rt", nil })
		if name == "bare" {
			if !called || got != "/rt" {
				t.Errorf("bare: the TUI needs the runtime (called=%v got=%q)", called, got)
			}
			continue
		}
		if called || got != cwd {
			t.Errorf("%s: must not download (called=%v got=%q)", name, called, got)
		}
	}
}
