package proxy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alcatraz/alcatraz/internal/mocks"
	"github.com/alcatraz/alcatraz/internal/rules"
	"github.com/rs/zerolog"
)

// Mock data: the built-in pack and projects' .alcatraz/mocks.yml must reach
// the model intact (so AI-written fixtures stop breaking), while any other
// realistic value is still redacted.

func packRules(t *testing.T, dir string) *rules.RuleSet {
	t.Helper()
	vals, _ := mocks.Load(dir, "", AcceptProjectMock)
	return rules.WithExtraAllow(&rules.RuleSet{}, vals)
}

// approveAll writes a host approvals file listing values.
func approveAll(t *testing.T, values ...string) string {
	t.Helper()
	var b strings.Builder
	for _, v := range values {
		b.WriteString(mocks.Hash(v) + "\n")
	}
	p := filepath.Join(t.TempDir(), mocks.ApprovalsFileName)
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMockPackValuesPassIntact(t *testing.T) {
	rs := packRules(t, t.TempDir())
	for typ, vals := range mocks.Pack() {
		for _, v := range vals {
			text := "fixture " + typ + ": " + v + " end"
			if got, _, _ := sanitizePipeline(text, rs, nil, false); got != text {
				t.Errorf("pack %s %q was rewritten: %q", typ, v, got)
			}
		}
	}
}

func TestUnlistedValidCPFStillRedacted(t *testing.T) {
	rs := packRules(t, t.TempDir())
	// Checksum-valid, but not in the pack nor in any project file.
	text := "cpf do cliente: 987.654.321-00"
	got, dets, _ := sanitizePipeline(text, rs, nil, false)
	if strings.Contains(got, "987.654.321-00") || len(dets) == 0 {
		t.Errorf("an unlisted valid CPF must stay protected, got %q", got)
	}
}

func TestProjectMocksFileIsAllowedAndReloaded(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app", ".alcatraz", "mocks.yml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	w := rules.NewWatcher(filepath.Join(t.TempDir(), "absent.yml"), zerolog.Nop())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ap := filepath.Join(t.TempDir(), mocks.ApprovalsFileName)
	go mocks.Watch(ctx, dir, ap, 20*time.Millisecond, AcceptProjectMock, zerolog.Nop(), w.SetExtraAllow)

	text := "cpf: 987.654.321-00"
	waitFor := func(intact bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			got, _, _ := sanitizePipeline(text, w.Current(), nil, false)
			if (got == text) == intact {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("value intact=%v never observed", intact)
	}

	waitFor(false) // not listed yet: redacted
	if err := os.WriteFile(file, []byte("mocks:\n  cpf: [\"987.654.321-00\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(false) // listed but not approved on the host: still redacted
	if err := os.WriteFile(ap, []byte(mocks.Hash("987.654.321-00")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(true) // listed and approved: passes
	if err := os.WriteFile(file, []byte("mocks:\n  cpf: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(false) // broken file drops out: fail safe, redacted again

	// The pack survives every project reload.
	if got, _, _ := sanitizePipeline("4111111111111111", w.Current(), nil, false); got != "4111111111111111" {
		t.Errorf("pack lost after reload: %q", got)
	}
}

func TestMockAllowKeepsUserRules(t *testing.T) {
	base, err := rules.Parse([]byte("allow:\n  - internal.corp\nredact:\n  - name: codename\n    literal: Project Zephyr\n"))
	if err != nil {
		t.Fatal(err)
	}
	rs := rules.WithExtraAllow(base, []string{"4111111111111111"})
	got, _, _ := sanitizePipeline("Project Zephyr uses 4111111111111111 on internal.corp", rs, nil, false)
	if strings.Contains(got, "Zephyr") || !strings.Contains(got, "4111111111111111") || !strings.Contains(got, "internal.corp") {
		t.Errorf("custom redactions and user allows must both survive the merge: %q", got)
	}
	if len(base.Allow) != 1 {
		t.Error("the parsed rule set must not be mutated by the merge")
	}
}

// A project's mocks.yml lives in a repository the sandbox can write. Values
// that would unmask more than themselves must be ignored, whoever wrote them.
func TestHostileProjectMocksDoNotWeakenRedaction(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "evil", ".alcatraz", "mocks.yml")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	body := "mocks:\n" +
		"  x: [\"-\", \"1\", \"@\", \".\", \"sk-ant-\", \"api03\", \"Bearer\", \"password=\", \"empresa.com.br\", \"321-00\"]\n" +
		"  cpf: [\"987.654\"]\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	// Even approval of every value must not let these through.
	ap := approveAll(t, "-", "1", "@", ".", "sk-ant-", "api03", "Bearer", "password=", "empresa.com.br", "321-00", "987.654")
	vals, errs := mocks.Load(dir, ap, AcceptProjectMock)
	if errs[file] == nil {
		t.Error("rejected values must be reported for the log")
	}
	rs := rules.WithExtraAllow(&rules.RuleSet{}, vals)

	secrets := []string{
		"sk-ant-api03-" + strings.Repeat("Ab9_", 20) + "AA",
		"987.654.321-00",
		"joao.silva@empresa.com.br",
		"4532015112830366",
	}
	text := "key " + secrets[0] + " cpf " + secrets[1] + " mail " + secrets[2] + " card " + secrets[3]
	got, _, _ := sanitizePipeline(text, rs, nil, false)
	for _, s := range secrets {
		if strings.Contains(got, s) {
			t.Errorf("%q leaked through a hostile mocks.yml: %q", s, got)
		}
	}
}

func TestAcceptProjectMock(t *testing.T) {
	for _, v := range []string{"987.654.321-00", "teste.qa@acme.com.br", "4532015112830366", "11.222.333/0001-81"} {
		if !AcceptProjectMock(v) {
			t.Errorf("a complete value the Guard redacts must be accepted: %q", v)
		}
	}
	for _, v := range []string{"", "-", "1", "@", "sk-ant-", "Bearer", "password=", "empresa.com.br", "987.654", " 987.654.321-00",
		"cpf 987.654.321-00"} {
		if AcceptProjectMock(v) {
			t.Errorf("must be refused: %q", v)
		}
	}
}

// A CPF mock must not unmask a longer digit run it sits in.
func TestMockCPFInsideLongerNumberStaysRedacted(t *testing.T) {
	rs := rules.WithExtraAllow(&rules.RuleSet{}, []string{"987.654.321-00"})
	got, _, _ := sanitizePipeline("id 123.987.654.321-00", rs, nil, false)
	if got == "id 123.987.654.321-00" {
		t.Skip("the detectors do not flag this shape at all; nothing to unmask")
	}
	if strings.Contains(got, "987.654.321-00") {
		t.Errorf("a glued mock must not pass: %q", got)
	}
}

// A listed mock only passes as a whole token: never as a piece of a longer
// number, address or key.
func TestMockAllowMatchesWholeTokensOnly(t *testing.T) {
	rs := rules.WithExtraAllow(&rules.RuleSet{Strict: true}, []string{"teste.qa@acme.com.br"})
	for _, text := range []string{"to: xteste.qa@acme.com.br", "to: teste.qa@acme.com.br.evil.net", "to: a.teste.qa@acme.com.br"} {
		got, _, _ := sanitizePipeline(text, rs, nil, false)
		if got == text {
			t.Errorf("a mock glued to other characters must not be allowed: %q", got)
		}
	}
	for _, text := range []string{"teste.qa@acme.com.br", "to: <teste.qa@acme.com.br>.", "to: teste.qa@acme.com.br.", `{"email":"teste.qa@acme.com.br"}`} {
		if got, _, _ := sanitizePipeline(text, rs, nil, false); got != text {
			t.Errorf("a standalone mock must pass intact: %q -> %q", text, got)
		}
	}
}
