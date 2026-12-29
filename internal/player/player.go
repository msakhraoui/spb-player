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

func (p *Player) LoadPlaylist(urls []string, startIdx int) error {
	if len(urls) == 0 {
		return nil
	}
	if startIdx < 0 || startIdx >= len(urls) {
		startIdx = 0
	}
	if err := Send(p.conn, "stop"); err != nil {
		return err
	}
	if err := Send(p.conn, "playlist-clear"); err != nil {
		return err
	}
	for _, u := range urls {
		if err := Send(p.conn, "loadfile", u, "append"); err != nil {
			return err
		}
	}
	return Send(p.conn, "set_property", "playlist-pos", startIdx)
}

func (p *Player) TogglePause() error {
	return Send(p.conn, "cycle", "pause")
}

func (p *Player) Seek(seconds float64) error {
	return Send(p.conn, "seek", seconds, "absolute")
}

func (p *Player) Next() error {
	return Send(p.conn, "playlist-next", "force")
}

func (p *Player) Prev() error {
	return Send(p.conn, "playlist-prev", "force")
}

func (p *Player) SetShuffle(on bool) error {
	v := "no"
	if on {
		v = "yes"
	}
	return Send(p.conn, "set_property", "shuffle", v)
}

func (p *Player) SetRepeat(mode string) error {
	switch mode {
	case "one":
		_ = Send(p.conn, "set_property", "loop-playlist", "no")
		return Send(p.conn, "set_property", "loop-file", "inf")
	case "all":
		_ = Send(p.conn, "set_property", "loop-file", "no")
		return Send(p.conn, "set_property", "loop-playlist", "inf")
	default:
		_ = Send(p.conn, "set_property", "loop-file", "no")
		return Send(p.conn, "set_property", "loop-playlist", "no")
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
