// Package version holds the CLI version, stamped at release build time:
//
//	go build -ldflags "-X github.com/alcatraz/alcatraz/cli/internal/version.Version=v1.2.3"
package version

import "strings"

// Version is "dev" for a source build and the tag (vX.Y.Z) for a release.
var Version = "dev"

// IsRelease reports whether this binary was built from a release tag.
func IsRelease() bool { return strings.HasPrefix(Version, "v") }
