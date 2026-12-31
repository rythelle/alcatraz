package guard

import "testing"

func TestMaskIsRuneSafeAndHidesShortValues(t *testing.T) {
	for in, want := range map[string]string{
		"abcde":        "•••••",
		"12345678":     "••••••••",
		"ação-secreta": "aç••••••••ta",
		"sk-ant-12345": "sk••••••••45",
	} {
		if got := Mask(in); got != want {
			t.Errorf("Mask(%q) = %q, want %q", in, got, want)
		}
	}
}
