package main

// mocks-md — tell the AI which mock values survive the Guard.
//
// The Guard always lets two sets of literals through untouched: the built-in
// pack (publicly documented test data, embedded below) and each project's
// committed .alcatraz/mocks.yml. Anything else that looks like a real CPF,
// card, email or key is redacted — so an AI that invents its own "realistic"
// fixture data gets a test that breaks for no visible reason. This renders the
// effective list for the current project so the AI can stick to it.

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The canonical pack lives in platform/backend/internal/mocks/pack.yml (the
// Guard embeds it). go:embed cannot reach across modules, so this is a mirror;
// TestMockPackMirrorsBackend fails when the two drift apart.
//
//go:embed mockpack/pack.yml
var builtinPack []byte

// mockSet is type -> values, in file order.
type mockSet struct {
	types  []string
	values map[string][]string
}

func (m *mockSet) add(typ, val string) {
	if m.values == nil {
		m.values = map[string][]string{}
	}
	if _, ok := m.values[typ]; !ok {
		m.types = append(m.types, typ)
	}
	for _, v := range m.values[typ] {
		if v == val {
			return
		}
	}
	m.values[typ] = append(m.values[typ], val)
}

func (m *mockSet) empty() bool { return len(m.types) == 0 }

// parseMocks reads the one YAML shape mocks files use:
//
//	mocks:
//	  cpf:   ["529.982.247-25", "111.444.777-35"]
//	  email:
//	    - qa@acme.test        # comment
//
// It is deliberately tiny (the helper is stdlib-only). Anything it does not
// understand is skipped rather than guessed at: an unreadable line can only
// make the list the AI sees shorter, never let a value through the Guard —
// the Guard parses the same file with a real YAML library.
func parseMocks(data []byte) (*mockSet, error) {
	set := &mockSet{}
	inMocks := false
	typ := ""
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			inMocks = strings.HasPrefix(trimmed, "mocks:")
			typ = ""
			continue
		}
		if !inMocks {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			if typ == "" {
				continue
			}
			if v, ok := scalar(strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))); ok {
				set.add(typ, v)
			}
			continue
		}
		key, rest, found := strings.Cut(trimmed, ":")
		if !found {
			continue
		}
		typ = strings.TrimSpace(key)
		rest = strings.TrimSpace(stripComment(rest))
		if strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") {
			for _, item := range splitFlow(rest[1 : len(rest)-1]) {
				if v, ok := scalar(item); ok {
					set.add(typ, v)
				}
			}
		}
	}
	return set, nil
}

// stripComment drops a trailing "# …" that is outside quotes.
func stripComment(s string) string {
	var quote rune
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return s[:i]
		}
	}
	return s
}

// splitFlow splits a flow list body on commas outside quotes.
func splitFlow(s string) []string {
	var out []string
	var quote rune
	start := 0
	for i, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ',':
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

// scalar unquotes one YAML scalar, dropping a trailing comment.
func scalar(s string) (string, bool) {
	s = strings.TrimSpace(stripComment(s))
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		s = s[1 : len(s)-1]
	}
	return s, s != ""
}

// projectMocksPath finds the .alcatraz/mocks.yml governing dir: the nearest
// one walking up, stopping at the filesystem root.
func projectMocksPath(dir string) string {
	dir = filepath.Clean(dir)
	for {
		p := filepath.Join(dir, ".alcatraz", "mocks.yml")
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func cmdMocksMD(args []string) error {
	fs := flag.NewFlagSet("mocks-md", flag.ContinueOnError)
	cwd := fs.String("cwd", "", "project directory (default: current directory)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Print(mocksMarkdown(resolveCwd(*cwd)))
	return nil
}

func resolveCwd(cwd string) string {
	if cwd != "" {
		return cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "/workspace"
}

// mocksMarkdown renders the effective mock list for cwd. Never fails: a broken
// project file just drops out, and the built-in pack is always there.
func mocksMarkdown(cwd string) string {
	pack, _ := parseMocks(builtinPack)
	var project *mockSet
	projectFile := projectMocksPath(cwd)
	if projectFile != "" {
		if data, err := os.ReadFile(projectFile); err == nil {
			project, _ = parseMocks(data)
		}
	}

	var b strings.Builder
	b.WriteString("## Mock data (Alcatraz Guard)\n\n")
	b.WriteString("In mocks, fixtures and tests use **only** these values. Any other realistic\n")
	b.WriteString("CPF/CNPJ/card/email/phone/key is redacted by the protection layer and your test\n")
	b.WriteString("will break. Need another one? Ask the user to run\n")
	b.WriteString("`alcatraz guard allow \"<value>\" --type <type>` (adds it to this project's\n")
	b.WriteString("`.alcatraz/mocks.yml`). Never invent look-alike real data.\n\n")
	writeSet(&b, "Built-in", pack)
	if project != nil && !project.empty() {
		writeSet(&b, "This project ("+projectFile+")", project)
	}
	return b.String()
}

func writeSet(b *strings.Builder, title string, set *mockSet) {
	if set == nil || set.empty() {
		return
	}
	fmt.Fprintf(b, "%s:\n", title)
	types := append([]string(nil), set.types...)
	sort.Strings(types)
	for _, t := range types {
		quoted := make([]string, 0, len(set.values[t]))
		for _, v := range set.values[t] {
			quoted = append(quoted, "`"+v+"`")
		}
		fmt.Fprintf(b, "- %s: %s\n", t, strings.Join(quoted, ", "))
	}
	b.WriteString("\n")
}
