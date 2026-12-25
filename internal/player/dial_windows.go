//go:build windows

package player

import (
	"fmt"
	"net"
	"os"
	"time"

	"github.com/Microsoft/go-winio"
)

// SocketPath is a named pipe: mpv on Windows does not use unix sockets.
func SocketPath() string {
	return fmt.Sprintf(`\\.\pipe\spb-%d`, os.Getpid())
}

func dialIPC(path string) (net.Conn, error) {
	timeout := 200 * time.Millisecond
	return winio.DialPipe(path, &timeout)
}
