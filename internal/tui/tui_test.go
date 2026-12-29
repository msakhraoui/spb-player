package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/msakhraoui/spb-player/internal/player"
	"github.com/msakhraoui/spb-player/internal/queue"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

type fakePlayer struct {
	loaded    []string
	playlists [][]string
	startIdx  []int
	pauses    int
	seeks     []float64
	nextCalls int
	prevCalls int
	shuffles  []bool
	repeats   []string
	events    chan player.Event
}

func newFakePlayer() *fakePlayer {
	return &fakePlayer{events: make(chan player.Event, 8)}
}

func (f *fakePlayer) Load(url string) error {
	f.loaded = append(f.loaded, url)
	return nil
}

func (f *fakePlayer) LoadPlaylist(urls []string, startIdx int) error {
	cp := make([]string, len(urls))
	copy(cp, urls)
	f.playlists = append(f.playlists, cp)
	f.startIdx = append(f.startIdx, startIdx)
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
	f.nextCalls++
	return nil
}

func (f *fakePlayer) Prev() error {
	f.prevCalls++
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

func runCmd(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, c := range v {
			runCmd(c)
		}
	case []tea.Cmd:
		for _, c := range v {
			runCmd(c)
		}
	}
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

func TestPlaylistPosEventUpdatesTrackAndSelection(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(
		ytmusic.Track{VideoID: "a", Title: "A"},
		ytmusic.Track{VideoID: "b", Title: "B"},
	)
	m := New(fp, &q)
	m.results = q.Tracks()
	m.selected = 0
	m.currentVideoID = "a"

	ev := player.Event{
		Event: "property-change",
		Name:  "playlist-pos",
		Data:  []byte(`1`),
	}
	tm, _ := m.Update(mpvEventMsg(ev))
	nm := tm.(Model)

	cur, ok := q.Current()
	if !ok || cur.VideoID != "b" {
		t.Fatalf("Current = %+v ok=%v, want b", cur, ok)
	}
	if nm.selected != 1 {
		t.Fatalf("selected = %d, want 1", nm.selected)
	}
	if nm.currentVideoID != "b" {
		t.Fatalf("currentVideoID = %q, want b", nm.currentVideoID)
	}
}

func TestPathEventUpdatesTrackByVideoID(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(
		ytmusic.Track{VideoID: "a", Title: "A"},
		ytmusic.Track{VideoID: "b", Title: "B"},
	)
	m := New(fp, &q)
	m.results = q.Tracks()
	m.selected = 0
	m.currentVideoID = "a"

	ev := player.Event{
		Event: "property-change",
		Name:  "path",
		Data:  []byte(`"https://www.youtube.com/watch?v=b"`),
	}
	tm, _ := m.Update(mpvEventMsg(ev))
	nm := tm.(Model)

	if nm.currentVideoID != "b" {
		t.Fatalf("currentVideoID = %q, want b", nm.currentVideoID)
	}
	if nm.selected != 1 {
		t.Fatalf("selected = %d, want 1", nm.selected)
	}
	if pos := q.Pos(); pos != 1 {
		t.Fatalf("q.Pos() = %d, want 1", pos)
	}
}

func TestMediaTitleDoesNotOverrideTrack(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(
		ytmusic.Track{VideoID: "a", Title: "Alpha"},
		ytmusic.Track{VideoID: "b", Title: "Beta"},
	)
	m := New(fp, &q)
	m.results = q.Tracks()
	m.selected = 0
	m.currentVideoID = "a"

	ev := player.Event{
		Event: "property-change",
		Name:  "media-title",
		Data:  []byte(`"Beta"`),
	}
	tm, _ := m.Update(mpvEventMsg(ev))
	nm := tm.(Model)

	if nm.currentVideoID != "a" || nm.selected != 0 {
		t.Fatalf("media-title should not move selection; got current=%q selected=%d", nm.currentVideoID, nm.selected)
	}
}

func TestNKeyCallsNextAndBKeyCallsPrev(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(ytmusic.Track{VideoID: "a", Title: "A"})
	m := New(fp, &q)

	tm, _ := m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = tm.(Model)
	tm, _ = m.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
	_ = tm.(Model)

	if fp.nextCalls != 1 {
		t.Fatalf("Next calls = %d, want 1", fp.nextCalls)
	}
	if fp.prevCalls != 1 {
		t.Fatalf("Prev calls = %d, want 1", fp.prevCalls)
	}
}

func TestShuffleAndRepeatKeys(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(ytmusic.Track{VideoID: "a", Title: "A"})
	m := New(fp, &q)

	// toggle shuffle on then off
	tm, _ := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	m = tm.(Model)
	tm, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	m = tm.(Model)

	if len(fp.shuffles) != 2 || !fp.shuffles[0] || fp.shuffles[1] {
		t.Fatalf("shuffle calls = %v, want [true false]", fp.shuffles)
	}

	// cycle repeat: off -> all -> one -> off
	tm, _ = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = tm.(Model)
	tm, _ = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = tm.(Model)
	tm, _ = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = tm.(Model)

	if len(fp.repeats) != 3 || fp.repeats[0] != "all" || fp.repeats[1] != "one" || fp.repeats[2] != "off" {
		t.Fatalf("repeat calls = %v, want [all one off]", fp.repeats)
	}
}

func TestLoopPropertiesSyncRepeatMode(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(ytmusic.Track{VideoID: "a", Title: "A"})
	m := New(fp, &q)

	// loop-file=inf -> repeatOne
	tm, _ := m.Update(mpvEventMsg(player.Event{
		Event: "property-change",
		Name:  "loop-file",
		Data:  []byte(`"inf"`),
	}))
	m = tm.(Model)
	if m.repeat != repeatOne {
		t.Fatalf("repeat = %v, want repeatOne", m.repeat)
	}

	// loop-playlist=inf + loop-file=no -> repeatAll
	tm, _ = m.Update(mpvEventMsg(player.Event{
		Event: "property-change",
		Name:  "loop-file",
		Data:  []byte(`"no"`),
	}))
	m = tm.(Model)
	tm, _ = m.Update(mpvEventMsg(player.Event{
		Event: "property-change",
		Name:  "loop-playlist",
		Data:  []byte(`"inf"`),
	}))
	m = tm.(Model)
	if m.repeat != repeatAll {
		t.Fatalf("repeat = %v, want repeatAll", m.repeat)
	}

	// loop-playlist=no -> repeatOff
	tm, _ = m.Update(mpvEventMsg(player.Event{
		Event: "property-change",
		Name:  "loop-playlist",
		Data:  []byte(`"no"`),
	}))
	m = tm.(Model)
	if m.repeat != repeatOff {
		t.Fatalf("repeat = %v, want repeatOff", m.repeat)
	}
}

func TestEnterStartsQueueAndLoadsPlaylist(t *testing.T) {
	fp := newFakePlayer()
	var q queue.Queue
	q.Add(
		ytmusic.Track{VideoID: "a", Title: "A"},
		ytmusic.Track{VideoID: "b", Title: "B"},
	)
	m := New(fp, &q)
	m.results = q.Tracks()
	m.selected = 1

	tm, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	nm := tm.(Model)

	if nm.currentVideoID != "b" {
		t.Fatalf("currentVideoID = %q, want b", nm.currentVideoID)
	}
	if pos := q.Pos(); pos != 1 {
		t.Fatalf("q.Pos() = %d, want 1", pos)
	}

	runCmd(cmd)

	if len(fp.playlists) == 0 {
		t.Fatalf("LoadPlaylist was not called")
	}
	if fp.startIdx[len(fp.startIdx)-1] != 1 {
		t.Fatalf("LoadPlaylist startIdx = %d, want 1", fp.startIdx[len(fp.startIdx)-1])
	}
}
