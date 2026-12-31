package version

import "testing"

func TestDefaultIsDev(t *testing.T) {
	if Version != "dev" {
		t.Errorf("Version = %q, want dev unless stamped by -ldflags", Version)
	}
	if IsRelease() {
		t.Error("a dev build is not a release")
	}
}

func TestIsRelease(t *testing.T) {
	old := Version
	t.Cleanup(func() { Version = old })
	for v, want := range map[string]bool{"v1.2.3": true, "v0.1.0-rc1": true, "dev": false, "": false, "1.2.3": false} {
		Version = v
		if IsRelease() != want {
			t.Errorf("IsRelease(%q) = %v, want %v", v, !want, want)
		}
	}
}
