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

// LoadPlaylist replaces mpv's internal playlist with urls and plays startIdx.
// Having the full queue inside mpv's playlist enables mpv-mpris Next/Prev/Seek.
func (p *Player) LoadPlaylist(urls []string, startIdx int) error {
	clean := make([]string, 0, len(urls))
	for _, u := range urls {
		if u != "" {
			clean = append(clean, u)
		}
	}
	if len(clean) == 0 {
		return Send(p.conn, "playlist-clear")
	}
	if startIdx < 0 {
		startIdx = 0
	}
	if startIdx >= len(clean) {
		startIdx = len(clean) - 1
	}

	if err := Send(p.conn, "playlist-clear"); err != nil {
		return err
	}

	// 1. Load the start track directly — this starts playback immediately.
	if err := Send(p.conn, "loadfile", clean[startIdx]); err != nil {
		return err
	}

	for i := 0; i < startIdx; i++ {
		if err := Send(p.conn, "loadfile", clean[i], "insert-at", i); err != nil {
			return err
		}
	}

	for i := startIdx + 1; i < len(clean); i++ {
		if err := Send(p.conn, "loadfile", clean[i], "append"); err != nil {
			return err
		}
	}
	return nil
}

func (p *Player) TogglePause() error {
	return Send(p.conn, "cycle", "pause")
}

func (p *Player) Seek(seconds float64) error {
	return Send(p.conn, "seek", seconds, "absolute")
}

func (p *Player) Next() error {
	return Send(p.conn, "playlist-next")
}

func (p *Player) Prev() error {
	return Send(p.conn, "playlist-prev")
}

func (p *Player) SetShuffle(on bool) error {
	return Send(p.conn, "set", "shuffle", on)
}

func (p *Player) SetRepeat(mode string) error {
	switch mode {
	case "one":
		if err := Send(p.conn, "set", "loop-playlist", "no"); err != nil {
			return err
		}
		return Send(p.conn, "set", "loop-file", "inf")
	case "all":
		if err := Send(p.conn, "set", "loop-file", "no"); err != nil {
			return err
		}
		return Send(p.conn, "set", "loop-playlist", "inf")
	default:
		if err := Send(p.conn, "set", "loop-file", "no"); err != nil {
			return err
		}
		return Send(p.conn, "set", "loop-playlist", "no")
	}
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

func (p *Player) Close() error {
	var err error
	if p.conn != nil {
		// Ask mpv to quit: on Windows, Kill may only stop a launcher shim.
		_ = Send(p.conn, "quit")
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
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		c, err := dialIPC(socketPath)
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

func Observe(conn net.Conn, props ...string) error {
	for i, p := range props {
		if err := Send(conn, "observe_property", i+1, p); err != nil {
			return err
		}
	}
	return nil
}
