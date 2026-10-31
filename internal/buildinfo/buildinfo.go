// Package buildinfo holds version metadata injected at build time via -ldflags.
package buildinfo

var (
	// Version is the release version (git describe).
	Version = "dev"
	// Commit is the short git commit hash.
	Commit = "none"
	// BuildTime is the UTC build timestamp (RFC 3339).
	BuildTime = "unknown"
)
