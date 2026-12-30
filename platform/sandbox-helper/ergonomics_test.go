package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── mocks ───────────────────────────────────────────────────────────────────

func TestMockPackMirrorsBackend(t *testing.T) {
	canonical, err := os.ReadFile(filepath.Join("..", "backend", "internal", "mocks", "pack.yml"))
	if err != nil {
		t.Skipf("backend pack not reachable from here: %v", err)
	}
	if !bytes.Equal(canonical, builtinPack) {
		t.Fatal("mockpack/pack.yml drifted from platform/backend/internal/mocks/pack.yml — copy the backend file over")
	}
}

func TestParseMocksShapes(t *testing.T) {
	set, err := parseMocks([]byte(`# header
other:
  cpf: ["000.000.000-00"]
mocks:
  cpf:   ["529.982.247-25", '111.444.777-35']   # flow list
  email:
    - qa@acme.test        # bare, with comment
    - "a#b@acme.test"
  empty: []
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(set.values["cpf"], ","); got != "529.982.247-25,111.444.777-35" {
		t.Errorf("cpf = %q (keys outside mocks: must be ignored)", got)
	}
	if got := strings.Join(set.values["email"], ","); got != "qa@acme.test,a#b@acme.test" {
		t.Errorf("email = %q", got)
	}
}

func TestBuiltinPackParses(t *testing.T) {
	set, _ := parseMocks(builtinPack)
	for _, want := range []struct{ typ, val string }{
		{"card", "4111111111111111"}, {"cpf", "529.982.247-25"}, {"email", "user@example.com"},
	} {
		found := false
		for _, v := range set.values[want.typ] {
			found = found || v == want.val
		}
		if !found {
			t.Errorf("pack is missing %s %s", want.typ, want.val)
		}
	}
}

func TestMocksMarkdownFindsProjectFile(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".alcatraz", "mocks.yml"), "mocks:\n  cpf: [\"529.982.247-25\"]\n  email: [\"qa@acme.test\"]\n")
	sub := filepath.Join(root, "src", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	md := mocksMarkdown(sub)
	for _, want := range []string{"qa@acme.test", "4111111111111111", "alcatraz guard allow", "This project"} {
		if !strings.Contains(md, want) {
			t.Errorf("mocks-md lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(mocksMarkdown(t.TempDir()), "This project") {
		t.Error("no project file: only the built-in pack belongs in the list")
	}
}

// ── instructions ────────────────────────────────────────────────────────────

func tiersFile(t *testing.T) string {
	p, err := filepath.Abs(filepath.Join("..", "..", "routing", "tiers.md"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Skipf("routing/tiers.md not reachable: %v", err)
	}
	return p
}

func TestInstructionsAlwaysCarryMocksAndRationale(t *testing.T) {
	t.Setenv("ALCATRAZ_MOD_ROUTING", "off")
	t.Setenv("ALCATRAZ_MOD_MEGABRAIN", "off")
	out := instructionsBlock("claude", t.TempDir(), tiersFile(t))
	if !strings.HasPrefix(out, "<alcatraz-instructions>") || !strings.HasSuffix(out, "</alcatraz-instructions>\n") {
		t.Fatalf("block must be wrapped:\n%s", out)
	}
	for _, want := range []string{"Mock data", "state why in one line"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, unwanted := range []string{"Model routing", "Mega Brain"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("module off, yet %q is present", unwanted)
		}
	}
}

func TestInstructionsRoutingPerCLI(t *testing.T) {
	tiers := tiersFile(t)
	t.Setenv("ALCATRAZ_MOD_ROUTING", "on")
	t.Setenv("ALCATRAZ_ROUTING_CLAUDE_SMALL", "haiku")
	t.Setenv("ALCATRAZ_ROUTING_CODEX_SMALL", "")

	claude := instructionsBlock("claude", t.TempDir(), tiers)
	if !strings.Contains(claude, `subagent_type: "quick"`) || !strings.Contains(claude, "haiku") {
		t.Errorf("claude routing must name the quick agent and its model:\n%s", claude)
	}
	if strings.Contains(claude, "codex exec") {
		t.Error("claude must not get the codex section")
	}

	codex := instructionsBlock("codex", t.TempDir(), tiers)
	if strings.Contains(codex, "codex exec -m") {
		t.Error("no small codex model set: a half-filled command must not be shown")
	}
	if !strings.Contains(codex, "do `small` tasks yourself") {
		t.Errorf("codex fallback missing:\n%s", codex)
	}

	t.Setenv("ALCATRAZ_ROUTING_CODEX_SMALL", "gpt-mini")
	if codex = instructionsBlock("codex", t.TempDir(), tiers); !strings.Contains(codex, "codex exec -m gpt-mini") {
		t.Errorf("codex routing must carry the model:\n%s", codex)
	}
	if !strings.Contains(codex, "do not re-delegate") {
		t.Error("failure rule must be shared by every CLI")
	}
}

func TestInstructionsMegaBrainPart(t *testing.T) {
	t.Setenv("ALCATRAZ_MOD_MEGABRAIN", "on")
	t.Setenv("ALCATRAZ_SPAWN", "")
	if out := instructionsBlock("claude", t.TempDir(), "/nonexistent"); !strings.Contains(out, "Your persistent memory IS Mega Brain") {
		t.Errorf("reinforcement missing:\n%s", out)
	}
	t.Setenv("ALCATRAZ_SPAWN", "1")
	if out := instructionsBlock("claude", t.TempDir(), "/nonexistent"); strings.Contains(out, "Mega Brain") {
		t.Error("disposable spawns have no Mega Brain")
	}
}

// ── json-field / settings ───────────────────────────────────────────────────

func TestJSONField(t *testing.T) {
	for in, want := range map[string]string{
		`{"session_id":"abc-1","cwd":"/w"}`: "abc-1\n",
		`{"cwd":"/w"}`:                      "",
		`not json`:                          "",
	} {
		r, w, _ := os.Pipe()
		old := os.Stdin
		os.Stdin = r
		w.WriteString(in)
		w.Close()
		got := captureStdout(t, func() error { return cmdJSONField([]string{"session_id"}) })
		os.Stdin = old
		if got != want {
			t.Errorf("json-field(%s) = %q, want %q", in, got, want)
		}
	}
}

func TestSettingsClaudeTagsStartHook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	runSettings(t, func() error { return cmdSettingsClaude([]string{path, "/bin/start", "/bin/end", "/bin/pc"}) })
	var got map[string]any
	readJSON(t, path, &got)
	if cmd := firstCommand(t, got["hooks"].(map[string]any)["SessionStart"]); cmd != "/bin/start claude" {
		t.Errorf("SessionStart must tell the shared adapter it is Claude, got %q", cmd)
	}
}

func TestSettingsGeminiKeepNativeMemory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	writeFile(t, path, `{"excludeTools":["save_memory","web_fetch"]}`)
	runSettings(t, func() error {
		return cmdSettingsGemini([]string{path, "/bin/start", "/bin/end", "--keep-native-memory"})
	})
	var got map[string]any
	readJSON(t, path, &got)
	excl := got["excludeTools"].([]any)
	if len(excl) != 1 || excl[0] != "web_fetch" {
		t.Fatalf("Mega Brain off: save_memory must be given back, got %v", excl)
	}
	if _, ok := got["hooks"].(map[string]any)["SessionStart"]; !ok {
		t.Error("hooks stay wired: they deliver the instructions block")
	}
}

// writeFile is write() plus the parent directories.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, path, body)
}
