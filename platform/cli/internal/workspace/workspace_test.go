package workspace

import (
	"os"
	"strings"
	"testing"
)

func newMgr(t *testing.T) *Manager { t.Helper(); return NewManager(t.TempDir()) }

func TestSaveCreatesTheFileAndOverwritesWithoutDuplicating(t *testing.T) {
	m := newMgr(t)
	for _, kv := range [][2]string{{"proj1", "/a"}, {"other", "/b"}, {"proj1", "/c"}} {
		if err := m.Save(kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(m.File)
	if n := strings.Count(string(data), "proj1="); n != 1 {
		t.Errorf("proj1 appears %d times:\n%s", n, data)
	}
	if got, _ := m.Resolve("proj1"); got != "/c" {
		t.Errorf("proj1 -> %q, want the updated path", got)
	}
	if got, _ := m.Resolve("other"); got != "/b" {
		t.Errorf("other -> %q", got)
	}
}

func TestSaveRejectsBadNames(t *testing.T) {
	m := newMgr(t)
	for _, name := range []string{"", "name with space", "name=bad", "name#bad"} {
		if err := m.Save(name, "/a"); err == nil {
			t.Errorf("Save(%q) must fail", name)
		}
	}
}

func TestResolveAliasOrPassthrough(t *testing.T) {
	m := newMgr(t)
	_ = m.Save("myalias", "/p")
	for in, want := range map[string]struct {
		path string
		ok   bool
	}{
		"myalias":       {"/p", true},
		"/any/path":     {"/any/path", false},
		"missing-alias": {"missing-alias", false},
		"":              {"", false},
	} {
		if got, ok := m.Resolve(in); got != want.path || ok != want.ok {
			t.Errorf("Resolve(%q) = %q,%v want %q,%v", in, got, ok, want.path, want.ok)
		}
	}
}

func TestRemove(t *testing.T) {
	m := newMgr(t)
	_ = m.Save("keep1", "/a")
	_ = m.Save("keep2", "/b")
	if err := m.Remove("keep1"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(m.File)
	if strings.Contains(string(data), "keep1") || !strings.Contains(string(data), "keep2") {
		t.Errorf("file after remove:\n%s", data)
	}
	if err := m.Remove("does-not-exist"); err == nil {
		t.Error("removing a missing alias must fail")
	}
	if err := m.Remove("keep2"); err != nil { // the ONLY entry: the bash version died here
		t.Errorf("removing the last alias: %v", err)
	}
}

func TestLoadWithoutAFileIsEmpty(t *testing.T) {
	got, err := newMgr(t).Load()
	if err != nil || len(got) != 0 {
		t.Errorf("Load = %v, %v", got, err)
	}
}

func TestNormalizePath(t *testing.T) {
	for in, want := range map[string]string{
		`\\wsl.localhost\Ubuntu\home\u\p`: "/home/u/p",
		"home/u/p":                        "/home/u/p",
		"/already/absolute":               "/already/absolute",
		"./rel":                           "./rel",
	} {
		if got := NormalizePath(in); got != want {
			t.Errorf("NormalizePath(%q) = %q, want %q", in, got, want)
		}
	}
}
