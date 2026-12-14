package version

import (
	"regexp"
	"testing"
)

func TestNumberIsSemver(t *testing.T) {
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(Number()) {
		t.Fatalf("VERSION = %q, want MAJOR.MINOR.PATCH", Number())
	}
}

func TestCompatible(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.2.0", true},
		{"0.2.0", "v0.2.3", true},
		{"0.2.0", "0.3.0", false},
		{"1.2.0", "0.2.0", false},
	} {
		if got := Compatible(c.a, c.b); got != c.want {
			t.Errorf("Compatible(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
