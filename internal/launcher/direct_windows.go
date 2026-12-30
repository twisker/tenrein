//go:build windows

package launcher

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
)

// Direct runs the real program with inherited stdio and returns its exit
// code. Windows has no exec(), so the shim stays as a thin parent and
// ignores Ctrl-C (the child receives it from the console directly).
func Direct(name, real string, argv []string) int {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = directEnv(name, real)
	signal.Ignore(os.Interrupt)
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "tenrein: run %s: %v\n", argv[0], err)
		return 126
	}
	return 0
}
