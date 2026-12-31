package runtime

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name, body, link string
	mode             byte
}

// archive builds a tar.gz of entries under a top-level folder, the way
// `git archive --prefix=alcatraz-v1/` does.
func archive(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		if e.mode != 0 {
			h.Typeflag = e.mode
			h.Linkname = e.link
			h.Size = 0
			if e.mode == tar.TypeDir {
				h.Mode = 0o755
			}
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func release(t *testing.T, arc []byte, sumOverride string) *httptest.Server {
	t.Helper()
	sum := sha256.Sum256(arc)
	hexsum := hex.EncodeToString(sum[:])
	if sumOverride != "" {
		hexsum = sumOverride
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/alcatraz-runtime.tar.gz", func(w http.ResponseWriter, r *http.Request) { w.Write(arc) })
	mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  alcatraz-runtime.tar.gz\n%s  alcatraz-linux-amd64\n", hexsum, strings.Repeat("0", 64))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func good(t *testing.T) []byte {
	return archive(t, []entry{
		{name: "alcatraz-v1.0.0/", mode: tar.TypeDir},
		{name: "alcatraz-v1.0.0/docker-compose.go.yml", body: "services: {}\n"},
		{name: "alcatraz-v1.0.0/squid.conf", body: "http_port 3128\n"},
		{name: "alcatraz-v1.0.0/tools/x.sh", body: "echo hi\n"},
	})
}

func TestEnsureDownloadsVerifiesAndUnpacks(t *testing.T) {
	home := t.TempDir()
	srv := release(t, good(t), "")
	dir, err := Ensure(home, "v1.0.0", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(home, "runtime", "v1.0.0") {
		t.Errorf("dir = %s", dir)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "docker-compose.go.yml")); string(b) != "services: {}\n" {
		t.Errorf("compose file not unpacked at the root of the runtime dir: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "tools", "x.sh")); string(b) != "echo hi\n" {
		t.Errorf("nested file: %q", b)
	}
}

func TestEnsureIsANoOpOnceUnpacked(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "runtime", "v1.0.0")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "docker-compose.go.yml"), []byte("x"), 0o644)
	// No server: a download attempt would fail.
	got, err := Ensure(home, "v1.0.0", "http://127.0.0.1:1")
	if err != nil || got != dir {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestEnsureRefusesAChecksumMismatchAndLeavesNothing(t *testing.T) {
	home := t.TempDir()
	srv := release(t, good(t), strings.Repeat("a", 64))
	if _, err := Ensure(home, "v1.0.0", srv.URL); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v, want a checksum failure", err)
	}
	if m, _ := filepath.Glob(filepath.Join(home, "runtime", "*")); len(m) != 0 {
		t.Errorf("a failed install left %v behind", m)
	}
}

func TestEnsureRefusesPathTraversalAndLinks(t *testing.T) {
	for name, entries := range map[string][]entry{
		"dotdot":   {{name: "alcatraz-v1/../../evil", body: "x"}},
		"absolute": {{name: "/etc/evil", body: "x"}},
		"symlink":  {{name: "alcatraz-v1/link", mode: tar.TypeSymlink, link: "/etc"}},
		"hardlink": {{name: "alcatraz-v1/hl", mode: tar.TypeLink, link: "/etc/passwd"}},
	} {
		home := t.TempDir()
		srv := release(t, archive(t, entries), "")
		if _, err := Ensure(home, "v1.0.0", srv.URL); err == nil {
			t.Errorf("%s: must be refused", name)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(home), "evil")); err == nil {
			t.Errorf("%s: wrote outside the runtime dir", name)
		}
		if m, _ := filepath.Glob(filepath.Join(home, "runtime", "*")); len(m) != 0 {
			t.Errorf("%s: left %v behind", name, m)
		}
	}
}

func TestEnsureCarriesSettingsFromThePreviousVersion(t *testing.T) {
	home := t.TempDir()
	old := filepath.Join(home, "runtime", "v0.9.0")
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "docker-compose.go.yml"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(old, ".env"), []byte("KEY=1\n"), 0o600)
	os.WriteFile(filepath.Join(old, ".alcatraz-state"), []byte("ALCATRAZ_WORKSPACE=/w\n"), 0o600)
	os.WriteFile(filepath.Join(old, ".alcatraz-workspaces"), []byte("a=/a\n"), 0o600)

	srv := release(t, good(t), "")
	dir, err := Ensure(home, "v1.0.0", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	for f, want := range map[string]string{".env": "KEY=1\n", ".alcatraz-state": "ALCATRAZ_WORKSPACE=/w\n", ".alcatraz-workspaces": "a=/a\n"} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil || string(b) != want {
			t.Errorf("%s = %q, %v", f, b, err)
		}
	}
	if st, _ := os.Stat(filepath.Join(dir, ".env")); st.Mode().Perm() != 0o600 {
		t.Errorf(".env mode = %v, want 0600", st.Mode().Perm())
	}
}

func TestBaseURL(t *testing.T) {
	if got := BaseURL("v1.2.3"); got != "https://github.com/rythelle/alcatraz/releases/download/v1.2.3" {
		t.Errorf("BaseURL = %s", got)
	}
}
