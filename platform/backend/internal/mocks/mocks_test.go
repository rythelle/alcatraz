package mocks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackParsesAndHasEveryType(t *testing.T) {
	p := Pack()
	for _, typ := range []string{"card", "cpf", "cnpj", "email", "phone", "key"} {
		if len(p[typ]) == 0 {
			t.Errorf("pack has no %s values", typ)
		}
	}
}

func TestFlattenLongestFirstAndDistinct(t *testing.T) {
	got := Flatten(map[string][]string{"a": {"12", "1234", "12"}}, map[string][]string{"b": {"1234", "123"}})
	want := []string{"1234", "123", "12"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestLoadSkipsBrokenProjectFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(proj, body string) {
		p := filepath.Join(dir, proj, ".alcatraz", "mocks.yml")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	write("good", "mocks:\n  email: [\"qa@acme.test\"]\n")
	write("bad", "mocks: [unclosed\n")
	vals, errs := Load(dir, approvals(t, "qa@acme.test"), func(string) bool { return true })
	if len(errs) != 1 {
		t.Errorf("want one error for the broken file, got %v", errs)
	}
	found := false
	for _, v := range vals {
		found = found || v == "qa@acme.test"
	}
	if !found {
		t.Error("a broken sibling must not drop the good project's values")
	}
}

func TestLoadKeepsOnlyAcceptedProjectValues(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app", ".alcatraz", "mocks.yml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("mocks:\n  email: [\"qa@acme.test\", \"-\"]\n"), 0o644)

	ap := approvals(t, "qa@acme.test", "-")
	vals, errs := Load(dir, ap, func(v string) bool { return v != "-" })
	has := map[string]bool{}
	for _, v := range vals {
		has[v] = true
	}
	if !has["qa@acme.test"] || has["-"] {
		t.Errorf("want only the accepted value, got %v", vals)
	}
	if errs[p] == nil || !strings.Contains(errs[p].Error(), `"-"`) {
		t.Errorf("the rejected value must be reported, got %v", errs[p])
	}

	// No accept function: only the built-in pack applies.
	vals, _ = Load(dir, ap, nil)
	for _, v := range vals {
		if v == "qa@acme.test" {
			t.Error("a nil accept must reject every project value")
		}
	}
}

// approvals writes a host approvals file listing values and returns its path.
func approvals(t *testing.T, values ...string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("# approved on the host\n")
	for _, v := range values {
		b.WriteString(Hash(v) + "\n")
	}
	p := filepath.Join(t.TempDir(), ApprovalsFileName)
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A value the sandbox writes into mocks.yml stays redacted until the host
// approves it: the file sits in a repository the sandbox can write to.
func TestLoadRequiresHostApproval(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "app", ".alcatraz", "mocks.yml")
	os.MkdirAll(filepath.Dir(p), 0o755)
	secret := "sk-ant-api03-REALKEYREALKEY"
	os.WriteFile(p, []byte("mocks:\n  email: [\"qa@acme.test\"]\n  key: [\""+secret+"\"]\n"), 0o644)
	all := func(string) bool { return true }

	for name, ap := range map[string]string{
		"no file":      filepath.Join(t.TempDir(), "absent"),
		"empty path":   "",
		"other values": approvals(t, "someone@else.test"),
	} {
		vals, errs := Load(dir, ap, all)
		for _, v := range vals {
			if v == "qa@acme.test" || v == secret {
				t.Errorf("%s: unapproved %q must not be allowed", name, v)
			}
		}
		if errs[p] == nil || !strings.Contains(errs[p].Error(), "not approved") {
			t.Errorf("%s: pending values must be reported, got %v", name, errs[p])
		}
		if errs[p] != nil && strings.Contains(errs[p].Error(), secret) {
			t.Errorf("%s: an unapproved value may be real and must not be logged: %v", name, errs[p])
		}
	}

	vals, errs := Load(dir, approvals(t, "qa@acme.test"), all)
	has := map[string]bool{}
	for _, v := range vals {
		has[v] = true
	}
	if !has["qa@acme.test"] || has[secret] {
		t.Errorf("only the approved value must pass, got %v", vals)
	}
	if errs[p] == nil {
		t.Error("the still-pending value must be reported")
	}
}

func TestHashIsStableAndDistinct(t *testing.T) {
	if Hash("a") != Hash("a") || Hash("a") == Hash("b") || len(Hash("a")) != 64 {
		t.Error("Hash must be a stable 64-hex fingerprint per value")
	}
}

// Pinned vector shared with the CLI's guard.MockHash test.
func TestHashMatchesCLI(t *testing.T) {
	if got := Hash("qa@acme.test"); got != "a246acd440021a024826572961fff028ed38f820af50c90b53d2923c2c6a99aa" {
		t.Errorf("Hash drifted from the CLI's guard.MockHash: %s", got)
	}
}
