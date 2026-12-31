package docker

import (
	"fmt"
	"io"
	"os/exec"
)

// registry is where release images are published.
const registry = "ghcr.io/rythelle"

// Images lists the release images for a version tag (vX.Y.Z).
func Images(version string) []string {
	var out []string
	for _, name := range []string{"alcatraz-guard", "alcatraz-lighthouse", "alcatraz"} {
		out = append(out, fmt.Sprintf("%s/%s:%s", registry, name, version))
	}
	return out
}

// EnsureImages pulls the release images for version when they are not already
// local. A source build ("dev") uses locally built images and is left alone.
// When an image cannot be pulled (no such version, no network) it prints ONE
// line and returns: docker compose then builds the missing images from the
// build: sections, so nothing here is an error.
func EnsureImages(version string, w io.Writer) {
	if version == "dev" || version == "" {
		return
	}
	for _, img := range Images(version) {
		if exec.Command("docker", "image", "inspect", img).Run() == nil {
			continue
		}
		if exec.Command("docker", "pull", "-q", img).Run() != nil {
			fmt.Fprintf(w, "Could not pull %s: building locally instead (this takes a few minutes).\n", img)
			return
		}
	}
}

// localTag is the tag the compose file resolves for ${ALCATRAZ_VERSION:-latest}.
func localTag(version string) string {
	if version == "dev" || version == "" {
		return "latest"
	}
	return version
}

// SandboxImage is the sandbox image reference compose uses for version.
func SandboxImage(version string) string {
	return fmt.Sprintf("%s/alcatraz:%s", registry, localTag(version))
}

// allLocal reports whether every Alcatraz image for version is already local.
func allLocal(version string) bool {
	for _, img := range Images(localTag(version)) {
		if exec.Command("docker", "image", "inspect", img).Run() != nil {
			return false
		}
	}
	return true
}

// UpForRun returns the `up -d` command for a run. A release version first
// pulls its images (see EnsureImages); the command builds only when rebuild is
// set or an image is still missing, and otherwise refuses to build.
func (c *Compose) UpForRun(version string, rebuild bool, w io.Writer) *exec.Cmd {
	EnsureImages(version, w)
	if rebuild || !allLocal(version) {
		return c.Up(false, true)
	}
	return c.Up(true, false)
}
