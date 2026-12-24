package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/msakhraoui/spb-player/internal/player"
	"github.com/msakhraoui/spb-player/internal/queue"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

type fakePlayer struct {
	loaded []string
	pauses int
	seeks  []float64
	events chan player.Event
}

func newFakePlayer() *fakePlayer {
	return &fakePlayer{events: make(chan player.Event, 8)}
}

func (f *fakePlayer) Load(url string) error {
	f.loaded = append(f.loaded, url)
	return nil
}

func (f *fakePlayer) TogglePause() error {
	f.pauses++
	return nil
}

func (f *fakePlayer) Seek(seconds float64) error {
	f.seeks = append(f.seeks, seconds)
	return nil
}

func (f *fakePlayer) Events() <-chan player.Event {
	return f.events
}

func TestPKeyCallsTogglePause(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(ytmusic.Track{VideoID: "a", Title: "A", Artist: "Art"})
	m := New(fp, &q)

	_, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})

	if fp.pauses != 1 {
		t.Fatalf("TogglePause calls = %d, want 1", fp.pauses)
	}
}

func TestEndFileEOFLoadsNextTrack(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(
		ytmusic.Track{VideoID: "a", Title: "A"},
		ytmusic.Track{VideoID: "b", Title: "B"},
	)
	m := New(fp, &q)

	_, _ = m.Update(mpvEventMsg(player.Event{Event: "end-file", Reason: "eof"}))

	if len(fp.loaded) != 1 {
		t.Fatalf("Load calls = %d, want 1: %v", len(fp.loaded), fp.loaded)
	}
	want := ytmusic.Track{VideoID: "b"}.URL()
	if fp.loaded[0] != want {
		t.Errorf("Load URL = %q, want %q", fp.loaded[0], want)
	}
}
