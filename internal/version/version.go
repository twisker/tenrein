// Package version exposes build metadata injected via -ldflags.
package version

import (
	"fmt"
	"runtime"
)

var (
	// Version is the semantic version, set at build time.
	Version = "dev"
	// Commit is the short git commit, set at build time.
	Commit = "none"
)

// ProtocolVersion is the control-protocol version spoken between
// controllers, nodes and hosts. Bump on incompatible changes.
const ProtocolVersion = 1

// String returns a human-readable version line.
func String() string {
	return fmt.Sprintf("tenrein %s (%s) %s/%s proto=%d", Version, Commit, runtime.GOOS, runtime.GOARCH, ProtocolVersion)
}
