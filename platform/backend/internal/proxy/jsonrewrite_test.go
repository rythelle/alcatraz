package proxy

import (
	"strings"
	"testing"

	"github.com/alcatraz/alcatraz/internal/rules"
)

const testGHToken = "ghp_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789"

// A map keeps only the last of two equal keys, so the first value was never
// scanned and the raw body (secret included) went upstream.
func TestSanitizeJSON_DuplicateKeysAreAllScanned(t *testing.T) {
	in := `{"text":"` + testGHToken + `","text":"hello"}`
	r := SanitizeJSON(in, false)
	if strings.Contains(r.Output, testGHToken) || !r.Modified {
		t.Fatalf("secret in a duplicate key survived: %s", r.Output)
	}
	if strings.Count(r.Output, `"text"`) != 2 {
		t.Fatalf("duplicate key dropped: %s", r.Output)
	}
}

func TestSanitizeJSON_ObjectKeysAreScanned(t *testing.T) {
	r := SanitizeJSON(`{"`+testGHToken+`":"x"}`, false)
	if strings.Contains(r.Output, testGHToken) {
		t.Fatalf("secret used as an object key survived: %s", r.Output)
	}
}

// Re-serialising must not reorder keys (prompt caching keys on the exact
// prefix), lose number precision or escape HTML characters.
func TestSanitizeJSON_RewriteKeepsShape(t *testing.T) {
	in := `{"z":1,"big":12345678901234567891,"f":1.50,"a":[true,null,"<b>&</b>"],"s":"` + testGHToken + `"}`
	r := SanitizeJSON(in, false)
	if !r.Modified {
		t.Fatal("expected a redaction")
	}
	for _, want := range []string{`{"z":1,"big":12345678901234567891,"f":1.50,"a":[true,null,"<b>&</b>"],"s":"`} {
		if !strings.HasPrefix(r.Output, want) {
			t.Fatalf("shape changed:\n got %s\nwant prefix %s", r.Output, want)
		}
	}
}

func TestSanitizeJSON_UntouchedBodyIsByteIdentical(t *testing.T) {
	in := "{ \"b\" : 2,\n \"a\": \"plain text\" }"
	r := SanitizeJSON(in, false)
	if r.Modified || r.Output != in {
		t.Fatalf("clean body changed: %q", r.Output)
	}
}

func TestSanitizeJSON_InvalidOrMultipleValuesFallBackToText(t *testing.T) {
	for _, in := range []string{
		`{"a":"` + testGHToken + `"} {"b":1}`,
		`{"a":"` + testGHToken + `"`,
		`not json ` + testGHToken,
	} {
		r := SanitizeJSON(in, false)
		if strings.Contains(r.Output, testGHToken) {
			t.Errorf("secret survived the text fallback: %q", r.Output)
		}
	}
}

func TestSanitizeJSON_NestedStructure(t *testing.T) {
	in := `{"messages":[{"role":"user","content":[{"type":"text","text":"key ` + testGHToken + `"}]},{"role":"assistant","content":"ok"}],"n":[1,[2,[3]],{}]}`
	r := SanitizeJSON(in, false)
	if strings.Contains(r.Output, testGHToken) {
		t.Fatalf("nested secret survived: %s", r.Output)
	}
	want := `{"messages":[{"role":"user","content":[{"type":"text","text":"key `
	if !strings.HasPrefix(r.Output, want) || !strings.HasSuffix(r.Output, `"}]},{"role":"assistant","content":"ok"}],"n":[1,[2,[3]],{}]}`) {
		t.Fatalf("structure changed: %s", r.Output)
	}
}

func TestAllowListMatchesWholeTokensOnly(t *testing.T) {
	rs, err := rules.Parse([]byte("allow:\n  - aBcDeF\n  - test@example.com\n"))
	if err != nil {
		t.Fatal(err)
	}
	out := SanitizeJSONWithRules(`{"a":"`+testGHToken+`","b":"mail test@example.com ok"}`, rs, false).Output
	if strings.Contains(out, testGHToken) || strings.Contains(out, "ghp_aBcDeF") {
		t.Fatalf("allow entry unmasked part of a longer secret: %s", out)
	}
	if !strings.Contains(out, "test@example.com") {
		t.Fatalf("exact allowed value was redacted: %s", out)
	}
}

func TestDetectProviderIsAnchored(t *testing.T) {
	cases := map[string]string{
		"api.anthropic.com":                     "anthropic",
		"api.anthropic.com:443":                 "anthropic",
		"API.Anthropic.com.":                    "anthropic",
		"api.anthropic.com.evil.test":           "unknown",
		"evilanthropic.com":                     "unknown",
		"cloudcode-pa.googleapis.com":           "google",
		"us-central1-aiplatform.googleapis.com": "google",
		"storage.googleapis.com":                "unknown",
	}
	for host, want := range cases {
		if got := DetectProvider(host); got != want {
			t.Errorf("DetectProvider(%q) = %q, want %q", host, got, want)
		}
	}
}

// (?i) patterns match the long s (U+017F) as "s"; the prefilter must not skip
// them for it.
func TestPrefilterFoldsLongS(t *testing.T) {
	out := SanitizeText("paſsword=hunter2hunter2", false).Output
	if strings.Contains(out, "hunter2hunter2") {
		t.Fatalf("long-s spelling evaded the prefilter: %q", out)
	}
}
