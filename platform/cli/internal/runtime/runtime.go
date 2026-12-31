// Package runtime unpacks the versioned runtime archive a release ships (the
// compose file, squid config, Dockerfiles and mounted helper files) into
// ~/.alcatraz/runtime/<version>/, so a downloaded binary has a project root to
// work from when it does not run from a source checkout.
package runtime

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	archiveName  = "alcatraz-runtime.tar.gz"
	maxArchive   = 256 << 20
	maxFile      = 128 << 20
	maxChecksums = 1 << 20
)

// stateFiles are the user's settings, carried over to a newly unpacked version.
var stateFiles = []string{".env", ".alcatraz-state", ".alcatraz-workspaces"}

var versionRe = regexp.MustCompile(`^v[0-9A-Za-z][0-9A-Za-z.+-]*$`)

// BaseURL is where a release's assets are downloaded from.
func BaseURL(version string) string {
	return "https://github.com/rythelle/alcatraz/releases/download/" + version
}

// DefaultHome is ~/.alcatraz.
func DefaultHome() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".alcatraz")
}

// Ensure returns the runtime directory for version under home, downloading and
// unpacking the release archive from baseURL on first use. The archive is
// verified against checksums.txt before anything is extracted, and a failed
// install leaves nothing behind.
func Ensure(home, version, baseURL string) (string, error) {
	if !versionRe.MatchString(version) {
		return "", fmt.Errorf("refusing runtime for version %q", version)
	}
	root := filepath.Join(home, "runtime")
	final := filepath.Join(root, version)
	if _, err := os.Stat(filepath.Join(final, "docker-compose.go.yml")); err == nil {
		return final, nil
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	work, err := os.MkdirTemp(root, ".tmp-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)

	arc := filepath.Join(work, archiveName)
	sum, err := download(baseURL+"/"+archiveName, arc, maxArchive)
	if err != nil {
		return "", fmt.Errorf("downloading the runtime for %s: %w", version, err)
	}
	want, err := expectedSum(baseURL+"/checksums.txt", archiveName)
	if err != nil {
		return "", fmt.Errorf("reading checksums for %s: %w", version, err)
	}
	if sum != want {
		return "", fmt.Errorf("checksum mismatch for %s: refusing to install it", archiveName)
	}

	stage := filepath.Join(work, "tree")
	if err := extract(arc, stage); err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(stage, "docker-compose.go.yml")); err != nil {
		return "", fmt.Errorf("the runtime archive has no docker-compose.go.yml")
	}
	carryState(root, version, stage)

	_ = os.RemoveAll(final) // an earlier, incomplete directory
	if err := os.Rename(stage, final); err != nil {
		return "", err
	}
	return final, nil
}

func download(url, dest string, limit int64) (string, error) {
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", url, resp.Status)
	}
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", err
	}
	if n > limit {
		return "", fmt.Errorf("%s is larger than %d bytes", url, limit)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func expectedSum(url, name string) (string, error) {
	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksums))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum listed for %s", name)
}

// extract unpacks a tar.gz into dest, dropping the top-level folder. Anything
// that could write outside dest (absolute or ".." names, symlinks, hard links,
// devices) is refused.
func extract(archive, dest string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if path.IsAbs(h.Name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("unsafe path in the runtime archive: %q", h.Name)
		}
		_, rel, _ := strings.Cut(name, "/") // drop the top-level folder
		if rel == "" {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			n, err := io.Copy(out, io.LimitReader(tr, maxFile+1))
			out.Close()
			if err != nil {
				return err
			}
			if n > maxFile {
				return fmt.Errorf("%q is larger than %d bytes", h.Name, maxFile)
			}
		case tar.TypeXGlobalHeader:
			continue
		default:
			return fmt.Errorf("unsupported entry %q (type %c) in the runtime archive", h.Name, h.Typeflag)
		}
	}
}

// carryState copies the user's settings from the newest other runtime version.
func carryState(root, version, stage string) {
	dirs, _ := filepath.Glob(filepath.Join(root, "v*"))
	type cand struct {
		dir string
		mod time.Time
	}
	var cands []cand
	for _, d := range dirs {
		if filepath.Base(d) == version {
			continue
		}
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			cands = append(cands, cand{d, st.ModTime()})
		}
	}
	if len(cands) == 0 {
		return
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod.After(cands[j].mod) })
	for _, name := range stateFiles {
		b, err := os.ReadFile(filepath.Join(cands[0].dir, name))
		if err != nil {
			continue
		}
		_ = os.WriteFile(filepath.Join(stage, name), b, 0o600)
	}
}
