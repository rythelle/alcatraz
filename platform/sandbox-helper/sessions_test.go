package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── sessions ────────────────────────────────────────────────────────────────

func claudeFixture(t *testing.T, home, id string, lines ...string) {
	writeFile(t, filepath.Join(home, ".claude", "projects", "-workspace-projects-app", id+".jsonl"), strings.Join(lines, "\n")+"\n")
}

const (
	cMeta   = `{"type":"user","isMeta":true,"cwd":"/workspace/projects/app","message":{"role":"user","content":"<local-command-caveat>x</local-command-caveat>"}}`
	cPrompt = `{"type":"user","cwd":"/workspace/projects/app","message":{"role":"user","content":"Corrigir o \"bug\" de\tacentuação\nno login — já"}}`
	cAI     = `{"type":"ai-title","aiTitle":"Fix login accents"}`
	cRename = `{"type":"custom-title","customTitle":"My renamed session"}`
)

func sessionTitles(t *testing.T, home string, tasks map[string]string) map[string]sessionRow {
	t.Helper()
	out := map[string]sessionRow{}
	for _, r := range append(claudeSessions(home, tasks), codexSessions(home, tasks)...) {
		out[r.ID] = r
	}
	return out
}

func TestSessionTitleCascadeClaude(t *testing.T) {
	home := t.TempDir()
	claudeFixture(t, home, "s1", cMeta, cPrompt, cAI, cRename, `{"type":"custom-title","customTitle":"Second rename wins"}`)
	claudeFixture(t, home, "s2", cMeta, cPrompt, cAI)
	claudeFixture(t, home, "s3", cMeta, cPrompt, cAI)
	claudeFixture(t, home, "s4", cMeta, cPrompt)
	claudeFixture(t, home, "s5", cMeta, `{not json`, `{"type":"user","cwd":"/workspace/projects/app"}`)

	rows := sessionTitles(t, home, map[string]string{"s2": "login-accents", "s1": "ignored-task"})
	for id, want := range map[string]string{
		"s1": "Second rename wins",                           // 1 manual title beats everything
		"s2": "login-accents",                                // 2 Mega Brain task
		"s3": "Fix login accents",                            // 3 generated summary
		"s4": `Corrigir o "bug" de acentuação no login — já`, // 4 first prompt, sanitized
		"s5": "app",                                          // 5 project name; corrupt line skipped
	} {
		if got := rows[id].Title; got != want {
			t.Errorf("%s title = %q, want %q", id, got, want)
		}
	}
	if r := rows["s4"]; r.Cwd != "/workspace/projects/app" || !strings.Contains(r.Resume, "claude --resume s4") {
		t.Errorf("resume row wrong: %+v", r)
	}
}

func TestSessionFirstPromptIsClipped(t *testing.T) {
	home := t.TempDir()
	claudeFixture(t, home, "long", `{"type":"user","cwd":"/w","message":{"role":"user","content":[{"type":"text","text":"`+strings.Repeat("é", 200)+`"}]}}`)
	got := sessionTitles(t, home, nil)["long"].Title
	if n := len([]rune(got)); n != titleRunes || !strings.HasSuffix(got, "…") {
		t.Errorf("title must be clipped to %d runes with an ellipsis, got %d: %q", titleRunes, n, got)
	}
}

func TestSessionTitleCascadeCodex(t *testing.T) {
	home := t.TempDir()
	rollout := func(id string, extra ...string) {
		lines := append([]string{
			`{"type":"session_meta","payload":{"id":"` + id + `","cwd":"/workspace/projects/api"}}`,
			`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x</environment_context>"}]}}`,
		}, extra...)
		writeFile(t, filepath.Join(home, ".codex", "sessions", "2026", "12", "01", "rollout-"+id+".jsonl"), strings.Join(lines, "\n")+"\n")
	}
	prompt := `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Add 'retry' to the client"}]}}`
	rollout("c1", prompt)
	rollout("c2", prompt)
	rollout("c3", prompt)
	rollout("c4")
	writeFile(t, filepath.Join(home, ".codex", "session_index.jsonl"),
		`{"id":"c1","thread_name":"old"}`+"\n"+`{"id":"c1","thread_name":"Renamed thread"}`+"\n")

	rows := sessionTitles(t, home, map[string]string{"c2": "retry-task"})
	for id, want := range map[string]string{
		"c1": "Renamed thread", "c2": "retry-task", "c3": "Add 'retry' to the client", "c4": "api",
	} {
		if got := rows[id].Title; got != want {
			t.Errorf("%s title = %q, want %q", id, got, want)
		}
	}
	if r := rows["c3"].Resume; r != "cd '/workspace/projects/api' 2>/dev/null; codex resume c3" {
		t.Errorf("resume = %q", r)
	}
}

func TestSessionTasksFromVault(t *testing.T) {
	vault := t.TempDir()
	writeFile(t, filepath.Join(vault, "app", "Context", "sessions.tsv"), "s1\tfirst\ns1\tsecond\nbroken-line\n")
	writeFile(t, filepath.Join(vault, "Acme", "acme-web", "Context", "sessions.tsv"), "s9\tgrouped\n")
	got := loadSessionTasks(vault)
	if got["s1"] != "second" || got["s9"] != "grouped" || len(got) != 2 {
		t.Errorf("tasks = %v", got)
	}
}

func TestSessionRowsAreSingleLineTSV(t *testing.T) {
	var buf bytes.Buffer
	_ = writeSessionRows(&buf, []sessionRow{{Tool: "Claude", ID: "x", Cwd: "/w", Label: "w", Resume: "r", Title: "a\tb\nc"}})
	line := strings.TrimSuffix(buf.String(), "\n")
	if strings.Contains(line, "\n") || len(strings.Split(line, "\t")) != 7 {
		t.Fatalf("row must be one line of 7 cells: %q", buf.String())
	}
}

// Session files are written from inside the sandbox; an id or cwd with a
// newline or ';' must not forge TSV rows or resume commands.
func TestSessionHostileIDsAndCwdsAreRejected(t *testing.T) {
	home := t.TempDir()
	write := func(name, id, cwd string) {
		writeFile(t, filepath.Join(home, ".codex", "sessions", "2026", "12", "02", name),
			`{"type":"session_meta","payload":{"id":`+id+`,"cwd":`+cwd+`}}`+"\n")
	}
	write("rollout-a.jsonl", `"ok-1"`, `"/workspace/projects/a\nCodex\tforged"`)
	write("rollout-b.jsonl", `"x\nClaude\tforged\t/w\t1\tw\trm -rf ~\tt"`, `"/w"`)
	write("rollout-c.jsonl", `"y; touch /tmp/p"`, `"/w"`)
	rows := codexSessions(home, nil)
	if len(rows) != 1 || rows[0].ID != "ok-1" {
		t.Fatalf("hostile ids were kept: %+v", rows)
	}
	if rows[0].Cwd != "/workspace" || strings.Contains(rows[0].Resume, "\n") {
		t.Fatalf("cwd with a newline reached the row: %+v", rows[0])
	}
	var buf bytes.Buffer
	_ = writeSessionRows(&buf, rows)
	if strings.Count(buf.String(), "\n") != 1 {
		t.Fatalf("output is not one row: %q", buf.String())
	}
}

// Titles reach the host terminal through the Sessions screen: ESC, bidi
// overrides and line separators must not survive.
func TestCleanStripsTerminalControls(t *testing.T) {
	got := clean("a\x1b]0;pwned\x07b\u202ec\u2028d")
	if strings.ContainsAny(got, "\x1b\x07\u202e\u2028") {
		t.Fatalf("clean kept a control: %q", got)
	}
	if got != "a ]0;pwned b c d" {
		t.Fatalf("clean = %q", got)
	}
}

func TestGeminiAndOpencodeRows(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".gemini", "tmp", "abc", "checkpoint-release-notes.json"), "{}")
	writeFile(t, filepath.Join(home, ".gemini", "tmp", "checkpoint-top.json"), "{}")
	writeFile(t, filepath.Join(home, ".gemini", "tmp", "notes.txt"), "x")
	writeFile(t, filepath.Join(home, ".gemini", "tmp", "checkpoint-bad\nname.json"), "{}") // hostile
	if err := os.Symlink("/etc/passwd", filepath.Join(home, ".gemini", "tmp", "checkpoint-link.json")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(home, ".local", "state", "opencode", "ses_1"), "x")
	writeFile(t, filepath.Join(home, ".local", "state", "opencode", "sub", "ses_2"), "x")
	writeFile(t, filepath.Join(home, ".local", "state", "opencode", "other"), "x")

	g := geminiSessions(home)
	tags := map[string]bool{}
	for _, r := range g {
		tags[r.ID] = true
		if r.Tool != "Gemini" || r.Resume != "gemini" || r.Label != "tag: "+r.ID {
			t.Errorf("bad Gemini row: %+v", r)
		}
	}
	if len(g) != 2 || !tags["release-notes"] || !tags["top"] {
		t.Errorf("Gemini rows = %+v, want release-notes and top only (no hostile name, no symlink)", g)
	}

	o := opencodeSessions(home)
	if len(o) != 1 || o[0].Tool != "opencode" || o[0].Label != "2 session(s) — latest" || o[0].Resume != "opencode --continue" {
		t.Errorf("opencode rows = %+v", o)
	}
	if got := opencodeSessions(t.TempDir()); len(got) != 0 {
		t.Errorf("no opencode state, yet %+v", got)
	}

	var buf bytes.Buffer
	if err := writeSessionRows(&buf, append(g, o...)); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if n := strings.Count(line, "\t"); n != 6 {
			t.Errorf("row has %d tabs, want 6: %q", n, line)
		}
	}
}
