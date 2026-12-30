package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/alcatraz/alcatraz/internal/rules"
)

type Detection struct {
	Pattern string `json:"pattern"`
	Count   int    `json:"count"`
}

type SanitizeResult struct {
	Output     string
	Detections []Detection
	Modified   bool
}

// dynamicRefRe matches a CloudFormation dynamic reference —
// `{{resolve:secretsmanager:<name>:SecretString}}`, `{{resolve:ssm:<name>:<v>}}`
// and friends. The inner `${...}` alternative lets a Serverless variable sit
// inside the name (`notifier-${self:custom.stage}-token`), which is the common
// shape. A reference is a pointer to a secret store, never a secret value.
var dynamicRefRe = regexp.MustCompile(`\{\{resolve:(?:[^{}]|\$\{[^{}]*\})*\}\}`)

// placeholder builds the stand-in for an allowlisted value, which the pipeline
// must leave alone.
//
// The `$` separators are load-bearing: the assignment patterns (env_secret,
// generic_secret) capture their value as a run of `[^\s\n;,$]{8,}`, which `$`
// cuts short. Without them an allowlisted value sitting in `API_TOKEN: <value>`
// would be redacted anyway — destroying the placeholder, so step ⑥ would find
// nothing to restore and the original value would be lost for good.
//
// The same trick deliberately is NOT used for dynamic references: hiding a
// span mid-value also hides whatever is glued to it, which turns protection
// into an evasion. Those are handled by position — see applyPatternOutsideRefs.
func placeholder(kind string, i int) string {
	return fmt.Sprintf("\x00ALCZ$%s$%d$\x00", kind, i)
}

// replaceWholeToken replaces each occurrence of lit in text that stands
// alone, and reports how many it replaced. An occurrence is glued (and left
// for the detectors) when the character next to it is a letter, digit or
// underscore, or a joiner (. - @ / +) followed by one: "x.lit", "lit.evil.net"
// and "123.lit" all continue a longer address, number or key, while
// "lit." at the end of a sentence does not. The placeholders of step ① start
// and end with NUL, so a literal next to one still stands alone.
func replaceWholeToken(text, lit, repl string) (string, int) {
	var b strings.Builder
	n, rest := 0, text
	for {
		i := strings.Index(rest, lit)
		if i < 0 {
			break
		}
		if gluedBefore(rest[:i]) || gluedAfter(rest[i+len(lit):]) {
			_, size := utf8.DecodeRuneInString(rest[i:])
			b.WriteString(rest[:i+size])
			rest = rest[i+size:]
			continue
		}
		b.WriteString(rest[:i])
		b.WriteString(repl)
		rest = rest[i+len(lit):]
		n++
	}
	if n == 0 {
		return text, 0
	}
	b.WriteString(rest)
	return b.String(), n
}

func gluedBefore(s string) bool {
	r, size := utf8.DecodeLastRuneInString(s)
	if size == 0 {
		return false
	}
	if isWordRune(r) {
		return true
	}
	if !isJoiner(r) {
		return false
	}
	r2, size2 := utf8.DecodeLastRuneInString(s[:len(s)-size])
	return size2 > 0 && isWordRune(r2)
}

func gluedAfter(s string) bool {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return false
	}
	if isWordRune(r) {
		return true
	}
	if !isJoiner(r) {
		return false
	}
	r2, size2 := utf8.DecodeRuneInString(s[size:])
	return size2 > 0 && isWordRune(r2)
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isJoiner(r rune) bool {
	return strings.ContainsRune(".-@/+", r)
}

// AcceptProjectMock reports whether a value from a project's mocks.yml may be
// allowlisted: only when the Guard, in strict mode and with no user rules,
// would redact that exact value on its own and as one piece. (Strict, so
// that bare e-mails count: that is the mode where a mock e-mail matters.) That admits a complete card, CPF,
// CNPJ, e-mail, phone or key, and refuses fragments ("-", "@", "sk-ant-"),
// context words a detector keys on ("password=", "Bearer") and anything else
// whose allowance would unmask more than itself.
func AcceptProjectMock(v string) bool {
	if strings.TrimSpace(v) != v || len(v) < 6 {
		return false
	}
	out, dets, _ := sanitizePipeline(v, strictOnly, nil, false)
	return len(dets) == 1 && dets[0].Count == 1 && wholeMarker.MatchString(out)
}

var strictOnly = &rules.RuleSet{Strict: true}

var wholeMarker = regexp.MustCompile(`^\[REDACTED_BY_ALCATRAZ_[A-Z0-9_]+\]$`)

// applyPattern replaces every valid match of sp in text with its replacement,
// honoring an optional structural validator. It returns the (possibly)
// rewritten text and the number of matches actually redacted. Matches that
// fail sp.Validate are left in place and not counted.
func applyPattern(sp SensitivePattern, text string, v *Vault) (string, int) {
	return applyPatternOutsideRefs(sp, text, v, nil)
}

// applyPatternOutsideRefs is applyPattern with dynamic-reference awareness.
// refs are the `{{resolve:...}}` spans in text; a match is left alone only
// when the reference is the sole reason it matched.
func applyPatternOutsideRefs(sp SensitivePattern, text string, v *Vault, refs [][]int) (string, int) {
	validate := patternValidators[sp.Name]
	locs := sp.Regex.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return text, 0
	}

	var b strings.Builder
	last, count := 0, 0
	for _, loc := range locs {
		m := text[loc[0]:loc[1]]
		if validate != nil && !validate(m) {
			continue
		}
		if len(refs) > 0 && matchIsJustARef(sp, validate, text, loc, refs) {
			continue
		}
		b.WriteString(text[last:loc[0]])
		b.WriteString(tokenOrMarker(v, m, sp.Replacement))
		last = loc[1]
		count++
	}
	if count == 0 {
		return text, 0
	}
	b.WriteString(text[last:])
	return b.String(), count
}

// matchIsJustARef reports whether the match at loc only matched because of the
// dynamic reference(s) it covers. Cut the reference text out of the match and
// ask the pattern again: `TOKEN: '{{resolve:ssm:/a/b:1}}'` reduces to
// `TOKEN: ”`, which is not a secret, so the reference is kept. But
// `TOKEN: {{resolve:a}}hunter2secret` reduces to `TOKEN: hunter2secret`, which
// still matches — so it is redacted, reference and all. Without this second
// question, gluing a reference in front of a secret would suppress redaction.
func matchIsJustARef(sp SensitivePattern, validate func(string) bool, text string, loc []int, refs [][]int) bool {
	stripped, overlapped := cutRefSpans(text, loc, refs)
	if !overlapped {
		return false
	}
	for _, m := range sp.Regex.FindAllString(stripped, -1) {
		if validate == nil || validate(m) {
			return false
		}
	}
	return true
}

// cutRefSpans returns the match text with the parts covered by refs removed.
// overlapped is false when the match touches no reference at all.
func cutRefSpans(text string, loc []int, refs [][]int) (string, bool) {
	var b strings.Builder
	pos := loc[0]
	overlapped := false
	for _, r := range refs {
		if r[1] <= loc[0] || r[0] >= loc[1] {
			continue
		}
		overlapped = true
		s, e := max(r[0], loc[0]), min(r[1], loc[1])
		if pos < s {
			b.WriteString(text[pos:s])
		}
		if e > pos {
			pos = e
		}
	}
	if !overlapped {
		return "", false
	}
	if pos < loc[1] {
		b.WriteString(text[pos:loc[1]])
	}
	return b.String(), true
}

// refSpans locates the dynamic references in text, cheaply skipping the scan
// for the overwhelming majority of bodies that contain none.
func refSpans(text string) [][]int {
	if !strings.Contains(text, "{{resolve:") {
		return nil
	}
	return dynamicRefRe.FindAllStringIndex(text, -1)
}

func SanitizeText(text string, dryRun bool) SanitizeResult {
	detections := make([]Detection, 0)
	modified := false

	lower := strings.ToLower(text)
	for _, sp := range SensitivePatterns {
		if canSkip(sp.Name, lower) {
			continue
		}
		out, count := applyPattern(sp, text, nil)
		if count == 0 {
			continue
		}

		detections = append(detections, Detection{
			Pattern: sp.Name,
			Count:   count,
		})

		if !dryRun {
			text = out
			lower = strings.ToLower(text)
			modified = true
		}
	}

	return SanitizeResult{
		Output:     text,
		Detections: detections,
		Modified:   modified,
	}
}

// SanitizeJSON runs the built-in Guard patterns only (no user rules).
// Retained for callers and tests that don't have a RuleSet.
func SanitizeJSON(rawJSON string, dryRun bool) SanitizeResult {
	return SanitizeJSONWithRules(rawJSON, nil, dryRun)
}

// SanitizeJSONWithVault is SanitizeJSONWithRules with reversible tokenization:
// when v is non-nil, redactions become vault tokens (restored on the response
// path) instead of destructive markers. A nil v is exactly SanitizeJSONWithRules.
func SanitizeJSONWithVault(rawJSON string, rs *rules.RuleSet, v *Vault, dryRun bool) SanitizeResult {
	return sanitizeJSON(rawJSON, rs, v, dryRun)
}

// SanitizeJSONWithRules sanitizes a JSON body running the full Guard
// pipeline for every string value: ① protect allowlisted values, ② custom user
// rules, ③ inline code markers, ④ built-in patterns (with validators, dynamic-
// reference awareness and, in strict mode, the strict-only patterns), ⑤
// anti-evasion, ⑥ restore allowlisted values. A nil rs applies built-in
// patterns only. Non-JSON input is treated as a single text blob so the
// pipeline still applies (used by the `-check` CLI path).
func SanitizeJSONWithRules(rawJSON string, rs *rules.RuleSet, dryRun bool) SanitizeResult {
	return sanitizeJSON(rawJSON, rs, nil, dryRun)
}

func sanitizeJSON(rawJSON string, rs *rules.RuleSet, v *Vault, dryRun bool) SanitizeResult {
	out, detections, modified, err := rewriteJSONStrings(rawJSON, func(s string) (string, []Detection, bool) {
		return sanitizePipeline(s, rs, v, dryRun)
	})
	if err != nil {
		// Not a single valid JSON value: treat it as one text blob so the
		// pipeline still applies.
		text, dets, mod := sanitizePipeline(rawJSON, rs, v, dryRun)
		output := rawJSON
		if mod && !dryRun {
			output = text
		}
		return SanitizeResult{Output: output, Detections: dets, Modified: mod}
	}
	output := rawJSON
	if modified && !dryRun {
		output = out
	}
	return SanitizeResult{Output: output, Detections: detections, Modified: modified}
}

// rewriteJSONStrings runs fn over every string in a JSON document, object
// keys included, and rebuilds the document token by token. Unlike a decode
// into map[string]any it keeps duplicate keys (a map keeps only the last one,
// so {"text":"<secret>","text":"hi"} used to be judged clean and forwarded
// raw), key order (which prompt caching depends on) and number precision.
// It returns an error for anything that isn't exactly one JSON value.
func rewriteJSONStrings(raw string, fn func(string) (string, []Detection, bool)) (string, []Detection, bool, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()

	type frame struct {
		obj     bool
		n       int
		wantKey bool
	}
	var (
		b          strings.Builder
		stack      []frame
		detections []Detection
		modified   bool
		topLevel   int
	)
	b.Grow(len(raw))

	writeString := func(s string) error {
		out, dets, mod := fn(s)
		if mod {
			modified = true
			detections = append(detections, dets...)
			s = out
		}
		enc, err := marshalNoHTMLEscape(s)
		if err != nil {
			return err
		}
		b.Write(enc)
		return nil
	}
	// beforeValue writes the separator a value needs and updates its parent.
	beforeValue := func() error {
		if len(stack) == 0 {
			topLevel++
			if topLevel > 1 {
				return fmt.Errorf("more than one top-level JSON value")
			}
			return nil
		}
		f := &stack[len(stack)-1]
		if f.obj {
			f.wantKey = true
			f.n++
			return nil
		}
		if f.n > 0 {
			b.WriteByte(',')
		}
		f.n++
		return nil
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, false, err
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{', '[':
				if err := beforeValue(); err != nil {
					return "", nil, false, err
				}
				b.WriteByte(byte(t))
				stack = append(stack, frame{obj: t == '{', wantKey: t == '{'})
			default:
				stack = stack[:len(stack)-1]
				b.WriteByte(byte(t))
			}
		case string:
			if n := len(stack); n > 0 && stack[n-1].obj && stack[n-1].wantKey {
				f := &stack[n-1]
				if f.n > 0 {
					b.WriteByte(',')
				}
				if err := writeString(t); err != nil {
					return "", nil, false, err
				}
				b.WriteByte(':')
				f.wantKey = false
				continue
			}
			if err := beforeValue(); err != nil {
				return "", nil, false, err
			}
			if err := writeString(t); err != nil {
				return "", nil, false, err
			}
		case json.Number:
			if err := beforeValue(); err != nil {
				return "", nil, false, err
			}
			b.WriteString(t.String())
		case bool:
			if err := beforeValue(); err != nil {
				return "", nil, false, err
			}
			b.WriteString(strconv.FormatBool(t))
		case nil:
			if err := beforeValue(); err != nil {
				return "", nil, false, err
			}
			b.WriteString("null")
		}
	}
	if topLevel != 1 || len(stack) != 0 {
		return "", nil, false, fmt.Errorf("incomplete JSON document")
	}
	return b.String(), detections, modified, nil
}

// marshalNoHTMLEscape encodes s as a JSON string without turning <, > and &
// into \u escapes, so untouched text keeps its original form.
func marshalNoHTMLEscape(s string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// sanitizePipeline runs the ordered six-step Guard pipeline over a single
// string value.
func sanitizePipeline(text string, rs *rules.RuleSet, v *Vault, dryRun bool) (string, []Detection, bool) {
	detections := make([]Detection, 0)

	// ① Protect user-allowlisted literals: swap each for an inert placeholder
	// so no later step redacts it, restored in step ⑥.
	var restore map[string]string
	if rs != nil {
		// Whole tokens only, like the mock literals below: a short allowed
		// value inside a longer secret must not unmask that part of it.
		for i, lit := range rs.Allow {
			if lit == "" || !strings.Contains(text, lit) {
				continue
			}
			tok := placeholder("ALLOW", i)
			out, n := replaceWholeToken(text, lit, tok)
			if n == 0 {
				continue
			}
			text = out
			if restore == nil {
				restore = make(map[string]string)
			}
			restore[tok] = lit
		}
		// Mock literals come from files the sandbox can write: whole tokens
		// only, so a listed value never unmasks part of a longer one.
		for i, lit := range rs.MockAllow {
			if lit == "" || !strings.Contains(text, lit) {
				continue
			}
			tok := placeholder("MOCK", i)
			out, n := replaceWholeToken(text, lit, tok)
			if n == 0 {
				continue
			}
			text = out
			if restore == nil {
				restore = make(map[string]string)
			}
			restore[tok] = lit
		}
	}

	// Infrastructure dynamic references. These name a secret, they never carry
	// one — the value is resolved at deploy time by CloudFormation, not stored
	// in the file — so redacting them corrupts the template. They are handled
	// by position in step ④ rather than swapped out here: a placeholder sitting
	// in the middle of a value would also hide whatever it is glued to.
	refs := refSpans(text)

	// ② Custom user rules (logged as custom:<name>).
	if rs != nil {
		for _, cr := range rs.Custom {
			count := 0
			text = cr.Re.ReplaceAllStringFunc(text, func(m string) string {
				count++
				return tokenOrMarker(v, m, cr.Replace)
			})
			if count > 0 {
				detections = append(detections, Detection{Pattern: "custom:" + cr.Name, Count: count})
			}
		}
	}

	// ③ Inline code markers.
	if rs != nil && rs.Markers.Enabled {
		out, count, unclosed := rs.Markers.Apply(text)
		if count > 0 {
			text = out
			detections = append(detections, Detection{Pattern: "marker", Count: count})
		}
		if unclosed {
			detections = append(detections, Detection{Pattern: "marker_unclosed", Count: 1})
		}
	}

	// ④ Built-in patterns (plus strict-only patterns in strict mode). The
	// lowercased copy backs the literal prefilter; it is only rebuilt after a
	// pattern actually rewrites the text, which is the rare case.
	lower := strings.ToLower(text)
	sweep := func(patterns []SensitivePattern) {
		for _, sp := range patterns {
			if canSkip(sp.Name, lower) {
				continue
			}
			out, count := applyPatternOutsideRefs(sp, text, v, refs)
			if count > 0 {
				detections = append(detections, Detection{Pattern: sp.Name, Count: count})
				text = out
				lower = strings.ToLower(text)
				refs = refSpans(text) // spans shifted with the rewrite
			}
		}
	}
	sweep(SensitivePatterns)
	if rs != nil && rs.Strict {
		sweep(StrictPatterns)
	}

	// ⑤ Anti-evasion: catch sensitive data hidden by encoding, digit
	// separators, Unicode digits, or reversal — forms the literal patterns
	// above miss. Runs after them so contiguous, forward-valid values are
	// already redacted and only transformed representations remain. Runs
	// before the allowlist restore so protected literals are never decoded.
	if out, dets := applyAntiEvasion(text, v); len(dets) > 0 {
		text = out
		detections = append(detections, dets...)
	}

	// ⑥ Restore allowlisted values.
	for token, lit := range restore {
		text = strings.ReplaceAll(text, token, lit)
	}

	return text, detections, len(detections) > 0
}

func IsJSON(contentType string) bool {
	return strings.Contains(strings.ToLower(contentType), "json")
}

func MergeDetections(all ...[]Detection) []Detection {
	merged := make(map[string]int)
	for _, dets := range all {
		for _, d := range dets {
			merged[d.Pattern] += d.Count
		}
	}
	result := make([]Detection, 0, len(merged))
	for name, count := range merged {
		result = append(result, Detection{Pattern: name, Count: count})
	}
	return result
}

func HasSensitiveContent(text string) bool {
	lower := strings.ToLower(text)
	for _, sp := range SensitivePatterns {
		if canSkip(sp.Name, lower) {
			continue
		}
		validate := patternValidators[sp.Name]
		if validate == nil {
			if sp.Regex.MatchString(text) {
				return true
			}
			continue
		}
		for _, m := range sp.Regex.FindAllString(text, -1) {
			if validate(m) {
				return true
			}
		}
	}
	return false
}

func CountMatches(text string) map[string]int {
	counts := make(map[string]int)
	lower := strings.ToLower(text)
	for _, sp := range SensitivePatterns {
		if canSkip(sp.Name, lower) {
			continue
		}
		validate := patternValidators[sp.Name]
		count := 0
		for _, m := range sp.Regex.FindAllString(text, -1) {
			if validate == nil || validate(m) {
				count++
			}
		}
		if count > 0 {
			counts[sp.Name] = count
		}
	}
	return counts
}
