//go:build !windows

package launcher

import (
	"fmt"
	"os"
	"syscall"
)

// Direct replaces the current process with the real program, preserving
// pid, signals, stdio and exit status exactly.
func Direct(name, real string, argv []string) int {
	err := syscall.Exec(argv[0], argv, directEnv(name, real))
	fmt.Fprintf(os.Stderr, "tenrein: exec %s: %v\n", argv[0], err)
	return 126
}
