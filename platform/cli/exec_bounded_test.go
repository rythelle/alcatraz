package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRunBoundedSuccess(t *testing.T) {
	var out, errw strings.Builder
	if code := runBounded(exec.Command("true"), 5*time.Second, &out, &errw); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if strings.TrimSpace(out.String()) != "[✓] Command executed" || errw.Len() != 0 {
		t.Errorf("out=%q err=%q", out.String(), errw.String())
	}
}

func TestRunBoundedReportsTheExitCode(t *testing.T) {
	var out, errw strings.Builder
	if code := runBounded(exec.Command("sh", "-c", "exit 3"), 5*time.Second, &out, &errw); code != 3 {
		t.Fatalf("code = %d, want 3", code)
	}
	if strings.TrimSpace(errw.String()) != "[✗] Command failed with code 3" {
		t.Errorf("err=%q", errw.String())
	}
}

func TestRunBoundedKillsAfterTheTimeoutAndReports124(t *testing.T) {
	var out, errw strings.Builder
	start := time.Now()
	code := runBounded(exec.Command("sleep", "30"), time.Second, &out, &errw)
	if code != 124 {
		t.Fatalf("code = %d, want 124", code)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("took %v: the command was not stopped", time.Since(start))
	}
	if strings.TrimSpace(errw.String()) != "[✗] Command exceeded timeout of 1s!" {
		t.Errorf("err=%q", errw.String())
	}
}

func TestExecTimeoutDefaultsTo300Seconds(t *testing.T) {
	t.Setenv("TIMEOUT_SECONDS", "")
	if got := execTimeout(); got != 300*time.Second {
		t.Errorf("default = %v", got)
	}
	t.Setenv("TIMEOUT_SECONDS", "45")
	if got := execTimeout(); got != 45*time.Second {
		t.Errorf("TIMEOUT_SECONDS=45 -> %v", got)
	}
	for _, bad := range []string{"abc", "0", "-5"} {
		t.Setenv("TIMEOUT_SECONDS", bad)
		if got := execTimeout(); got != 300*time.Second {
			t.Errorf("TIMEOUT_SECONDS=%q -> %v, want the default", bad, got)
		}
	}
}
