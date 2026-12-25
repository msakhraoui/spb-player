package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/msakhraoui/spb-player/internal/player"
	"github.com/msakhraoui/spb-player/internal/queue"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

type fakePlayer struct {
	loaded        []string
	playlists     [][]string
	playlistStart []int
	pauses        int
	seeks         []float64
	nexts         int
	prevs         int
	shuffles      []bool
	repeats       []string
	events        chan player.Event
}

func newFakePlayer() *fakePlayer {
	return &fakePlayer{events: make(chan player.Event, 8)}
}

func (f *fakePlayer) Load(url string) error {
	f.loaded = append(f.loaded, url)
	return nil
}

func (f *fakePlayer) LoadPlaylist(urls []string, startIdx int) error {
	f.playlists = append(f.playlists, urls)
	f.playlistStart = append(f.playlistStart, startIdx)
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

func (f *fakePlayer) Next() error {
	f.nexts++
	return nil
}

func (f *fakePlayer) Prev() error {
	f.prevs++
	return nil
}

func (f *fakePlayer) SetShuffle(on bool) error {
	f.shuffles = append(f.shuffles, on)
	return nil
}

func (f *fakePlayer) SetRepeat(mode string) error {
	f.repeats = append(f.repeats, mode)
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

func TestNextPrevKeysCallMPV(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(
		ytmusic.Track{VideoID: "a", Title: "A"},
		ytmusic.Track{VideoID: "b", Title: "B"},
	)
	m := New(fp, &q)

	_, _ = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})

	if fp.nexts != 1 || fp.prevs != 1 {
		t.Fatalf("next=%d prev=%d, want 1/1", fp.nexts, fp.prevs)
	}
}

func TestProgressBarClickSeeks(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(ytmusic.Track{VideoID: "a", Title: "A"})
	m := New(fp, &q)
	m.width = 100
	m.height = 24
	m.duration = 200
	m.timePos = 0

	pl := m.progressLayout(100)
	if pl.barEndX <= pl.barStartX {
		t.Fatalf("invalid bar layout: start=%d end=%d", pl.barStartX, pl.barEndX)
	}
	headerH := lipgloss.Height(m.headerView())
	bodyH := m.bodyHeight()
	clickX := (pl.barStartX + pl.barEndX) / 2
	clickY := headerH + bodyH

	tm, _ := m.Update(tea.MouseClickMsg{X: clickX, Y: clickY, Button: tea.MouseLeft})
	m = tm.(Model)

	if len(fp.seeks) != 1 {
		t.Fatalf("Seek calls = %d, want 1", len(fp.seeks))
	}
	if fp.seeks[0] < 80 || fp.seeks[0] > 120 {
		t.Fatalf("Seek target = %.1f, want ~100", fp.seeks[0])
	}
}

func TestPathPropertyUpdatesQueueTrack(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(
		ytmusic.Track{VideoID: "a", Title: "A"},
		ytmusic.Track{VideoID: "b", Title: "B"},
	)
	m := New(fp, &q)

	tm, _ := m.Update(mpvEventMsg(player.Event{
		Event: "property-change",
		Name:  "path",
		Data:  []byte(`"https://www.youtube.com/watch?v=b"`),
	}))
	m = tm.(Model)

	cur, ok := m.q.Current()
	if !ok || cur.VideoID != "b" {
		t.Fatalf("Current = %+v ok=%v, want b", cur, ok)
	}
}

func TestRadioMsgPopulatesQueue(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(ytmusic.Track{VideoID: "seed", Title: "Seed"})
	m := New(fp, &q)

	tracks := []ytmusic.Track{
		{VideoID: "seed", Title: "Seed"},
		{VideoID: "sug1", Title: "Suggested 1"},
		{VideoID: "sug2", Title: "Suggested 2"},
	}
	tm, _ := m.Update(radioMsg{
		seedID:    "seed",
		seedTitle: "Seed",
		tracks:    tracks,
	})
	m = tm.(Model)

	if len(m.q.Tracks()) != 3 {
		t.Fatalf("queue len = %d, want 3", len(m.q.Tracks()))
	}
	cur, ok := m.q.Current()
	if !ok || cur.VideoID != "sug1" {
		t.Fatalf("Current after radio = %+v ok=%v, want sug1", cur, ok)
	}
}
