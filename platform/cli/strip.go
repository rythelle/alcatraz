package main

import (
	"strings"
	"unicode"
)

// stripControl drops control characters (ESC, BEL, CR, ...) so text from the
// sandbox or the web can't drive the operator's terminal. Newlines and tabs are
// turned into spaces when keepNewlines is false.
func stripControl(s string, keepNewlines bool) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' && keepNewlines {
			return r
		}
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return -1
		}
		return r
	}, s)
}
