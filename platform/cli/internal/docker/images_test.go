package docker

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// serviceText returns the text of one top-level service of the real compose file.
func serviceText(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docker-compose.go.yml"))
	if err != nil {
		t.Skipf("compose file not reachable: %v", err)
	}
	top := regexp.MustCompile(`^  [A-Za-z0-9_-]+:\s*$`)
	in, out := false, []string{}
	for _, l := range strings.Split(string(b), "\n") {
		if top.MatchString(l) {
			in = strings.TrimSpace(l) == name+":"
			continue
		}
		if strings.HasPrefix(l, "networks:") || strings.HasPrefix(l, "volumes:") {
			in = false
		}
		if in {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// Every Alcatraz image is pulled by version tag, and keeps a build: so a
// version that cannot be pulled falls back to a local build.
func TestComposeImagesAreVersionedWithABuildFallback(t *testing.T) {
	for svc, want := range map[string]struct{ image, dockerfile string }{
		"guard":      {"ghcr.io/rythelle/alcatraz-guard:${ALCATRAZ_VERSION:-latest}", "Dockerfile"},
		"lighthouse": {"ghcr.io/rythelle/alcatraz-lighthouse:${ALCATRAZ_VERSION:-latest}", "Dockerfile.lighthouse"},
		"alcatraz":   {"ghcr.io/rythelle/alcatraz:${ALCATRAZ_VERSION:-latest}", "Dockerfile.alcatraz"},
	} {
		text := serviceText(t, svc)
		if !strings.Contains(text, "image: "+want.image) {
			t.Errorf("%s: image is not %s", svc, want.image)
		}
		if !strings.Contains(text, "dockerfile: "+want.dockerfile) {
			t.Errorf("%s: no build fallback with %s", svc, want.dockerfile)
		}
	}
}

// squid.conf is baked into the lighthouse image: a bind mount of it would hide
// what the release shipped.
func TestLighthouseDoesNotMountItsConfig(t *testing.T) {
	if strings.Contains(serviceText(t, "lighthouse"), "./squid.conf:") {
		t.Error("lighthouse still bind-mounts squid.conf")
	}
}

// The image names the CLI pulls must be the ones the compose file declares.
func TestImageListMatchesTheComposeFile(t *testing.T) {
	compose := ""
	for _, svc := range []string{"guard", "lighthouse", "alcatraz"} {
		compose += serviceText(t, svc)
	}
	for _, img := range Images("v1.2.3") {
		base := strings.TrimSuffix(img, ":v1.2.3")
		if !strings.Contains(compose, base+":${ALCATRAZ_VERSION") {
			t.Errorf("Images() lists %s, which compose does not use", img)
		}
	}
	if len(Images("v1.2.3")) != 3 {
		t.Errorf("Images = %v, want guard, lighthouse and the sandbox", Images("v1.2.3"))
	}
}

// fakeDockerImages puts a `docker` on PATH that records its calls; `image
// inspect` and `pull` succeed or fail according to the two arguments.
func fakeDockerImages(t *testing.T, inspectOK, pullOK bool) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	rc := func(ok bool) string {
		if ok {
			return "0"
		}
		return "1"
	}
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\n" +
		"case \"$1 $2\" in\n \"image inspect\") exit " + rc(inspectOK) + " ;;\nesac\n" +
		"case \"$1\" in\n pull) exit " + rc(pullOK) + " ;;\nesac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func TestEnsureImagesSkipsDevBuilds(t *testing.T) {
	log := fakeDockerImages(t, false, false)
	var out strings.Builder
	EnsureImages("dev", &out)
	if _, err := os.Stat(log); err == nil || out.Len() != 0 {
		t.Errorf("a source build must not touch docker (out=%q)", out.String())
	}
}

func TestEnsureImagesDoesNotPullWhatIsAlreadyLocal(t *testing.T) {
	log := fakeDockerImages(t, true, false)
	var out strings.Builder
	EnsureImages("v1.2.3", &out)
	b, _ := os.ReadFile(log)
	if strings.Contains(string(b), "pull") || out.Len() != 0 {
		t.Errorf("calls=%q out=%q", b, out.String())
	}
}

func TestEnsureImagesPullsMissingOnes(t *testing.T) {
	log := fakeDockerImages(t, false, true)
	var out strings.Builder
	EnsureImages("v1.2.3", &out)
	b, _ := os.ReadFile(log)
	if n := strings.Count(string(b), "pull -q ghcr.io/rythelle/"); n != 3 {
		t.Errorf("pulled %d images, want 3:\n%s", n, b)
	}
	if out.Len() != 0 {
		t.Errorf("a successful pull is silent, got %q", out.String())
	}
}

func TestEnsureImagesFallsBackToABuildWithOneLine(t *testing.T) {
	fakeDockerImages(t, false, false)
	var out strings.Builder
	EnsureImages("v1.2.3", &out)
	if got := strings.Count(out.String(), "\n"); got != 1 || !strings.Contains(out.String(), "building locally") {
		t.Errorf("want exactly one line saying a local build follows, got %q", out.String())
	}
}

func argsOf(c *Compose, version string, rebuild bool) string {
	var sink strings.Builder
	return strings.Join(c.UpForRun(version, rebuild, &sink).Args, " ")
}

func TestUpForRunUsesLocalImagesWhenAllArePresent(t *testing.T) {
	fakeDockerImages(t, true, true)
	c := &Compose{ProjectRoot: t.TempDir(), DC: "docker compose", ComposeFile: "c.yml", OverrideFile: "/nonexistent"}
	if got := argsOf(c, "dev", false); !strings.Contains(got, "--no-build") || strings.Contains(got, "--build ") {
		t.Errorf("all images local: %s", got)
	}
	if got := argsOf(c, "dev", true); !strings.HasSuffix(got, "--build") {
		t.Errorf("rebuild must force a build: %s", got)
	}
}

func TestUpForRunBuildsWhenAnImageIsMissingAndCannotBePulled(t *testing.T) {
	fakeDockerImages(t, false, false)
	c := &Compose{ProjectRoot: t.TempDir(), DC: "docker compose", ComposeFile: "c.yml", OverrideFile: "/nonexistent"}
	if got := argsOf(c, "v1.2.3", false); !strings.HasSuffix(got, "--build") {
		t.Errorf("missing images must fall back to a build: %s", got)
	}
}
