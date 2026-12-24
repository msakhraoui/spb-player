package state

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type State struct {
	PlaylistID    string `json:"playlist_id,omitempty"`
	PlaylistTitle string `json:"playlist_title,omitempty"`
	TrackVideoID  string `json:"track_video_id,omitempty"`
}

func statePath() (string, error) {
	if dir := os.Getenv("SPB_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "state.json"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "spb-player", "state.json"), nil
}

func Load() State {
	p, err := statePath()
	if err != nil {
		return State{}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return State{}
	}
	var s State
	_ = json.Unmarshal(b, &s)
	return s
}

func Save(s State) error {
	p, err := statePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(b, '\n'), 0o600)
}
