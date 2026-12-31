package main

import (
	"strings"
	"testing"

	"github.com/alcatraz/alcatraz/cli/internal/version"
)

func TestVersionCommandPrintsTheStampedVersion(t *testing.T) {
	old := version.Version
	version.Version = "v9.9.9"
	t.Cleanup(func() { version.Version = old })
	out, err := runCobra(t, versionCmd)
	if err != nil || strings.TrimSpace(out) != "alcatraz v9.9.9" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}
