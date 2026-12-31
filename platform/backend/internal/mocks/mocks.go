// Package mocks supplies the Guard's always-allowed mock literals: the built-in
// pack of publicly documented test data (pack.yml, embedded) plus every
// mounted project's committed .alcatraz/mocks.yml.
//
// The proxy cannot tell which project a request belongs to, so the allowlist
// is the union of all projects. Values are exact literals only — never
// regex: a regex allow would open a predictable bypass.
//
// Project files live inside repositories the sandbox can write to, so their
// values are untrusted. Two gates apply to each one:
//
//   - the caller's accept function (the proxy accepts a value only when the
//     Guard would redact that exact value on its own — see
//     proxy.AcceptProjectMock), so a one-character "mock" such as "-" cannot
//     switch redaction off for every request;
//   - host approval: the value's hash must be listed in the approvals file,
//     which lives in the host's ~/.alcatraz (mounted read-only into the Guard,
//     never into the sandbox). `alcatraz guard allow` and
//     `alcatraz guard mocks --approve` write it on the host. Without this, an
//     agent could copy a real key from .env into mocks.yml and the Guard
//     would let it out in clear.
//
// Everything here fails safe: a missing or invalid project file, or a
// rejected value, only drops values, which means more redaction, never less.
package mocks

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rs/zerolog"
	"gopkg.in/yaml.v3"
)

//go:embed pack.yml
var packYAML []byte

// DefaultProjectsDir is where the compose override mounts each project
// read-only inside the Guard container: <dir>/<name>/.alcatraz/mocks.yml.
const DefaultProjectsDir = "/etc/alcatraz-projects"

// DefaultApprovalsPath is the host-approved hashes file inside the Guard
// container (the host's ~/.alcatraz/mock-approvals, mounted read-only).
const DefaultApprovalsPath = "/etc/alcatraz/mock-approvals"

// ApprovalsFileName is the approvals file's name in ~/.alcatraz.
const ApprovalsFileName = "mock-approvals"

// Hash is the approval fingerprint of one value: hex SHA-256 with a domain
// prefix. The file holds hashes, not values, so a value approved by mistake
// is not also written out in clear on the host.
func Hash(value string) string {
	sum := sha256.Sum256([]byte("alcatraz-mock-v1\x00" + value))
	return hex.EncodeToString(sum[:])
}

// LoadApprovals reads the approvals file: one hash per line, '#' comments.
// A missing or unreadable file approves nothing.
func LoadApprovals(path string) map[string]bool {
	out := map[string]bool{}
	if path == "" {
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) == 64 && !strings.HasPrefix(line, "#") {
			out[strings.ToLower(line)] = true
		}
	}
	return out
}

// PollInterval is how often project files are re-checked. Polling (rather
// than fsnotify) because the .alcatraz directories may not exist yet when the
// Guard starts, and a watch cannot be placed on a missing directory.
const PollInterval = 2 * time.Second

type file struct {
	Mocks map[string][]string `yaml:"mocks"`
}

// Parse reads a mocks file into type -> values.
func Parse(data []byte) (map[string][]string, error) {
	var f file
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(f.Mocks))
	for typ, vals := range f.Mocks {
		for _, v := range vals {
			if v = strings.TrimSpace(v); v != "" {
				out[typ] = append(out[typ], v)
			}
		}
	}
	return out, nil
}

// Pack returns the built-in pack. It is embedded and covered by tests, so a
// parse failure is a build bug.
func Pack() map[string][]string {
	m, err := Parse(packYAML)
	if err != nil {
		panic(fmt.Sprintf("mocks: embedded pack.yml is invalid: %v", err))
	}
	return m
}

// Flatten returns the distinct values of one or more sets, longest first: a
// short literal must never be swapped out of the middle of a longer one
// before the longer one gets its chance.
func Flatten(sets ...map[string][]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range sets {
		for _, vals := range s {
			for _, v := range vals {
				if !seen[v] {
					seen[v] = true
					out = append(out, v)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}

// ProjectFiles lists <dir>/*/.alcatraz/mocks.yml, sorted.
func ProjectFiles(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "*", ".alcatraz", "mocks.yml"))
	sort.Strings(m)
	return m
}

// Accept decides whether a value from a project file may join the allowlist.
// A nil Accept rejects every project value (only the built-in pack applies).
type Accept func(value string) bool

// Load computes the effective allow values: the pack plus every value of a
// readable, valid project file that accept vouches for and whose hash is in
// the approvals file. Errors (unreadable file, bad YAML, rejected or pending
// values) are returned per file for logging; they never stop the others from
// loading.
func Load(dir, approvalsPath string, accept Accept) ([]string, map[string]error) {
	approved := LoadApprovals(approvalsPath)
	sets := []map[string][]string{Pack()}
	errs := map[string]error{}
	for _, p := range ProjectFiles(dir) {
		data, err := os.ReadFile(p)
		if err != nil {
			errs[p] = err
			continue
		}
		m, err := Parse(data)
		if err != nil {
			errs[p] = err
			continue
		}
		kept, rejected, pending := filter(m, accept, approved)
		var problems []string
		if len(rejected) > 0 {
			problems = append(problems, fmt.Sprintf("%d value(s) ignored, the Guard would not redact them on their own "+
				"(too short, or not a complete card/CPF/CNPJ/e-mail/phone/key): %s",
				len(rejected), strings.Join(rejected, ", ")))
		}
		if pending > 0 {
			// Not quoted: an unapproved value may be a real secret.
			problems = append(problems, fmt.Sprintf("%d value(s) not approved on the host, they stay redacted "+
				"(run `alcatraz guard mocks --approve` on the host)", pending))
		}
		if len(problems) > 0 {
			errs[p] = fmt.Errorf("%s", strings.Join(problems, "; "))
		}
		sets = append(sets, kept)
	}
	return Flatten(sets...), errs
}

// filter splits a project set into the values accept vouches for and the
// host approved, the ones accept refuses, and a count of acceptable values
// still waiting for approval. Rejected values are quoted and clipped for the
// log, since a file may hold anything.
func filter(m map[string][]string, accept Accept, approved map[string]bool) (map[string][]string, []string, int) {
	kept := make(map[string][]string, len(m))
	var rejected []string
	pending := 0
	for typ, vals := range m {
		for _, v := range vals {
			if accept != nil && accept(v) {
				if approved[Hash(v)] {
					kept[typ] = append(kept[typ], v)
				} else {
					pending++
				}
				continue
			}
			if r := []rune(v); len(r) > 24 {
				v = string(r[:24]) + "…"
			}
			rejected = append(rejected, fmt.Sprintf("%q", v))
		}
	}
	sort.Strings(rejected)
	return kept, rejected, pending
}

// fingerprint changes whenever a project file or the approvals file
// appears, disappears or is rewritten.
func fingerprint(dir, approvalsPath string) string {
	var b strings.Builder
	files := ProjectFiles(dir)
	if approvalsPath != "" {
		files = append(files, approvalsPath)
	}
	for _, p := range files {
		if st, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%s|%d|%d\n", p, st.Size(), st.ModTime().UnixNano())
		}
	}
	return b.String()
}

// Watch delivers the values to apply now, then again whenever a project file
// changes, until ctx is cancelled. Callers that must not serve a request
// before the pack is in place call Load once themselves before starting it.
func Watch(ctx context.Context, dir, approvalsPath string, interval time.Duration, accept Accept, log zerolog.Logger, apply func([]string)) {
	load := func() string {
		fp := fingerprint(dir, approvalsPath)
		vals, errs := Load(dir, approvalsPath, accept)
		for p, err := range errs {
			log.Warn().Err(err).Str("file", p).Msg("mocks: project file skipped (its values stay redacted)")
		}
		apply(vals)
		log.Info().Int("values", len(vals)).Int("projects", len(ProjectFiles(dir))).Msg("mocks loaded")
		return fp
	}
	last := load()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if fp := fingerprint(dir, approvalsPath); fp != last {
				last = load()
			}
		}
	}
}
