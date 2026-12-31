package docker

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alcatraz/alcatraz/cli/internal/config"
)

// isolateVault keeps the developer's own vault settings out of the tests.
func isolateVault(t *testing.T) {
	t.Helper()
	for _, k := range []string{"AI_CONTEXT_PATH", "MEGABRAIN_GROUP_PREFIX", "MEGABRAIN_GROUP_DIR"} {
		t.Setenv(k, "")
	}
}

func TestGenerateOverrideRefusesNameCollision(t *testing.T) {
	isolateVault(t)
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
	isolateVault(t)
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

// The sandbox gets each mounted project's vault folder (rw) and _global (ro),
// never the vault root: other projects' memory stays out of reach.
func TestGenerateOverrideMountsOnlyProjectVaults(t *testing.T) {
	isolateVault(t)
	root := t.TempDir()
	vault := filepath.Join(t.TempDir(), "vault")
	t.Setenv("AI_CONTEXT_PATH", vault)
	t.Setenv("MEGABRAIN_GROUP_PREFIX", "acme-")
	t.Setenv("MEGABRAIN_GROUP_DIR", "acme")
	c := &Compose{ProjectRoot: root, OverrideFile: filepath.Join(root, "override.yml")}
	api, web := filepath.Join(root, "api"), filepath.Join(root, "acme-web")
	if err := c.GenerateOverride(api, []string{web}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(c.OverrideFile)
	out := string(b)
	want := []string{
		bindVolume(filepath.Join(vault, "api"), VaultMount+"/api", false),
		bindVolume(filepath.Join(vault, "acme", "acme-web"), VaultMount+"/acme/acme-web", false),
		bindVolume(filepath.Join(vault, "_global"), VaultMount+"/_global", true),
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("missing mount:\n%s\nin:\n%s", w, out)
		}
	}
	if strings.Contains(out, `target: "`+VaultMount+`"`) {
		t.Errorf("the vault root must not be mounted:\n%s", out)
	}
	for _, d := range []string{"api", "acme/acme-web", "_global/preferences", "_global/Memory"} {
		if st, err := os.Stat(filepath.Join(vault, d)); err != nil || !st.IsDir() {
			t.Errorf("host dir %s not pre-created (Docker would make it root-owned): %v", d, err)
		}
	}
}

func TestGenerateOverrideRefusesVaultLayoutClash(t *testing.T) {
	isolateVault(t)
	root := t.TempDir()
	t.Setenv("AI_CONTEXT_PATH", filepath.Join(t.TempDir(), "vault"))
	c := &Compose{ProjectRoot: root, OverrideFile: filepath.Join(root, "override.yml")}
	if err := c.GenerateOverride(filepath.Join(root, "_global"), nil); err == nil {
		t.Error("a project named _global would get the global vault read-write")
	}
	t.Setenv("MEGABRAIN_GROUP_PREFIX", "acme-")
	t.Setenv("MEGABRAIN_GROUP_DIR", "acme")
	if err := c.GenerateOverride(filepath.Join(root, "acme"), nil); err == nil {
		t.Error("a project named like the group dir would get the whole group read-write")
	}
	t.Setenv("MEGABRAIN_GROUP_DIR", "../x")
	if err := c.GenerateOverride(filepath.Join(root, "api"), nil); err == nil {
		t.Error("a group dir with a path in it must be refused")
	}
}

func TestExecPassesAPIKeysByName(t *testing.T) {
	for _, k := range []string{"ANTHROPIC_API_KEY", "GOOGLE_API_KEY", "OPENAI_API_KEY", "OPENCODE_API_KEY"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-secret-value")
	c := &Compose{ProjectRoot: t.TempDir(), DC: "docker compose",
		ComposeFile: "c.yml", OverrideFile: "/nonexistent/override.yml"}
	envArgs := config.CollectAPIEnvArgs()
	for what, cmd := range map[string]*exec.Cmd{
		"Exec":               c.Exec("alcatraz", "true", envArgs...),
		"ExecInteractive":    c.ExecInteractive("alcatraz", "/workspace", envArgs...),
		"ExecInteractiveRun": c.ExecInteractiveRun("alcatraz", "/workspace", "claude", envArgs...),
	} {
		found := false
		for i, a := range cmd.Args {
			if strings.Contains(a, "sk-secret-value") {
				t.Errorf("%s: argument %q carries the key's value", what, a)
			}
			if a == "-e" && i+1 < len(cmd.Args) && cmd.Args[i+1] == "ANTHROPIC_API_KEY" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no `-e ANTHROPIC_API_KEY` in %v", what, cmd.Args)
		}
	}
}

func TestParseMountedProjectsKeepsOnlyProjectMounts(t *testing.T) {
	inspect := "/workspace/projects/api\t/home/u/work/api\n" +
		"/shared-certs\t/var/lib/docker/volumes/x\n" +
		"/workspace/projects/\t/nope\n" +
		"/workspace/projects/web\t/home/u/web\n"
	got := parseMountedProjects(inspect)
	want := []MountedProject{
		{Dest: "/workspace/projects/api", Source: "/home/u/work/api"},
		{Dest: "/workspace/projects/web", Source: "/home/u/web"},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// fakeDockerPS puts a `docker` on PATH answering `ps` with the given text.
func fakeDockerPS(t *testing.T, ps string) *Compose {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *\" ps \"*) printf '%s' '" + ps + "' ;; esac\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return &Compose{ProjectRoot: t.TempDir(), DC: "docker compose",
		ComposeFile: "c.yml", OverrideFile: "/nonexistent/o.yml"}
}

func TestStatsRefusesWhenTheGuardIsDown(t *testing.T) {
	c := fakeDockerPS(t, "")
	if _, err := c.Stats(); !errors.Is(err, ErrGuardDown) {
		t.Fatalf("err = %v, want ErrGuardDown", err)
	}
}

func TestStatsRunsTheGuardBinaryInStatsMode(t *testing.T) {
	c := fakeDockerPS(t, "guard running")
	cmd, err := c.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if args := strings.Join(cmd.Args, " "); !strings.HasSuffix(args, "exec -T guard /alcatraz -stats") {
		t.Errorf("args = %q", args)
	}
}
