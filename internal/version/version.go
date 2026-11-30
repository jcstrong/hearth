// Package version holds build metadata injected via -ldflags.
package version

import "runtime"

var (
	// Version is set at build time with -X; "dev" when built without it.
	Version = "dev"
	// Commit is the short git commit, set at build time.
	Commit = "none"
)

// GoVersion reports the Go toolchain the binary was built with.
func GoVersion() string { return runtime.Version() }
