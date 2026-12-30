package main

import (
	"os"
	"strings"

	"github.com/twisker/tenrein/internal/cli"
	"github.com/twisker/tenrein/internal/launcher"
	"github.com/twisker/tenrein/internal/shim"
)

// isSelf reports whether we were invoked as tenrein itself rather than
// through a shim name such as "claude" (FR-SHIM-02).
func isSelf(name string) bool {
	n := strings.ToLower(name)
	return n == "tenrein" || n == "trn" || strings.HasPrefix(n, "tenrein-") || strings.HasPrefix(n, "tenrein_")
}

func main() {
	if name := shim.CommandName(os.Args[0]); !isSelf(name) {
		os.Exit(launcher.Main(os.Args[0], os.Args[1:]))
	}
	os.Exit(cli.Execute())
}
