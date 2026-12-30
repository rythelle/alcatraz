package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The bridge's folder tree lives in the sandbox-writable project, so every
// test below plays a hostile sandbox: it plants symlinks and odd names under
// .alcatraz/ and checks that nothing outside it is read, written or deleted.

type bridgeFixture struct {
	t                    *testing.T
	project, host, state string
	w                    *bridgeWatcher
}

func newBridgeFixture(t *testing.T) *bridgeFixture {
	t.Helper()
	root := t.TempDir()
	f := &bridgeFixture{
		t:       t,
		project: filepath.Join(root, "proj"),
		host:    filepath.Join(root, "host"),
		state:   filepath.Join(root, "state"),
	}
	for _, d := range []string{filepath.Join(f.project, ".alcatraz", "requests"), filepath.Join(f.project, ".alcatraz", "results"), f.host, f.state} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	f.w = &bridgeWatcher{
		auditPath:       filepath.Join(f.state, "spawn-audit.log"),
		searchAuditPath: filepath.Join(f.state, "search-audit.log"),
		absPath:         f.project, name: "proj",
		reader: bufio.NewReader(strings.NewReader("")),
	}
	return f
}

func (f *bridgeFixture) alc(rel string) string { return filepath.Join(f.project, ".alcatraz", rel) }

func (f *bridgeFixture) write(path, body string) {
	f.t.Helper()
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *bridgeFixture) symlink(target, link string) {
	f.t.Helper()
	_ = os.RemoveAll(link)
	if err := os.Symlink(target, link); err != nil {
		f.t.Fatal(err)
	}
}

func (f *bridgeFixture) read(path string) string {
	b, _ := os.ReadFile(path)
	return string(b)
}

func TestBridge_SpawnOffWritesRefusal(t *testing.T) {
	f := newBridgeFixture(t)
	f.write(f.alc("requests/r1.json"), `{"kind":"spawn","task":"look","nonce":"abcdef"}`)
	f.w.tick()
	if got := f.read(f.alc("results/abcdef.md")); !strings.Contains(got, "refused") {
		t.Fatalf("result = %q, want a refusal", got)
	}
	if _, err := os.Stat(f.alc("requests/r1.json")); !os.IsNotExist(err) {
		t.Fatal("request not consumed")
	}
	if !strings.Contains(f.read(f.w.auditPath), "module-off") {
		t.Fatal("audit log in the state dir not written")
	}
}

func TestBridge_AuditLogNeverInProject(t *testing.T) {
	f := newBridgeFixture(t)
	f.write(f.alc("requests/bad.json"), `not json`)
	f.w.tick()
	for _, n := range []string{"spawn-audit.log", "search-audit.log"} {
		if _, err := os.Lstat(f.alc(n)); !os.IsNotExist(err) {
			t.Errorf("%s written inside the sandbox-writable project", n)
		}
	}
}

func TestBridge_NewlineFileNameIsQuotedInAudit(t *testing.T) {
	f := newBridgeFixture(t)
	// The old watcher appended raw file names to a log the sandbox could
	// symlink to ~/.bashrc.
	if err := os.Mkdir(f.alc("requests/x\ntouch PWNED\n.json"), 0755); err != nil {
		t.Fatal(err)
	}
	f.w.tick()
	log := f.read(f.w.auditPath)
	if strings.Contains(log, "\ntouch PWNED\n") {
		t.Fatalf("raw newline from a file name reached the log: %q", log)
	}
	if !strings.Contains(log, `x\ntouch PWNED\n.json`) {
		t.Fatalf("reject not logged quoted: %q", log)
	}
}

func TestBridge_SymlinkedRequestsDirIsRefused(t *testing.T) {
	f := newBridgeFixture(t)
	victim := filepath.Join(f.host, "settings.json")
	f.write(victim, `{"keep":"me"}`)
	f.symlink(f.host, f.alc("requests"))
	f.w.tick()
	if f.read(victim) != `{"keep":"me"}` {
		t.Fatal("host file behind a symlinked requests/ was deleted")
	}
}

func TestBridge_SymlinkedAlcatrazDirIsRefused(t *testing.T) {
	f := newBridgeFixture(t)
	if err := os.MkdirAll(filepath.Join(f.host, "requests"), 0755); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(f.host, "requests", "a.json")
	f.write(victim, `x`)
	f.symlink(f.host, filepath.Join(f.project, ".alcatraz"))
	f.w.tick()
	if f.read(victim) != "x" {
		t.Fatal("host file behind a symlinked .alcatraz/ was touched")
	}
}

func TestBridge_SymlinkedRequestFileOnlyLosesTheLink(t *testing.T) {
	f := newBridgeFixture(t)
	victim := filepath.Join(f.host, "v.json")
	f.write(victim, `{"kind":"spawn","task":"x","nonce":"abcdef"}`)
	f.symlink(victim, f.alc("requests/l.json"))
	f.w.tick()
	if f.read(victim) == "" {
		t.Fatal("symlink target deleted")
	}
	if _, err := os.Lstat(f.alc("requests/l.json")); !os.IsNotExist(err) {
		t.Fatal("planted link not removed")
	}
	if _, err := os.Stat(f.alc("results/abcdef.md")); !os.IsNotExist(err) {
		t.Fatal("request read through a symlink")
	}
}

func TestBridge_PlantedResultSymlinkIsReplacedNotFollowed(t *testing.T) {
	f := newBridgeFixture(t)
	victim := filepath.Join(f.host, "authorized_keys")
	f.write(victim, "ssh-ed25519 KEEP")
	f.symlink(victim, f.alc("results/abcdef.md"))
	f.symlink(victim, f.alc("results/abcdef.md.tmp"))
	f.write(f.alc("requests/r.json"), `{"kind":"spawn","task":"x","nonce":"abcdef"}`)
	f.w.tick()
	if f.read(victim) != "ssh-ed25519 KEEP" {
		t.Fatal("host file overwritten through a planted result symlink")
	}
	info, err := os.Lstat(f.alc("results/abcdef.md"))
	if err != nil || !info.Mode().IsRegular() {
		t.Fatal("result not written as a regular file")
	}
}

func TestBridge_SymlinkedResultsDirIsRefused(t *testing.T) {
	f := newBridgeFixture(t)
	f.symlink(f.host, f.alc("results"))
	f.write(f.alc("requests/r.json"), `{"kind":"spawn","task":"x","nonce":"abcdef"}`)
	f.w.tick()
	if _, err := os.Stat(filepath.Join(f.host, "abcdef.md")); !os.IsNotExist(err) {
		t.Fatal("result written through a symlinked results/")
	}
}

func TestParseBridgeRequest_Refuses(t *testing.T) {
	cases := map[string]string{
		"traversal nonce":   `{"task":"x","nonce":"../../.."}`,
		"dotted nonce":      `{"task":"x","nonce":"abc.def"}`,
		"slash nonce":       `{"task":"x","nonce":"abc/def"}`,
		"agent not allowed": `{"task":"x","agent":"bash","nonce":"abcdef"}`,
		"escape in task":    `{"task":"list files\u001b[8m hidden \u001b[0m","nonce":"abcdef"}`,
		"bell in task":      `{"task":"x\u0007","nonce":"abcdef"}`,
		"bidi in task":      `{"task":"x\u202ey","nonce":"abcdef"}`,
		"unknown field":     `{"task":"x","nonce":"abcdef","cmd":"rm"}`,
	}
	for name, body := range cases {
		if _, err := parseBridgeRequest([]byte(body)); err == nil {
			t.Errorf("%s: accepted %s", name, body)
		}
	}
	if _, err := parseBridgeRequest([]byte(`{"task":"line one\nline two","nonce":"abcdef"}`)); err != nil {
		t.Errorf("multi-line task refused: %v", err)
	}
}

func TestOneLineStripsControls(t *testing.T) {
	if got := oneLine("a\x1b]0;x\x07b\nc", 100); got != "a]0;xb c" {
		t.Fatalf("oneLine = %q", got)
	}
	if got := oneLine("ééé", 3); got != "é…" {
		t.Fatalf("oneLine cut mid-rune: %q", got)
	}
}
