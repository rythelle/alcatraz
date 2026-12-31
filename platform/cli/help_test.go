package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRootHelpListsTheCommandsAndNoRemovedModule(t *testing.T) {
	clearRemovedEnv(t)
	withProjectRoot(t, t.TempDir())
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	help := out.String()
	for _, want := range []string{"run", "exec", "shell", "stop", "save", "list", "remove", "status", "modules"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
	for _, bad := range []string{"shakedown", "routing", "alcatraz.sh"} {
		if strings.Contains(strings.ToLower(help), bad) {
			t.Errorf("help names %q:\n%s", bad, help)
		}
	}
}
