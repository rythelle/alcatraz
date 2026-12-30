package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

// ── json-field ──────────────────────────────────────────────────────────────

// cmdJSONField prints one top-level string field of the JSON object on stdin
// (e.g. session_id from a hook payload). Missing field or bad JSON print
// nothing and exit 0: hook adapters treat "unknown" as "skip".
func cmdJSONField(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("json-field needs the field name")
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
	if err != nil {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal(data, &obj) != nil {
		return nil
	}
	if s, ok := obj[args[0]].(string); ok {
		fmt.Println(clean(s))
	}
	return nil
}

// clean makes a value safe for one TSV cell and a terminal: control
// characters (tabs, newlines and ESC included), line separators and bidi
// overrides become spaces, and runs of whitespace collapse.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' ||
			(r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
