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
	vals, errs := Load(dir, func(string) bool { return true })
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

	vals, errs := Load(dir, func(v string) bool { return v != "-" })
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
	vals, _ = Load(dir, nil)
	for _, v := range vals {
		if v == "qa@acme.test" {
			t.Error("a nil accept must reject every project value")
		}
	}
}
