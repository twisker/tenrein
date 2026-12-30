package node

import (
	"os"

	"github.com/twisker/tenrein/internal/paths"
)

func hostSock(id string) string { return paths.HostSocket(id) }

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
