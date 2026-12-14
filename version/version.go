// Package version is the game's version number, in one place.
//
// The number lives in the VERSION file next to this one (embedded at build
// time, so `go run` knows it too). It follows semantic versioning,
// MAJOR.MINOR.PATCH: while the game is 0.x, bump MINOR for new features or
// rule changes and PATCH for fixes. To release: edit VERSION, add a
// section to CHANGELOG.md, commit, then tag it (git tag v0.3.0).
//
// scripts/build.sh also stamps Commit with the git commit it was built
// from, so a build made between releases can be told apart.
package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var raw string

// Commit is the short git commit of the build, set by scripts/build.sh
// with -ldflags "-X cardgame/version.Commit=...". Empty for `go run`.
var Commit = ""

// Number is the version without a "v", e.g. "0.2.0".
func Number() string { return strings.TrimSpace(raw) }

// String is the version as shown to players, e.g. "v0.2.0", or
// "v0.2.0 (3f2a1bc)" for a build that recorded its commit.
func String() string {
	s := "v" + Number()
	if Commit != "" {
		s += " (" + Commit + ")"
	}
	return s
}

// Compatible reports whether a client and server speak the same game:
// the same MAJOR.MINOR (patch releases only fix things, so they mix).
func Compatible(a, b string) bool {
	return majorMinor(a) == majorMinor(b)
}

func majorMinor(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return v
	}
	return parts[0] + "." + parts[1]
}
