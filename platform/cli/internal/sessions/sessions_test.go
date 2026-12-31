package sessions

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alcatraz/alcatraz/cli/internal/docker"
)

func TestParseSortsNewestFirstAndSkipsNoise(t *testing.T) {
	out := "some stderr noise\n" +
		"Codex\t\t\t100\t2 session(s)\tcodex resume\t\n" +
		"Claude\tabc\t/w/p\t200\tp\tcd /w/p; claude --resume abc\tFix the bug\n" +
		"\t\t\t\t\t\n"
	got := Parse(out)
	if len(got) != 2 || got[0].Tool != "Claude" || got[1].Tool != "Codex" {
		t.Fatalf("Parse = %+v", got)
	}
	if got[0].Title != "Fix the bug" || got[1].Title != "2 session(s)" {
		t.Errorf("titles: %q / %q (an empty TITLE falls back to LABEL)", got[0].Title, got[1].Title)
	}
}

func TestRender(t *testing.T) {
	items := Parse("Claude\tabc\t/w/p\t1783218780\tp\tclaude --resume abc\tFix the bug\n" +
		"Gemini\trelease\t\t1783200000\ttag: release\tgemini\t\n")
	var b strings.Builder
	Render(&b, items, time.UTC)
	want := `Resumable AI sessions (survive stop/run cycles; wiped by 'clean'):

Claude Code   resume with: claude --continue (latest) | claude --resume (picker)
  Fix the bug  (p, last 2026-07-05 02:33)

Codex         resume with: codex resume
  (none)

Gemini CLI    resume with: gemini, then /chat resume <tag> (save with /chat save <tag>)
  tag: release  (last 2026-07-04 21:20)

opencode      resume with: opencode --continue (latest) | opencode --session <id>
  (none)
`
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

// fakeDocker puts a `docker` on PATH that reports the alcatraz service as
// running (or not) and answers `exec` with a TSV row, recording its args.
func fakeDocker(t *testing.T, running bool) (c *docker.Compose, calls string) {
	t.Helper()
	dir := t.TempDir()
	calls = filepath.Join(dir, "calls")
	ps := `echo "alcatraz running"`
	if !running {
		ps = `:`
	}
	script := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n" +
		" *\" ps \"*) " + ps + " ;;\n" +
		" *\" exec \"*) printf 'Claude\\tabc\\t/w/p\\t200\\tp\\tclaude --resume abc\\tFix\\n' ;;\n" +
		"esac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return &docker.Compose{ProjectRoot: t.TempDir(), DC: "docker compose",
		ComposeFile: "c.yml", OverrideFile: "/nonexistent/o.yml"}, calls
}

func TestFetchRunsTheHelperWithoutAShell(t *testing.T) {
	c, calls := fakeDocker(t, true)
	got, err := Fetch(c)
	if err != nil || len(got) != 1 || got[0].ID != "abc" {
		t.Fatalf("Fetch = %+v, %v", got, err)
	}
	b, _ := os.ReadFile(calls)
	if !strings.Contains(string(b), "exec -T alcatraz alcatraz-helper sessions") {
		t.Errorf("the helper must run as a direct exec, got:\n%s", b)
	}
	if strings.Contains(string(b), "bash") {
		t.Errorf("no shell may be involved:\n%s", b)
	}
}

func TestFetchWhenTheSandboxIsDown(t *testing.T) {
	c, _ := fakeDocker(t, false)
	if _, err := Fetch(c); !errors.Is(err, ErrNotRunning) {
		t.Errorf("err = %v, want ErrNotRunning", err)
	}
}
