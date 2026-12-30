package checkpoint

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeRoot builds a project root whose alcatraz.sh records its arguments.
func fakeRoot(t *testing.T, env string) (root, log string) {
	t.Helper()
	root = t.TempDir()
	log = filepath.Join(root, "calls")
	script := "#!/bin/bash\necho \"$*\" >> " + log + "\n"
	if err := os.WriteFile(filepath.Join(root, "alcatraz.sh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, log
}

func TestAutoCallsTheScript(t *testing.T) {
	t.Setenv("ALCATRAZ_MOD_CHECKPOINTS", "")
	os.Unsetenv("ALCATRAZ_MOD_CHECKPOINTS")
	t.Setenv("ALCATRAZ_AUTO_CHECKPOINT", "1")
	root, log := fakeRoot(t, "")
	Auto(root, "auto: session start")
	b, _ := os.ReadFile(log)
	if string(b) != "checkpoint auto: session start\n" {
		t.Fatalf("calls = %q", b)
	}
}

func TestAutoRespectsTheSwitches(t *testing.T) {
	os.Unsetenv("ALCATRAZ_MOD_CHECKPOINTS")
	root, log := fakeRoot(t, "ALCATRAZ_MOD_CHECKPOINTS=off\n")
	Auto(root, "x")
	if _, err := os.Stat(log); err == nil {
		t.Fatal("ran with the module off")
	}
	t.Setenv("ALCATRAZ_AUTO_CHECKPOINT", "0")
	root, log = fakeRoot(t, "")
	Auto(root, "x")
	if _, err := os.Stat(log); err == nil {
		t.Fatal("ran with ALCATRAZ_AUTO_CHECKPOINT=0")
	}
}
