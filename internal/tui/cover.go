package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/msakhraoui/spb-player/internal/cover"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

type coverMsg struct {
	videoID    string
	cols, rows int
	lines      []string
	err        error
}

func coverCmd(videoID, thumbURL string, cols, rows int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		img, err := cover.Fetch(ctx, videoID, thumbURL)
		if err != nil {
			return coverMsg{videoID: videoID, cols: cols, rows: rows, err: err}
		}
		lines := cover.Render(img, cols, rows)
		return coverMsg{videoID: videoID, cols: cols, rows: rows, lines: lines}
	}
}

func coverDims(leftW int) (cols, rows int) {
	if leftW < 8 {
		return 0, 0
	}
	cols = leftW - 2
	if cols > 28 {
		cols = 28
	}
	if cols < 6 {
		cols = 6
	}
	rows = cols / 2
	if rows > 10 {
		rows = 10
	}
	return cols, rows
}

func (m Model) coverTargetTrack() (ytmusic.Track, bool) {
	if cur, ok := m.q.Current(); ok && cur.VideoID != "" {
		return cur, true
	}
	if pt, ok := m.pointedTrack(); ok && pt.VideoID != "" {
		return pt, true
	}
	return ytmusic.Track{}, false
}

func (m *Model) requestCover(t ytmusic.Track) tea.Cmd {
	if t.VideoID == "" {
		return nil
	}
	leftW, _, _ := m.contentWidths()
	cols, rows := coverDims(leftW)
	if cols <= 0 || rows <= 0 {
		return nil
	}
	if m.coverVideoID == t.VideoID && m.coverCols == cols && m.coverRows == rows && (len(m.coverLines) > 0 || m.coverErr) {
		return nil
	}
	m.coverVideoID = t.VideoID
	m.coverCols = cols
	m.coverRows = rows
	m.coverLines = nil
	m.coverErr = false
	return coverCmd(t.VideoID, t.ThumbURL, cols, rows)
}

func (m *Model) syncCover() tea.Cmd {
	t, ok := m.coverTargetTrack()
	if !ok {
		return nil
	}
	return m.requestCover(t)
}
