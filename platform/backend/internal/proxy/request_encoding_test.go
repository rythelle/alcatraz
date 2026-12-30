package proxy

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func jsonRequest(t *testing.T, body []byte, encoding string) *http.Request {
	t.Helper()
	req, err := http.NewRequest("POST", "https://api.anthropic.com/v1/messages", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if encoding != "" {
		req.Header.Set("Content-Encoding", encoding)
	}
	return req
}

func forwarded(t *testing.T, req *http.Request) string {
	t.Helper()
	b, err := io.ReadAll(req.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A compressed body used to be scanned as binary, match nothing and go
// upstream with the secret inside.
func TestSanitizeRequest_CompressedBodiesAreOpened(t *testing.T) {
	p := &MITMProxy{log: zerolog.Nop()}
	plain := []byte(`{"messages":[{"role":"user","content":"` + testGHToken + `"}]}`)

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write(plain)
	zw.Close()
	var zl bytes.Buffer
	lw := zlib.NewWriter(&zl)
	lw.Write(plain)
	lw.Close()

	for name, c := range map[string]struct {
		body []byte
		enc  string
	}{"gzip": {gz.Bytes(), "gzip"}, "deflate": {zl.Bytes(), "deflate"}, "identity": {plain, ""}} {
		req := jsonRequest(t, c.body, c.enc)
		if _, err := p.sanitizeRequest(req, "api.anthropic.com"); err != nil {
			t.Fatalf("%s: refused: %v", name, err)
		}
		out := forwarded(t, req)
		if strings.Contains(out, testGHToken) {
			t.Errorf("%s: secret forwarded: %s", name, out)
		}
		if req.Header.Get("Content-Encoding") != "" {
			t.Errorf("%s: forwarded body is identity but Content-Encoding kept", name)
		}
		if req.ContentLength != int64(len(out)) {
			t.Errorf("%s: Content-Length %d, body %d", name, req.ContentLength, len(out))
		}
	}
}

func TestSanitizeRequest_UnreadableEncodingsAreRefused(t *testing.T) {
	p := &MITMProxy{log: zerolog.Nop()}
	for _, enc := range []string{"zstd", "br", "gzip, gzip", "compress"} {
		req := jsonRequest(t, []byte("\x28\xb5\x2f\xfdopaque"), enc)
		if _, err := p.sanitizeRequest(req, "api.anthropic.com"); err == nil {
			t.Errorf("%s: an uninspectable body was let through", enc)
		}
	}
	req := jsonRequest(t, []byte("not gzip at all"), "gzip")
	if _, err := p.sanitizeRequest(req, "api.anthropic.com"); err == nil {
		t.Error("a corrupt gzip body was let through")
	}
}

func TestPreferGzipOnlyForProviders(t *testing.T) {
	req, _ := http.NewRequest("POST", "https://api.openai.com/v1/responses", nil)
	req.Header.Set("Accept-Encoding", "zstd, br, gzip")
	preferGzip(req, "api.openai.com")
	if got := req.Header.Get("Accept-Encoding"); got != "gzip" {
		t.Fatalf("provider Accept-Encoding = %q, want gzip", got)
	}
	req2, _ := http.NewRequest("GET", "https://registry.npmjs.org/x", nil)
	req2.Header.Set("Accept-Encoding", "br")
	preferGzip(req2, "registry.npmjs.org")
	if got := req2.Header.Get("Accept-Encoding"); got != "br" {
		t.Fatalf("non-provider Accept-Encoding changed to %q", got)
	}
}

func TestWithoutURLDropsTheQuery(t *testing.T) {
	err := withoutURL(&url.Error{Op: "Post", URL: "https://x.googleapis.com/v1?key=AIzaSECRET", Err: io.ErrUnexpectedEOF})
	if strings.Contains(err.Error(), "AIza") {
		t.Fatalf("URL kept in error: %v", err)
	}
}

func TestLeafCertificatesAreCached(t *testing.T) {
	ca, err := NewCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, err := ca.GenerateCertForHost("api.anthropic.com:443")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := ca.GenerateCertForHost("api.anthropic.com")
	c, _ := ca.GenerateCertForHost("api.openai.com")
	if a != b || a == c || a.Leaf.DNSNames[0] != "api.anthropic.com" {
		t.Fatal("leaf certificate cache keyed wrong")
	}
}

// The CA key must live outside the directory shared with the sandbox, and a
// key an older version left there is moved out.
func TestCAKeyKeptOutOfSharedDir(t *testing.T) {
	shared, private := t.TempDir(), t.TempDir()
	old, err := NewCA(shared) // older layout: key next to the cert
	if err != nil {
		t.Fatal(err)
	}
	ca, err := NewCAWithKeyDir(shared, private)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(shared, "ca-key.pem")); !os.IsNotExist(err) {
		t.Fatal("CA key still in the shared directory")
	}
	if !bytes.Equal(ca.CertPEM(), old.CertPEM()) {
		t.Fatal("migration regenerated the CA instead of keeping it")
	}
	if info, err := os.Stat(filepath.Join(private, "ca-key.pem")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("private key missing or wrong mode: %v", err)
	}
}
