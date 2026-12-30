package docker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateOverrideRefusesNameCollision(t *testing.T) {
	root := t.TempDir()
	c := &Compose{ProjectRoot: root, OverrideFile: filepath.Join(root, "override.yml")}
	a, b := filepath.Join(root, "work", "api"), filepath.Join(root, "oss", "api")
	err := c.GenerateOverride(a, []string{b})
	if err == nil || !strings.Contains(err.Error(), `"api"`) {
		t.Fatalf("collision not reported: %v", err)
	}
	if err := c.GenerateOverride(a, []string{a + "/"}); err != nil {
		t.Fatalf("the same path twice is not a collision: %v", err)
	}
}

func TestGenerateOverrideQuotesPaths(t *testing.T) {
	root := t.TempDir()
	c := &Compose{ProjectRoot: root, OverrideFile: filepath.Join(root, "override.yml")}
	odd := filepath.Join(root, "My Proj: x\n  privileged: true")
	if err := c.GenerateOverride(odd, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(c.OverrideFile)
	out := string(b)
	if strings.Contains(out, "\n  privileged: true") {
		t.Fatalf("path broke out of its YAML string:\n%s", out)
	}
	if !strings.Contains(out, "read_only: true") || !strings.Contains(out, "type: bind") {
		t.Fatalf("unexpected override:\n%s", out)
	}
}

func TestMountedFromComparesTheSource(t *testing.T) {
	inspect := "/workspace/projects/api\t/home/u/work/api\n/shared-certs\t/var/lib/docker/volumes/x\n"
	if !mountedFrom(inspect, "/workspace/projects/api", "/home/u/work/api") {
		t.Fatal("same source not recognised")
	}
	if mountedFrom(inspect, "/workspace/projects/api", "/home/u/oss/api") {
		t.Fatal("a different project with the same name counted as mounted")
	}
	if mountedFrom(inspect, "/workspace/projects/web", "/home/u/web") {
		t.Fatal("an unmounted project counted as mounted")
	}
}
