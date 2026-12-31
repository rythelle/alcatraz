package guard

// Mock-data allowlist, CLI side.
//
// The Guard always lets three sets of exact literals through: the built-in
// pack (platform/backend/internal/mocks/pack.yml), the global allowlist in
// guard-rules.yml, and every mounted project's committed .alcatraz/mocks.yml.
// This file edits the last two and lists all three by origin. Literals only —
// never regex: a regex allow would open a predictable bypass.
//
// A project's mocks.yml sits in a repository the sandbox can write to, so the
// Guard honors one of its values only once the host has approved it: its hash
// must be in ~/.alcatraz/mock-approvals, which the sandbox never sees. Values
// added with `alcatraz guard allow` are approved as they are written; values
// that arrive any other way (an agent's edit, a teammate's commit) wait for
// `alcatraz guard mocks --approve`.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// AllowWarning is printed whenever a value is added: allowing it is a real
// loss of protection, for every project (the proxy cannot tell projects apart).
const AllowWarning = "⚠  Only add FICTITIOUS values. From now on this exact value is no longer\n" +
	"   protected by the Guard — in every mounted project, not just this one."

// ApprovalsFileName is the host-only file of approved project mock hashes.
// The Guard reads it as /etc/alcatraz/mock-approvals.
const ApprovalsFileName = "mock-approvals"

// ApprovalsPath is ~/.alcatraz/mock-approvals.
func ApprovalsPath() string {
	return filepath.Join(Dir(), ApprovalsFileName)
}

// MockHash is a value's approval fingerprint. It must match the Guard's
// mocks.Hash (platform/backend/internal/mocks): the tests of both pin the
// same vector.
func MockHash(value string) string {
	sum := sha256.Sum256([]byte("alcatraz-mock-v1\x00" + value))
	return hex.EncodeToString(sum[:])
}

// LoadApprovals reads the approved hashes. A missing file approves nothing.
func LoadApprovals() (map[string]bool, error) {
	out := map[string]bool{}
	data, err := os.ReadFile(ApprovalsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(line) == 64 && !strings.HasPrefix(line, "#") {
			out[strings.ToLower(line)] = true
		}
	}
	return out, nil
}

const approvalsHeader = "# Alcatraz: project mock values approved on this host (SHA-256, one per line).\n" +
	"# The Guard lets a value from a project's .alcatraz/mocks.yml through only if\n" +
	"# it is listed here. Managed by `alcatraz guard allow` and `guard mocks --approve`.\n"

// ApproveMocks adds the hashes of values not yet approved and returns how
// many it added.
func ApproveMocks(values ...string) (int, error) {
	approved, err := LoadApprovals()
	if err != nil {
		return 0, err
	}
	var add strings.Builder
	n := 0
	for _, v := range values {
		h := MockHash(v)
		if approved[h] {
			continue
		}
		approved[h] = true
		add.WriteString(h + "\n")
		n++
	}
	if n == 0 {
		return 0, nil
	}
	if err := EnsureDir(); err != nil {
		return 0, err
	}
	path := ApprovalsPath()
	if st, err := os.Stat(path); err != nil || st.Size() == 0 {
		if err := os.WriteFile(path, []byte(approvalsHeader), 0o600); err != nil {
			return 0, err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if _, err := f.WriteString(add.String()); err != nil {
		return 0, err
	}
	return n, nil
}

// PackPath is the built-in pack inside an Alcatraz checkout.
func PackPath(projectRoot string) string {
	return filepath.Join(projectRoot, "platform", "backend", "internal", "mocks", "pack.yml")
}

// ProjectMocksPath is a project's committed mocks file.
func ProjectMocksPath(projectDir string) string {
	return filepath.Join(projectDir, ".alcatraz", "mocks.yml")
}

// LoadMocks reads a mocks file into type -> values. A missing file is empty.
func LoadMocks(path string) (map[string][]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string][]string{}, nil
		}
		return nil, err
	}
	var f struct {
		Mocks map[string][]string `yaml:"mocks"`
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Mocks == nil {
		f.Mocks = map[string][]string{}
	}
	return f.Mocks, nil
}

func validLiteral(v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("the value is empty")
	}
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("the value must be a single line")
	}
	if strings.TrimSpace(v) != v {
		return fmt.Errorf("the value has leading/trailing spaces — the Guard matches exact literals")
	}
	return nil
}

// AddProjectMock adds value under mocks.<typ> in the project's mocks.yml,
// creating the file if needed and keeping its comments. Returns false when the
// value was already listed.
func AddProjectMock(projectDir, typ, value string) (bool, error) {
	if err := validLiteral(value); err != nil {
		return false, err
	}
	typ = strings.TrimSpace(typ)
	if typ == "" {
		typ = "other"
	}
	path := ProjectMocksPath(projectDir)
	existing, err := LoadMocks(path)
	if err != nil {
		return false, err
	}
	for _, v := range existing[typ] {
		if v == value {
			return false, nil
		}
	}

	data, _ := os.ReadFile(path)
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte(mocksTemplate)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("%s is not valid YAML: %w", path, err)
	}
	root := documentRoot(&doc)
	if root == nil {
		root = &yaml.Node{Kind: yaml.MappingNode}
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
	}
	mocksMap := ensureChild(root, "mocks", yaml.MappingNode)
	seq := ensureChild(mocksMap, typ, yaml.SequenceNode)
	seq.Content = append(seq.Content, quoted(value))

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	return true, writeYAML(path, &doc, 0o644)
}

// AddGlobalAllow appends value to guard-rules.yml's allow list.
func AddGlobalAllow(value string) (bool, error) {
	if err := validLiteral(value); err != nil {
		return false, err
	}
	if _, err := EnsureTemplate(); err != nil {
		return false, err
	}
	existing, err := Load()
	if err != nil {
		return false, err
	}
	for _, a := range existing.Allow {
		if a == value {
			return false, nil
		}
	}
	data, err := os.ReadFile(Path())
	if err != nil {
		return false, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("rules file is not valid YAML: %w", err)
	}
	root := documentRoot(&doc)
	if root == nil {
		root = &yaml.Node{Kind: yaml.MappingNode}
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
	}
	seq := ensureChild(root, "allow", yaml.SequenceNode)
	seq.Content = append(seq.Content, quoted(value))
	return true, writeYAML(Path(), &doc, 0o600)
}

// ensureChild returns m[key], creating it (or replacing a null/empty value,
// keeping its comments) with a node of the given kind.
func ensureChild(m *yaml.Node, key string, kind yaml.Kind) *yaml.Node {
	if idx := mappingValueIndex(m, key); idx >= 0 {
		n := m.Content[idx]
		if n.Kind == kind {
			// A flow sequence like `cpf: []` stays readable in block style
			// once it holds values.
			n.Style &^= yaml.FlowStyle
			return n
		}
		repl := &yaml.Node{Kind: kind, HeadComment: n.HeadComment, LineComment: n.LineComment, FootComment: n.FootComment}
		m.Content[idx] = repl
		return repl
	}
	n := &yaml.Node{Kind: kind}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, n)
	return n
}

func quoted(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Value: v, Style: yaml.DoubleQuotedStyle}
}

func writeYAML(path string, doc *yaml.Node, perm os.FileMode) error {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	enc.Close()
	return os.WriteFile(path, buf.Bytes(), perm)
}

const mocksTemplate = `# Alcatraz mock data — exact literals the Guard lets through for this project.
#
# Commit this file: it is shared with everyone (and every AI) working here.
# Only list FICTITIOUS values — each one stops being protected by the Guard.
# Literals only, never regex. The Guard keeps a value only when it would redact
# that exact value on its own (a complete card, CPF, CNPJ, e-mail, phone or
# key), and lets it through only as a whole word. Add values with:
#   alcatraz guard allow "<value>" --type <type>
mocks: {}
`

// MockOrigin is one source of always-allowed literals, for listing.
type MockOrigin struct {
	Name   string              // "Built-in", "Global", or the project name
	Path   string              // file it comes from
	Values map[string][]string // type -> values
	Err    error
	// Pending holds a project's values the host has not approved yet; the
	// Guard keeps redacting them. Always empty for the pack and global list.
	Pending map[string]bool
}

// EffectiveMocks lists every origin: the pack, the global allowlist, then each
// project (active workspace first) that has a mocks file.
func EffectiveMocks(projectRoot string, projects []string) []MockOrigin {
	var out []MockOrigin
	pack, err := LoadMocks(PackPath(projectRoot))
	out = append(out, MockOrigin{Name: "Built-in", Path: PackPath(projectRoot), Values: pack, Err: err})

	global := MockOrigin{Name: "Global", Path: Path(), Values: map[string][]string{}}
	if f, err := Load(); err != nil {
		global.Err = err
	} else if len(f.Allow) > 0 {
		global.Values["allow"] = f.Allow
	}
	out = append(out, global)

	approved, aerr := LoadApprovals()
	seen := map[string]bool{}
	for _, p := range projects {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		path := ProjectMocksPath(p)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		vals, err := LoadMocks(path)
		if err == nil && aerr != nil {
			err = fmt.Errorf("approvals unreadable (%s): %w", ApprovalsPath(), aerr)
		}
		pending := map[string]bool{}
		for _, vs := range vals {
			for _, v := range vs {
				if !approved[MockHash(v)] {
					pending[v] = true
				}
			}
		}
		out = append(out, MockOrigin{Name: filepath.Base(p), Path: path, Values: vals, Err: err, Pending: pending})
	}
	return out
}

// SortedTypes returns a set's types in stable order.
func SortedTypes(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
