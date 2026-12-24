package player

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"time"
)

type Player struct {
	cmd        *exec.Cmd
	conn       net.Conn
	socketPath string
}

// New spawns mpv, connects to its IPC socket, and returns a Player.
func New(socketPath string) (*Player, error) {
	cmd, conn, err := Start(socketPath)
	if err != nil {
		return nil, err
	}
	return &Player{
		cmd:        cmd,
		conn:       conn,
		socketPath: socketPath,
	}, nil
}

func (p *Player) Load(url string) error {
	return Send(p.conn, "loadfile", url)
}

func (p *Player) TogglePause() error {
	return Send(p.conn, "cycle", "pause")
}

func (p *Player) Seek(seconds float64) error {
	return Send(p.conn, "seek", seconds, "absolute")
}

func (p *Player) AddVolume(delta float64) error {
	return Send(p.conn, "add", "volume", delta)
}

func (p *Player) Observe(props ...string) error {
	return Observe(p.conn, props...)
}

func (p *Player) Events() <-chan Event {
	return Events(p.conn)
}

// Close closes the IPC connection, kills and reaps mpv, and removes the socket file.
func (p *Player) Close() error {
	var err error
	if p.conn != nil {
		err = p.conn.Close()
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
	}
	if p.socketPath != "" {
		_ = os.Remove(p.socketPath)
	}
	return err
}

// Start launches mpv with an idle IPC socket and returns the running
// command plus a connection to the socket once it accepts dials.
func Start(socketPath string) (*exec.Cmd, net.Conn, error) {
	cmd := exec.Command("mpv",
		"--idle",
		"--no-video",
		"--keep-open=no",
		"--cache=yes",
		"--demuxer-readahead-secs=5",
		"--ytdl-format=bestaudio/best",
		"--input-ipc-server="+socketPath,
	)
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start mpv: %w", err)
	}

	var conn net.Conn
	var lastErr error
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c, err := net.Dial("unix", socketPath)
		if err == nil {
			conn = c
			break
		}
		lastErr = err
		time.Sleep(50 * time.Millisecond)
	}

	if conn == nil {
		_ = cmd.Process.Kill()
		return nil, nil, fmt.Errorf("connect to mpv socket %s: %w", socketPath, lastErr)
	}
	return cmd, conn, nil
}

// Send writes one mpv IPC command as a JSON line to conn.
func Send(conn net.Conn, args ...any) error {
	payload := struct {
		Command []any `json:"command"`
	}{Command: args}
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = conn.Write(b)
	return err
}

// Observe asks mpv to emit property-change events for the given properties.
func Observe(conn net.Conn, props ...string) error {
	for i, p := range props {
		if err := Send(conn, "observe_property", i+1, p); err != nil {
			return err
		}
	}
	return nil
}
