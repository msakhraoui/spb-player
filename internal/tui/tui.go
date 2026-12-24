package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/msakhraoui/spb-player/internal/lyrics"
	"github.com/msakhraoui/spb-player/internal/player"
	"github.com/msakhraoui/spb-player/internal/queue"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

// Player is the subset of internal/player the TUI depends on.
type Player interface {
	Load(url string) error
	TogglePause() error
	Events() <-chan player.Event
}

type mpvEventMsg player.Event

type searchMsg struct {
	query  string
	tracks []ytmusic.Track
	err    error
}

type lyricsMsg struct {
	videoID string
	lyrics  *lyrics.Lyrics
	err     error
}

type playlistsMsg struct {
	playlists []ytmusic.Playlist
	err       error
}

type playlistTracksMsg struct {
	browseID string
	title    string
	tracks   []ytmusic.Track
	err      error
}

type paneMode int

const (
	paneQueue paneMode = iota
	paneLyrics
)

type focusPane int

const (
	focusTracks focusPane = iota
	focusPlaylists
)

const paneGutter = 3 // " │ "

type paneRow struct {
	text  string
	owner int
}
type repeatMode int

const (
	repeatOff repeatMode = iota
	repeatAll
	repeatOne
)

type Model struct {
	p       Player
	q       *queue.Queue
	events  <-chan player.Event
	input   textinput.Model
	spinner spinner.Model
	repeat  repeatMode

	results     []ytmusic.Track
	selected    int
	offset      int
	lastQuery   string
	middleTitle string
	searching   bool
	searchErr   error

	playlists        []ytmusic.Playlist
	playlistSelected int
	playlistOffset   int
	playlistsLoading bool
	playlistsErr     error

	activePlaylist  string
	playlistLoading bool
	playlistErr     error

	focus focusPane

	width  int
	height int

	pane          paneMode
	queueOffset   int
	lyrics        *lyrics.Lyrics
	lyricsErr     error
	lyricsLoading bool
	lyricsOffset  int
	paused        bool
	timePos       float64
	duration      float64
}

func New(p Player, q *queue.Queue) Model {
	ti := textinput.New()
	ti.Placeholder = "search..."
	ti.SetWidth(40)

	m := Model{
		p:                p,
		q:                q,
		events:           p.Events(),
		input:            ti,
		spinner:          spinner.New(),
		width:            80,
		height:           24,
		focus:            focusTracks,
		playlistsLoading: true,
	}
	if _, ok := q.Current(); ok {
		m.lyricsLoading = true
	}
	return m
}

func waitForEvent(events <-chan player.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-events
		if !ok {
			return nil
		}
		return mpvEventMsg(ev)
	}
}

func searchCmd(query string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		tracks, err := ytmusic.Search(ctx, query)
		return searchMsg{query: query, tracks: tracks, err: err}
	}
}

func lyricsCmd(t ytmusic.Track) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		l, err := lyrics.Fetch(ctx, t.Title, t.Artist)
		return lyricsMsg{videoID: t.VideoID, lyrics: l, err: err}
	}
}

func playlistsCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		pls, err := ytmusic.ListPlaylists(ctx)
		return playlistsMsg{playlists: pls, err: err}
	}
}

func playlistTracksCmd(browseID, title string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		tracks, err := ytmusic.PlaylistTracks(ctx, browseID)
		return playlistTracksMsg{browseID: browseID, title: title, tracks: tracks, err: err}
	}
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{waitForEvent(m.events), playlistsCmd()}
	if t, ok := m.q.Current(); ok {
		cmds = append(cmds, lyricsCmd(t))
	}
	return tea.Batch(cmds...)
}

func (m Model) beginTrack(t ytmusic.Track) (Model, tea.Cmd) {
	_ = m.p.Load(t.URL())
	m.timePos = 0
	m.duration = 0
	m.lyrics = nil
	m.lyricsErr = nil
	m.lyricsLoading = true
	m.lyricsOffset = 0
	m.syncQueueOffset()
	return m, lyricsCmd(t)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		_, midW, _ := m.contentWidths()
		iw := midW - 4
		if iw < 10 {
			iw = 10
		}
		m.input.SetWidth(iw)
		m.ensureVisible(m.middleVisibleRows())
		m.syncPlaylistOffset()
		m.syncQueueOffset()
		m.syncLyricsOffset()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.searching || m.playlistLoading {
			return m, cmd
		}
		return m, nil

	case mpvEventMsg:
		ev := player.Event(msg)
		if ev.Event == "property-change" {
			m.handleProperty(ev)
			return m, waitForEvent(m.events)
		}
		if ev.Event == "end-file" && (ev.Reason == "eof" || ev.Reason == "error") {
			if t, ok := m.nextTrackOnEnd(); ok {
				next, lcmd := m.beginTrack(t)
				return next, tea.Batch(waitForEvent(m.events), lcmd)
			}
			return m, tea.Quit
		}
		return m, waitForEvent(m.events)

	case searchMsg:
		if msg.query != m.lastQuery {
			return m, nil
		}
		m.searching = false
		m.results = msg.tracks
		m.selected = 0
		m.offset = 0
		m.searchErr = msg.err
		m.playlistErr = nil
		m.middleTitle = fmt.Sprintf("Search: %s", msg.query)
		m.ensureVisible(m.middleVisibleRows())
		return m, nil

	case playlistsMsg:
		m.playlistsLoading = false
		m.playlistsErr = msg.err
		m.playlists = msg.playlists
		m.playlistSelected = 0
		m.playlistOffset = 0
		m.syncPlaylistOffset()
		return m, nil

	case playlistTracksMsg:
		if msg.browseID != m.activePlaylist {
			return m, nil
		}
		m.playlistLoading = false
		m.playlistErr = msg.err
		if msg.err != nil && len(msg.tracks) == 0 {
			return m, nil
		}
		m.results = msg.tracks
		m.selected = 0
		m.offset = 0
		m.middleTitle = "Playlist: " + msg.title
		m.q.Replace(msg.tracks...)
		m.ensureVisible(m.middleVisibleRows())
		return m, nil

	case lyricsMsg:
		cur, ok := m.q.Current()
		if !ok || cur.VideoID != msg.videoID {
			return m, nil
		}
		m.lyricsLoading = false
		m.lyrics = msg.lyrics
		m.lyricsErr = msg.err
		m.lyricsOffset = 0
		m.syncLyricsOffset()
		return m, nil

	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}

		if m.input.Focused() {
			switch msg.String() {
			case "enter":
				query := m.input.Value()
				m.input.Blur()
				if query == "" {
					m.ensureVisible(m.middleVisibleRows())
					return m, nil
				}
				m.lastQuery = query
				m.searching = true
				m.searchErr = nil
				m.playlistErr = nil
				m.results = nil
				m.selected = 0
				m.offset = 0
				m.middleTitle = fmt.Sprintf("Search: %s", query)
				return m, tea.Batch(searchCmd(query), m.spinner.Tick)

			case "esc":
				m.input.Blur()
				m.ensureVisible(m.middleVisibleRows())
				return m, nil
			}
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}

		switch msg.String() {
		case "q":
			return m, tea.Quit

		case "ctrl+j":
			m.focus = focusTracks
			m.ensureVisible(m.middleVisibleRows())
			m.syncPlaylistOffset()
			return m, nil

		case "ctrl+k":
			if m.playlistsVisible() {
				m.focus = focusPlaylists
				m.syncPlaylistOffset()
			}
			return m, nil

		case "/":
			m.focus = focusTracks
			cmd := m.input.Focus()
			m.ensureVisible(m.middleVisibleRows())
			return m, cmd

		case "tab":
			if m.pane == paneQueue {
				m.pane = paneLyrics
			} else {
				m.pane = paneQueue
			}
			m.syncQueueOffset()
			m.syncLyricsOffset()
			return m, nil

		case "p":
			_ = m.p.TogglePause()

		case "n":
			if t, ok := m.q.Next(); ok {
				next, cmd := m.beginTrack(t)
				return next, cmd
			}
			return m, nil

		case "b":
			if t, ok := m.q.Prev(); ok {
				next, cmd := m.beginTrack(t)
				return next, cmd
			}
			return m, nil

		case "r":
			switch m.repeat {
			case repeatOff:
				m.repeat = repeatAll
			case repeatAll:
				m.repeat = repeatOne
			default:
				m.repeat = repeatOff
			}
			return m, nil

		case "j", "down":
			if m.focus == focusPlaylists && m.playlistsVisible() {
				if m.playlistSelected < len(m.playlists)-1 {
					m.playlistSelected++
					m.syncPlaylistOffset()
				}
			} else if m.selected < len(m.results)-1 {
				m.selected++
				m.ensureVisible(m.middleVisibleRows())
			}
			return m, nil

		case "k", "up":
			if m.focus == focusPlaylists && m.playlistsVisible() {
				if m.playlistSelected > 0 {
					m.playlistSelected--
					m.syncPlaylistOffset()
				}
			} else if m.selected > 0 {
				m.selected--
				m.ensureVisible(m.middleVisibleRows())
			}
			return m, nil

		case "enter":
			if m.focus == focusPlaylists && m.playlistsVisible() {
				if len(m.playlists) > 0 {
					pl := m.playlists[m.playlistSelected]
					m.activePlaylist = pl.BrowseID
					m.playlistLoading = true
					m.playlistErr = nil
					m.searchErr = nil
					m.searching = false
					m.lastQuery = ""
					m.middleTitle = "Playlist: " + pl.Title
					m.focus = focusTracks
					return m, tea.Batch(playlistTracksCmd(pl.BrowseID, pl.Title), m.spinner.Tick)
				}
			} else if len(m.results) > 0 {
				m.q.Replace(m.results...)
				if t, ok := m.q.JumpTo(m.selected); ok {
					next, cmd := m.beginTrack(t)
					return next, cmd
				}
			}
			return m, nil

		case "esc":
			if m.focus == focusTracks {
				m.results = nil
				m.selected = 0
				m.offset = 0
				m.searchErr = nil
				m.playlistErr = nil
				m.lastQuery = ""
				m.middleTitle = ""
			}
			return m, nil
		}
	}
	return m, nil
}

func (m *Model) handleProperty(ev player.Event) {
	if len(ev.Data) == 0 || string(ev.Data) == "null" {
		return
	}
	switch ev.Name {
	case "pause":
		var p bool
		if json.Unmarshal(ev.Data, &p) == nil {
			m.paused = p
		}
	case "time-pos":
		var t float64
		if json.Unmarshal(ev.Data, &t) == nil {
			m.timePos = t
			m.syncLyricsOffset()
		}
	case "duration":
		var d float64
		if json.Unmarshal(ev.Data, &d) == nil {
			m.duration = d
		}
	}
}

func (m Model) View() tea.View {
	header := m.headerView()
	progress := m.progressView()
	footer := m.footerView()

	bodyH := m.screenHeight() - lipgloss.Height(header) - lipgloss.Height(progress) - lipgloss.Height(footer)
	if bodyH < 1 {
		bodyH = 1
	}
	body := m.bodyView(bodyH)

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, header, body, progress, footer))
	v.AltScreen = true
	return v
}

func (m Model) bodyView(height int) string {
	leftW, midW, rightW := m.contentWidths()
	var panes []string
	var widths []int

	if leftW > 0 {
		panes = append(panes, m.playlistsPane(height, leftW))
		widths = append(widths, leftW)
	}
	panes = append(panes, m.middlePane(height, midW))
	widths = append(widths, midW)
	if rightW > 0 {
		panes = append(panes, m.rightPane(height, rightW))
		widths = append(widths, rightW)
	}
	return joinPanes(panes, widths, height)
}

func joinPanes(panes []string, widths []int, height int) string {
	if len(panes) == 0 {
		return ""
	}
	if len(panes) == 1 {
		return panes[0]
	}
	var cols []string
	for i, p := range panes {
		lines := strings.Split(p, "\n")
		if len(lines) > height {
			lines = lines[:height]
		}
		for len(lines) < height {
			lines = append(lines, "")
		}
		w := widths[i]
		for j, l := range lines {
			l = padRight(l, w)
			if i < len(panes)-1 {
				l += " " + dimStyle.Render("│") + " "
			}
			lines[j] = l
		}
		cols = append(cols, strings.Join(lines, "\n"))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, cols...)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (m Model) contentWidths() (leftW, midW, rightW int) {
	w := m.screenWidth()
	switch {
	case w >= 100:
		leftW = clamp(w*22/100, 22, 28)
		rightW = clamp(w*30/100, 28, 44)
		midW = w - leftW - rightW - 2*paneGutter
		if midW < 24 {
			rightW = 0
			midW = w - leftW - paneGutter
		}
	case w >= 72:
		leftW = clamp(w*28/100, 20, 26)
		midW = w - leftW - paneGutter
	default:
		midW = w
	}
	return leftW, midW, rightW
}

func (m Model) playlistsVisible() bool {
	leftW, _, _ := m.contentWidths()
	return leftW > 0
}

func (m Model) headerView() string {
	w := m.screenWidth()
	var b strings.Builder
	b.WriteString(titleStyle.Render("spb"))
	b.WriteString("\n")
	if t, ok := m.q.Current(); ok {
		line := fmt.Sprintf("▶ %s — %s (%s)", t.Artist, t.Title, t.Duration)
		b.WriteString(nowPlayingStyle.Render(truncate(line, w)))
	} else {
		b.WriteString(dimStyle.Render("no track"))
	}
	return b.String()
}

func (m Model) progressView() string {
	icon := "▶"
	if m.paused {
		icon = "⏸"
	}
	posStr := formatTime(m.timePos)
	durStr := formatTime(m.duration)
	base := icon + " " + posStr + " / " + durStr
	w := m.screenWidth()

	if w <= lipgloss.Width(base)+2 {
		return truncate(base, w)
	}

	barW := w - lipgloss.Width(base) - 1
	if barW > 40 {
		barW = 40
	}
	ratio := 0.0
	if m.duration > 0 {
		ratio = m.timePos / m.duration
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
	}
	filled := int(ratio * float64(barW))
	if filled > barW {
		filled = barW
	}
	bar := progressFilledStyle.Render(strings.Repeat("█", filled)) +
		progressEmptyStyle.Render(strings.Repeat("░", barW-filled))

	rep := ""
	switch m.repeat {
	case repeatAll:
		rep = "  [repeat all]"
	case repeatOne:
		rep = "  [repeat one]"
	}
	return icon + " " + bar + " " + posStr + " / " + durStr + rep
}

func (m Model) footerView() string {
	var hint string
	switch {
	case m.input.Focused():
		hint = "enter search · esc cancel · ctrl+c quit"
	case m.focus == focusPlaylists && m.playlistsVisible():
		hint = "j/k select · enter open · ctrl+j tracks · tab pane · / search · r repeat · q quit"
	case len(m.results) > 0:
		hint = "j/k move · enter play · esc close · ctrl+k playlists · tab pane · / search · p pause · n next · b prev · r repeat · q quit"
	default:
		hint = "/ search · ctrl+k playlists · tab pane · p pause · n next · b prev · r repeat · q quit "
	}
	return dimStyle.Render(truncate(hint, m.screenWidth()))
}

func (m Model) playlistsPane(height, width int) string {
	headerText := "Playlists"
	header := accentStyle.Render(truncate(headerText, width))
	if m.focus != focusPlaylists {
		header = dimStyle.Render(truncate(headerText, width))
	}
	lines := []string{header}
	remaining := height - 1
	if remaining < 1 {
		remaining = 1
	}

	if len(m.playlists) == 0 {
		switch {
		case m.playlistsLoading:
			lines = append(lines, dimStyle.Render(truncate("loading playlists...", width)))
		case m.playlistsErr != nil:
			lines = append(lines, errorStyle.Render(truncate("playlists error: "+m.playlistsErr.Error(), width)))
		default:
			lines = append(lines, dimStyle.Render(truncate("no playlists", width)))
		}
		return renderPane(lines, height, width)
	}

	off := m.playlistOffset
	if off < 0 {
		off = 0
	}
	if off > len(m.playlists) {
		off = len(m.playlists)
	}
	end := off + remaining
	if end > len(m.playlists) {
		end = len(m.playlists)
	}
	for i := off; i < end; i++ {
		pl := m.playlists[i]
		marker := "  "
		if i == m.playlistSelected && m.focus == focusPlaylists {
			marker = "> "
		} else if pl.BrowseID == m.activePlaylist {
			marker = "♪ "
		}
		row := padRight(truncate(marker+pl.Title, width), width)
		if i == m.playlistSelected {
			if m.focus == focusPlaylists {
				row = selectedStyle.Width(width).Render(row)
			} else {
				row = unfocusedSelectedStyle.Render(row)
			}
		}
		lines = append(lines, row)
	}
	return renderPane(lines, height, width)
}

func (m Model) middlePane(height, width int) string {
	title := m.middleTitle
	if title == "" {
		title = "Tracks"
	}
	header := accentStyle.Render(truncate(title, width))
	if m.focus != focusTracks {
		header = dimStyle.Render(truncate(title, width))
	}
	lines := []string{header}

	if m.input.Focused() {
		box := inputBorderStyle.Render(m.input.View())
		lines = append(lines, strings.Split(box, "\n")...)
	}

	remaining := height - len(lines)
	if remaining < 1 {
		remaining = 1
	}

	switch {
	case m.playlistLoading:
		lines = append(lines, m.spinner.View()+" "+dimStyle.Render("loading playlist..."))
	case m.searching:
		lines = append(lines, m.spinner.View()+" "+dimStyle.Render("searching..."))
	case m.playlistErr != nil:
		lines = append(lines, errorStyle.Render(truncate("playlist error: "+m.playlistErr.Error(), width)))
	case m.searchErr != nil:
		lines = append(lines, errorStyle.Render(truncate("search error: "+m.searchErr.Error(), width)))
	case m.lastQuery != "" && len(m.results) == 0:
		lines = append(lines, dimStyle.Render(truncate(fmt.Sprintf("no results for %q", m.lastQuery), width)))
	case strings.HasPrefix(m.middleTitle, "Playlist:") && len(m.results) == 0:
		lines = append(lines, dimStyle.Render(truncate("playlist is empty", width)))
	case len(m.results) > 0:
		off := m.offset
		if off < 0 {
			off = 0
		}
		if off > len(m.results) {
			off = len(m.results)
		}
		end := off + remaining
		if end > len(m.results) {
			end = len(m.results)
		}
		playingID := ""
		if cur, ok := m.q.Current(); ok {
			playingID = cur.VideoID
		}
		for i := off; i < end; i++ {
			t := m.results[i]
			lines = append(lines, m.renderRow(t, i == m.selected, t.VideoID == playingID, width, m.focus == focusTracks))
		}
	}
	return renderPane(lines, height, width)
}

func (m Model) rightPane(height, width int) string {
	var lines []string
	switch m.pane {
	case paneLyrics:
		lines = append(lines, accentStyle.Render(truncate("Lyrics", width)))
		lines = append(lines, m.lyricsLines(height-1, width)...)
	default:
		lines = append(lines, accentStyle.Render(truncate("Queue", width)))
		lines = append(lines, m.queueLines(height-1, width)...)
	}
	return renderPane(lines, height, width)
}

func (m Model) queueRows(width int) []paneRow {
	tracks := m.q.Tracks()
	if len(tracks) == 0 {
		return []paneRow{{text: dimStyle.Render(padRight(truncate("queue empty", width), width)), owner: -1}}
	}
	pos := m.q.Pos()
	var rows []paneRow
	const markerW = 2
	innerW := width - markerW
	if innerW < 4 {
		innerW = 4
	}
	for i, t := range tracks {
		text := t.Title
		if t.Artist != "" {
			text += " — " + t.Artist
		}
		wrapped := wrapText(text, innerW)
		for j, line := range wrapped {
			marker := "  "
			if i == pos && j == 0 {
				marker = "♪ "
			}
			rowText := padRight(truncate(marker+line, width), width)
			if i == pos {
				rowText = selectedStyle.Width(width).Render(rowText)
			}
			rows = append(rows, paneRow{text: rowText, owner: i})
		}
	}
	return rows
}

func (m Model) queueLines(maxH, width int) []string {
	if maxH < 1 {
		maxH = 1
	}
	rows := m.queueRows(width)
	off := m.queueOffset
	if off < 0 {
		off = 0
	}
	if off > len(rows) {
		off = len(rows)
	}
	end := off + maxH
	if end > len(rows) {
		end = len(rows)
	}
	var out []string
	for i := off; i < end; i++ {
		out = append(out, rows[i].text)
	}
	return out
}

func (m Model) lyricsRows(width int) []paneRow {
	if m.lyricsLoading {
		return []paneRow{{text: dimStyle.Render(padRight(truncate("loading lyrics...", width), width)), owner: -1}}
	}
	if m.lyricsErr != nil {
		return []paneRow{{text: errorStyle.Render(padRight(truncate("lyrics error: "+m.lyricsErr.Error(), width), width)), owner: -1}}
	}
	if m.lyrics == nil || (len(m.lyrics.Synced) == 0 && strings.TrimSpace(m.lyrics.Plain) == "") {
		return []paneRow{{text: dimStyle.Render(padRight(truncate("no lyrics", width), width)), owner: -1}}
	}

	var rows []paneRow
	if len(m.lyrics.Synced) > 0 {
		active := m.activeLyricIndex()
		for i, l := range m.lyrics.Synced {
			wrapped := wrapText(l.Text, width)
			for _, line := range wrapped {
				padded := padRight(line, width)
				styled := lyricsStyle.Render(padded)
				if i == active {
					styled = lyricsActiveStyle.Render(padded)
				}
				rows = append(rows, paneRow{text: styled, owner: i})
			}
		}
		return rows
	}

	plainLines := strings.Split(strings.TrimSpace(m.lyrics.Plain), "\n")
	for _, pl := range plainLines {
		wrapped := wrapText(pl, width)
		for _, line := range wrapped {
			rows = append(rows, paneRow{
				text:  lyricsStyle.Render(padRight(line, width)),
				owner: -1,
			})
		}
	}
	return rows
}

func (m Model) lyricsLines(maxH, width int) []string {
	if maxH < 1 {
		maxH = 1
	}
	rows := m.lyricsRows(width)
	off := m.lyricsOffset
	if off < 0 {
		off = 0
	}
	if off > len(rows) {
		off = len(rows)
	}
	end := off + maxH
	if end > len(rows) {
		end = len(rows)
	}
	var out []string
	for i := off; i < end; i++ {
		out = append(out, rows[i].text)
	}
	return out
}

func (m Model) renderRow(t ytmusic.Track, selected, playing bool, width int, focused bool) string {
	marker := "  "
	if playing {
		marker = "♪ "
	}

	const durW = 6
	const gap = 1

	dur := t.Duration
	if dur == "" {
		dur = "-"
	}
	dur = padLeft(truncate(dur, durW), durW)

	markerW := lipgloss.Width(marker)
	avail := width - markerW - durW - gap
	if avail < 1 {
		avail = 1
	}

	var main string
	if avail >= 18 {
		cols := avail - 1
		if cols < 2 {
			cols = 2
		}
		titleW := cols * 55 / 100
		if titleW < 1 {
			titleW = 1
		}
		artistW := cols - titleW
		if artistW < 1 {
			artistW = 1
			titleW = cols - 1
			if titleW < 1 {
				titleW = 1
			}
		}
		main = padRight(truncate(t.Title, titleW), titleW) +
			" " +
			padRight(truncate(t.Artist, artistW), artistW)
	} else {
		main = padRight(truncate(t.Title+" — "+t.Artist, avail), avail)
	}

	row := marker + main + strings.Repeat(" ", gap) + dur
	row = padRight(truncate(row, width), width)

	if selected {
		if focused {
			return selectedStyle.Width(width).Render(row)
		}
		return unfocusedSelectedStyle.Render(row)
	}
	return row
}

func (m Model) activeLyricIndex() int {
	if m.lyrics == nil || len(m.lyrics.Synced) == 0 {
		return -1
	}
	idx := -1
	for i, l := range m.lyrics.Synced {
		if l.Time.Seconds() <= m.timePos+0.001 {
			idx = i
		} else {
			break
		}
	}
	return idx
}

func (m *Model) ensureVisible(visible int) {
	if visible < 1 {
		visible = 1
	}
	if m.selected < m.offset {
		m.offset = m.selected
	}
	if m.selected >= m.offset+visible {
		m.offset = m.selected - visible + 1
	}
	maxOffset := len(m.results) - visible
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.offset > maxOffset {
		m.offset = maxOffset
	}
	if m.offset < 0 {
		m.offset = 0
	}
}

func (m *Model) syncPlaylistOffset() {
	visible := m.bodyHeight() - 1
	if visible < 1 {
		visible = 1
	}
	if m.playlistSelected < m.playlistOffset {
		m.playlistOffset = m.playlistSelected
	}
	if m.playlistSelected >= m.playlistOffset+visible {
		m.playlistOffset = m.playlistSelected - visible + 1
	}
	maxOff := len(m.playlists) - visible
	if maxOff < 0 {
		maxOff = 0
	}
	if m.playlistOffset > maxOff {
		m.playlistOffset = maxOff
	}
	if m.playlistOffset < 0 {
		m.playlistOffset = 0
	}
}

func (m *Model) syncQueueOffset() {
	_, _, rightW := m.contentWidths()
	if rightW <= 0 {
		return
	}
	visible := m.bodyHeight() - 1
	if visible < 1 {
		visible = 1
	}
	rows := m.queueRows(rightW)
	pos := m.q.Pos()
	first, last := -1, -1
	for i, r := range rows {
		if r.owner == pos {
			if first == -1 {
				first = i
			}
			last = i
		}
	}
	if first == -1 {
		m.queueOffset = 0
		return
	}
	if first < m.queueOffset {
		m.queueOffset = first
	}
	if last >= m.queueOffset+visible {
		m.queueOffset = last - visible + 1
	}
	maxOff := len(rows) - visible
	if maxOff < 0 {
		maxOff = 0
	}
	if m.queueOffset > maxOff {
		m.queueOffset = maxOff
	}
	if m.queueOffset < 0 {
		m.queueOffset = 0
	}
}

func (m *Model) syncLyricsOffset() {
	_, _, rightW := m.contentWidths()
	if rightW <= 0 {
		return
	}
	visible := m.bodyHeight() - 1
	if visible < 1 {
		visible = 1
	}
	active := m.activeLyricIndex()
	if active < 0 || m.lyrics == nil || len(m.lyrics.Synced) == 0 {
		m.lyricsOffset = 0
		return
	}
	rows := m.lyricsRows(rightW)
	first, last := -1, -1
	for i, r := range rows {
		if r.owner == active {
			if first == -1 {
				first = i
			}
			last = i
		}
	}
	if first == -1 {
		return
	}
	if first < m.lyricsOffset {
		m.lyricsOffset = first
	}
	if last >= m.lyricsOffset+visible {
		m.lyricsOffset = last - visible + 1
	}
	maxOff := len(rows) - visible
	if maxOff < 0 {
		maxOff = 0
	}
	if m.lyricsOffset > maxOff {
		m.lyricsOffset = maxOff
	}
	if m.lyricsOffset < 0 {
		m.lyricsOffset = 0
	}
}

func (m Model) bodyHeight() int {
	h := m.screenHeight() - lipgloss.Height(m.headerView()) - lipgloss.Height(m.progressView()) - lipgloss.Height(m.footerView())
	if h < 1 {
		h = 1
	}
	return h
}

func (m Model) middleVisibleRows() int {
	h := m.bodyHeight() - 1 // pane header
	if m.input.Focused() {
		h -= lipgloss.Height(inputBorderStyle.Render(m.input.View()))
	}
	if m.searching || m.playlistLoading || m.searchErr != nil || m.playlistErr != nil || (m.lastQuery != "" && len(m.results) == 0) {
		h--
	}
	if h < 1 {
		h = 1
	}
	return h
}

func (m Model) screenWidth() int {
	if m.width > 0 {
		return m.width
	}
	return 80
}

func (m Model) screenHeight() int {
	if m.height > 0 {
		return m.height
	}
	return 24
}

func formatTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	s := int(sec)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func renderPane(lines []string, height, width int) string {
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	for i, l := range lines {
		lines[i] = padRight(l, width)
	}
	return strings.Join(lines, "\n")
}

func wrapText(s string, width int) []string {
	if width <= 0 {
		return []string{""}
	}
	if strings.TrimSpace(s) == "" {
		return []string{""}
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	cur := ""
	curW := 0
	for _, word := range words {
		ww := lipgloss.Width(word)
		if cur == "" {
			for ww > width {
				head, tail := splitWidth(word, width)
				lines = append(lines, head)
				word = tail
				ww = lipgloss.Width(word)
			}
			cur = word
			curW = ww
			continue
		}
		if curW+1+ww <= width {
			cur += " " + word
			curW += 1 + ww
		} else {
			lines = append(lines, cur)
			for ww > width {
				head, tail := splitWidth(word, width)
				lines = append(lines, head)
				word = tail
				ww = lipgloss.Width(word)
			}
			cur = word
			curW = ww
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func splitWidth(s string, width int) (string, string) {
	if width <= 0 {
		return "", s
	}
	used := 0
	for i, r := range s {
		rw := lipgloss.Width(string(r))
		if used+rw > width {
			return s[:i], s[i:]
		}
		used += rw
	}
	return s, ""
}

func truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}

	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if used+rw > width-1 {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	return b.String() + "…"
}

func padRight(s string, width int) string {
	if gap := width - lipgloss.Width(s); gap > 0 {
		return s + strings.Repeat(" ", gap)
	}
	return s
}

func padLeft(s string, width int) string {
	if gap := width - lipgloss.Width(s); gap > 0 {
		return strings.Repeat(" ", gap) + s
	}
	return s
}

func (m Model) nextTrackOnEnd() (ytmusic.Track, bool) {
	switch m.repeat {
	case repeatOne:
		return m.q.Current()
	case repeatAll:
		if t, ok := m.q.Next(); ok {
			return t, true
		}
		return m.q.JumpTo(0)
	default:
		return m.q.Next()
	}
}
