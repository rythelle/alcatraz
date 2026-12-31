package guard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddProjectMockCreatesAndAppends(t *testing.T) {
	dir := t.TempDir()
	added, err := AddProjectMock(dir, "cpf", "529.982.247-25")
	if err != nil || !added {
		t.Fatalf("first add: added=%v err=%v", added, err)
	}
	if added, _ := AddProjectMock(dir, "cpf", "529.982.247-25"); added {
		t.Error("a duplicate must not be added twice")
	}
	if _, err := AddProjectMock(dir, "email", "qa@acme.test"); err != nil {
		t.Fatal(err)
	}
	got, err := LoadMocks(ProjectMocksPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(got["cpf"]) != 1 || got["cpf"][0] != "529.982.247-25" || got["email"][0] != "qa@acme.test" {
		t.Errorf("mocks = %v", got)
	}
	data, _ := os.ReadFile(ProjectMocksPath(dir))
	if !strings.Contains(string(data), "FICTITIOUS") {
		t.Error("a new file starts from the commented template")
	}
}

func TestAddProjectMockKeepsComments(t *testing.T) {
	dir := t.TempDir()
	p := ProjectMocksPath(dir)
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("# team note\nmocks:\n  cpf: [\"111.444.777-35\"] # shared\n"), 0o644)
	if _, err := AddProjectMock(dir, "cpf", "529.982.247-25"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if !strings.Contains(string(data), "# team note") {
		t.Errorf("comments must survive:\n%s", data)
	}
	got, _ := LoadMocks(p)
	if len(got["cpf"]) != 2 {
		t.Errorf("cpf = %v", got["cpf"])
	}
}

func TestAddRejectsNonLiterals(t *testing.T) {
	for _, v := range []string{"", "a\nb", " padded "} {
		if _, err := AddProjectMock(t.TempDir(), "x", v); err == nil {
			t.Errorf("%q must be rejected", v)
		}
	}
}

func TestAddGlobalAllow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if added, err := AddGlobalAllow("x@corp.com"); err != nil || !added {
		t.Fatalf("added=%v err=%v", added, err)
	}
	if added, _ := AddGlobalAllow("x@corp.com"); added {
		t.Error("duplicate global allow")
	}
	f, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Allow) != 1 || f.Allow[0] != "x@corp.com" {
		t.Errorf("allow = %v", f.Allow)
	}
}

func TestEffectiveMocksOrigins(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join("..", "..", "..", "..")
	proj := t.TempDir()
	AddProjectMock(proj, "email", "qa@acme.test")
	origins := EffectiveMocks(root, []string{proj, t.TempDir()})
	if len(origins) != 3 {
		t.Fatalf("want built-in, global, one project; got %d", len(origins))
	}
	if origins[0].Err != nil || len(origins[0].Values["card"]) == 0 {
		t.Errorf("built-in pack not read: %+v", origins[0])
	}
	if origins[2].Values["email"][0] != "qa@acme.test" {
		t.Errorf("project origin: %+v", origins[2])
	}
}

// Pinned vector shared with the Guard's mocks.Hash test: the two sides are
// separate modules and must agree on every byte.
func TestMockHashMatchesGuard(t *testing.T) {
	if got := MockHash("qa@acme.test"); got != "a246acd440021a024826572961fff028ed38f820af50c90b53d2923c2c6a99aa" {
		t.Errorf("MockHash drifted from the Guard's mocks.Hash: %s", got)
	}
}

func TestApproveMocksAndPending(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := filepath.Join("..", "..", "..", "..")
	proj := t.TempDir()
	AddProjectMock(proj, "email", "qa@acme.test")
	AddProjectMock(proj, "email", "dev@acme.test")

	o := EffectiveMocks(root, []string{proj})[2]
	if !o.Pending["qa@acme.test"] || !o.Pending["dev@acme.test"] {
		t.Fatalf("unapproved values must be pending: %+v", o.Pending)
	}
	if n, err := ApproveMocks("qa@acme.test", "qa@acme.test"); err != nil || n != 1 {
		t.Fatalf("ApproveMocks = %d, %v; want 1 new", n, err)
	}
	if n, _ := ApproveMocks("qa@acme.test"); n != 0 {
		t.Error("approving twice must add nothing")
	}
	o = EffectiveMocks(root, []string{proj})[2]
	if o.Pending["qa@acme.test"] || !o.Pending["dev@acme.test"] {
		t.Errorf("only the approved value leaves pending: %+v", o.Pending)
	}
	st, err := os.Stat(ApprovalsPath())
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("approvals file must exist with mode 0600: %v %v", st, err)
	}
	data, _ := os.ReadFile(ApprovalsPath())
	if strings.Contains(string(data), "qa@acme.test") {
		t.Error("the approvals file must hold hashes, not values")
	}
}
