//go:build !windows

package player

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
)

// SocketPath is where mpv listens for this process.
func SocketPath() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, fmt.Sprintf("spb-%d.sock", os.Getpid()))
}

func dialIPC(path string) (net.Conn, error) {
	return net.Dial("unix", path)
}
