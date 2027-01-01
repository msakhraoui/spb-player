package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/msakhraoui/spb-player/internal/lyrics"
	"github.com/msakhraoui/spb-player/internal/player"
	"github.com/msakhraoui/spb-player/internal/queue"
	"github.com/msakhraoui/spb-player/internal/state"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

type Player interface {
	Load(url string) error
	LoadPlaylist(urls []string, startIdx int) error
	TogglePause() error
	Seek(seconds float64) error
	Next() error
	Prev() error
	SetShuffle(on bool) error
	SetRepeat(mode string) error
	Events() <-chan player.Event
}

type mpvEventMsg player.Event

type bootstrapMsg struct{}

type retryMsg struct {
	idx int
}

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

type playlistCreatedMsg struct {
	title      string
	playlistID string
	err        error
	addedTrack *ytmusic.Track
}

type playlistDeletedMsg struct {
	browseID string
	title    string
	err      error
}

type trackAddedMsg struct {
	playlistTitle string
	videoID       string
	err           error
}

type playlistSyncedMsg struct {
	idx   int
	track ytmusic.Track
	err   error
}

type radioMsg struct {
	seedID    string
	seedTitle string
	tracks    []ytmusic.Track
	err       error
}

const (
	pageHome = iota
	pageMain
)

type navState struct {
	page           int
	activePlaylist string
	activeTitle    string
	middleTitle    string
	lastQuery      string
	focus          focusPane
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

type repeatMode int

const (
	repeatOff repeatMode = iota
	repeatAll
	repeatOne
)

func (r repeatMode) String() string {
	switch r {
	case repeatAll:
		return "all"
	case repeatOne:
		return "one"
	default:
		return "off"
	}
}

type popupMode int

const (
	popupNone popupMode = iota
	popupAddToPlaylist
	popupCreatePlaylist
	popupConfirmDelete
)

const paneGutter = 3 // " │ "

type paneRow struct {
	text  string
	owner int
}

type Model struct {
	p       Player
	q       *queue.Queue
	events  <-chan player.Event
	input   textinput.Model
	spinner spinner.Model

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

	activePlaylist      string
	activePlaylistTitle string
	playlistLoading     bool
	playlistErr         error
	pendingTrackID      string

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
	repeat        repeatMode
	shuffle       bool
	loopFile      bool
	loopPlaylist  bool

	currentVideoID string
	switching      bool
	retryCount     int
	loadErr        string

	radioLoading bool

	page      int
	homePhase int
	navStack  []navState
	navPos    int

	coverLines   []string
	coverVideoID string
	coverCols    int
	coverRows    int
	coverErr     bool

	popup         popupMode
	popupSelected int
	popupInput    textinput.Model
	popupTrack    ytmusic.Track
	popupPlaylist ytmusic.Playlist
	popupLoading  bool
	popupErr      string
	status        string
}

func New(p Player, q *queue.Queue) Model {
	ti := textinput.New()
	ti.Placeholder = "search youtube music..."
	ti.SetWidth(32)

	pi := textinput.New()
	pi.Placeholder = "new playlist name..."
	pi.SetWidth(32)
	pi.CharLimit = 120

	m := Model{
		p:                p,
		q:                q,
		events:           p.Events(),
		input:            ti,
		popupInput:       pi,
		spinner:          spinner.New(),
		width:            80,
		height:           24,
		focus:            focusTracks,
		playlistsLoading: true,
		page:             pageMain,
		navStack:         []navState{{page: pageMain}},
		navPos:           0,
	}
	if t, ok := q.Current(); ok {
		m.lyricsLoading = true
		m.switching = true
		m.currentVideoID = t.VideoID
		m.results = q.Tracks()
		m.middleTitle = "Tracks"
	} else {
		if st := state.Load(); st.PlaylistID != "" {
			m.activePlaylist = st.PlaylistID
			m.activePlaylistTitle = st.PlaylistTitle
			m.middleTitle = "Playlist: " + st.PlaylistTitle
			m.playlistLoading = true
			m.pendingTrackID = st.TrackVideoID
		}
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
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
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

func createPlaylistCmd(title string, track *ytmusic.Track) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var ids []string
		if track != nil && track.VideoID != "" {
			ids = []string{track.VideoID}
		}
		id, err := ytmusic.CreatePlaylist(ctx, title, ids)
		return playlistCreatedMsg{title: title, playlistID: id, err: err, addedTrack: track}
	}
}

func deletePlaylistCmd(browseID, title string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := ytmusic.DeletePlaylist(ctx, browseID)
		return playlistDeletedMsg{browseID: browseID, title: title, err: err}
	}
}

func addToPlaylistCmd(playlistID, playlistTitle, videoID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := ytmusic.AddToPlaylist(ctx, playlistID, []string{videoID})
		return trackAddedMsg{playlistTitle: playlistTitle, videoID: videoID, err: err}
	}
}

func playlistURLs(tracks []ytmusic.Track) []string {
	urls := make([]string, 0, len(tracks))
	for _, t := range tracks {
		if t.VideoID != "" {
			urls = append(urls, t.URL())
		}
	}
	return urls
}

func loadPlaylistCmd(p Player, tracks []ytmusic.Track, start int) tea.Cmd {
	return func() tea.Msg {
		urls := playlistURLs(tracks)
		if len(urls) == 0 {
			return playlistSyncedMsg{idx: start}
		}
		if err := p.LoadPlaylist(urls, start); err != nil {
			return playlistSyncedMsg{idx: start, err: err}
		}
		var tr ytmusic.Track
		if start >= 0 && start < len(tracks) {
			tr = tracks[start]
		}
		return playlistSyncedMsg{idx: start, track: tr}
	}
}

func songRadioCmd(seed ytmusic.Track, seedTitle string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		tracks, err := ytmusic.SongRadio(ctx, seed.VideoID)
		return radioMsg{seedID: seed.VideoID, seedTitle: seedTitle, tracks: tracks, err: err}
	}
}

func (m Model) currentNavState() navState {
	return navState{
		page:           m.page,
		activePlaylist: m.activePlaylist,
		activeTitle:    m.activePlaylistTitle,
		middleTitle:    m.middleTitle,
		lastQuery:      m.lastQuery,
		focus:          m.focus,
	}
}

func (m *Model) pushNavState(st navState) {
	if m.navPos >= 0 && m.navPos < len(m.navStack) && m.navStack[m.navPos] == st {
		return
	}
	if m.navPos+1 < len(m.navStack) {
		m.navStack = m.navStack[:m.navPos+1]
	}
	m.navStack = append(m.navStack, st)
	m.navPos = len(m.navStack) - 1
}

func (m Model) goBack() (Model, tea.Cmd) {
	if m.navPos <= 0 {
		return m, nil
	}
	m.navPos--
	st := m.navStack[m.navPos]
	return m.applyNavState(st)
}

func (m Model) goForward() (Model, tea.Cmd) {
	if m.navPos+1 >= len(m.navStack) {
		if m.page == pageHome {
			m.pushNavState(navState{page: pageMain, focus: focusTracks})
			m.page = pageMain
			return m, m.syncCover()
		}
		return m, nil
	}
	m.navPos++
	st := m.navStack[m.navPos]
	return m.applyNavState(st)
}

func (m Model) applyNavState(st navState) (Model, tea.Cmd) {
	m.page = st.page
	m.activePlaylist = st.activePlaylist
	m.activePlaylistTitle = st.activeTitle
	m.middleTitle = st.middleTitle
	m.lastQuery = st.lastQuery
	m.focus = st.focus
	m.searching = false
	if m.page == pageHome {
		return m, tea.Batch(m.syncCover(), homeTick())
	}
	return m, m.syncCover()
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		waitForEvent(m.events),
		playlistsCmd(),
		func() tea.Msg { return bootstrapMsg{} },
	}
	if t, ok := m.q.Current(); ok {
		cmds = append(cmds, loadPlaylistCmd(m.p, m.q.Tracks(), m.q.Pos()), lyricsCmd(t))
	} else if m.activePlaylist != "" {
		cmds = append(cmds, playlistTracksCmd(m.activePlaylist, m.activePlaylistTitle), m.spinner.Tick)
	}
	return tea.Batch(cmds...)
}

func (m Model) startQueueAndPlay(t ytmusic.Track, lyrics bool) (Model, tea.Cmd) {
	m.timePos = 0
	m.duration = 0
	m.lyrics = nil
	m.lyricsErr = nil
	m.lyricsLoading = true
	m.lyricsOffset = 0
	m.switching = true
	m.loadErr = ""
	m.currentVideoID = t.VideoID
	m.retryCount = 0

	for ri, rt := range m.results {
		if rt.VideoID == t.VideoID {
			m.selected = ri
			m.ensureVisible(m.middleVisibleRows())
			break
		}
	}

	if m.activePlaylist != "" {
		_ = state.Save(state.State{
			PlaylistID:    m.activePlaylist,
			PlaylistTitle: m.activePlaylistTitle,
			TrackVideoID:  t.VideoID,
		})
	}
	m.syncQueueOffset()

	cmds := []tea.Cmd{loadPlaylistCmd(m.p, m.q.Tracks(), m.q.Pos())}
	if lyrics {
		cmds = append(cmds, lyricsCmd(t))
	}
	if c := m.requestCover(t); c != nil {
		cmds = append(cmds, c)
	}
	return m, tea.Batch(cmds...)
}

func (m Model) openPlaylist(idx int) (Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.playlists) {
		return m, nil
	}
	pl := m.playlists[idx]
	m.playlistSelected = idx
	m.activePlaylist = pl.BrowseID
	m.activePlaylistTitle = pl.Title
	m.playlistLoading = true
	m.playlistErr = nil
	m.searchErr = nil
	m.searching = false
	m.lastQuery = ""
	m.middleTitle = "Playlist: " + pl.Title
	m.focus = focusTracks
	m.page = pageMain
	m.pushNavState(m.currentNavState())
	return m, tea.Batch(playlistTracksCmd(pl.BrowseID, pl.Title), m.spinner.Tick)
}

func (m Model) pointedTrack() (ytmusic.Track, bool) {
	if len(m.results) > 0 && m.selected >= 0 && m.selected < len(m.results) {
		return m.results[m.selected], true
	}
	return m.q.Current()
}

func (m Model) goToSongRadio() (Model, tea.Cmd) {
	if m.radioLoading {
		return m, nil
	}
	var seed ytmusic.Track
	var ok bool

	if cur, cok := m.q.Current(); cok && cur.VideoID != "" && m.duration > 0 {
		seed, ok = cur, true
	}
	if !ok {
		if pt, pok := m.pointedTrack(); pok && pt.VideoID != "" {
			seed, ok = pt, true
		}
	}
	if !ok {
		m.status = "no track selected for song radio"
		return m, nil
	}

	m.radioLoading = true
	m.status = "Loading song radio..."
	title := strings.TrimSpace(seed.Artist + " — " + seed.Title)
	if title == "—" || title == "" {
		title = seed.Title
	}
	return m, songRadioCmd(seed, title)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case bootstrapMsg:
		return m, m.syncCover()

	case homeTickMsg:
		if m.page == pageHome {
			m.homePhase++
			return m, homeTick()
		}
		return m, nil

	case coverMsg:
		if msg.videoID != m.coverVideoID || msg.cols != m.coverCols || msg.rows != m.coverRows {
			return m, nil
		}
		if msg.err != nil {
			m.coverErr = true
			m.coverLines = nil
		} else {
			m.coverErr = false
			m.coverLines = msg.lines
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		_, midW, _ := m.contentWidths()
		iw := midW - 4
		if iw > 36 {
			iw = 36
		}
		if iw < 10 {
			iw = 10
		}
		m.input.SetWidth(iw)
		if m.popupInput.Width() > 36 {
			m.popupInput.SetWidth(36)
		} else if m.popupInput.Width() < 10 {
			m.popupInput.SetWidth(10)
		}
		m.ensureVisible(m.middleVisibleRows())
		m.syncPlaylistOffset()
		m.syncQueueOffset()
		m.syncLyricsOffset()
		return m, m.syncCover()

	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft && msg.Button != tea.MouseRight {
			return m, nil
		}
		if m.popup != popupNone {
			m.popup = popupNone
			m.popupLoading = false
			m.popupErr = ""
			return m, nil
		}
		if msg.Button == tea.MouseLeft {
			return m.handleMouseClick(msg.X, msg.Y)
		}
		if msg.Button == tea.MouseRight {
			return m.handleMouseRightClick(msg.X, msg.Y)
		}
		return m, nil

	case tea.MouseWheelMsg:
		return m.handleMouseWheel(msg.X, msg.Y, msg.Button), nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.searching || m.playlistLoading || m.popupLoading || m.radioLoading {
			return m, cmd
		}
		return m, nil

	case playlistSyncedMsg:
		if msg.err != nil {
			m.loadErr = "playlist sync error: " + msg.err.Error()
		}
		return m, nil

	case radioMsg:
		m.radioLoading = false
		if msg.err != nil {
			m.status = "radio error: " + msg.err.Error()
			return m, nil
		}
		if len(msg.tracks) == 0 {
			m.status = "no radio tracks found"
			return m, nil
		}
		startIdx := 0
		if len(msg.tracks) > 1 && msg.tracks[0].VideoID == msg.seedID {
			startIdx = 1
		}
		m.q.Replace(msg.tracks...)
		m.q.JumpTo(startIdx)
		m.results = msg.tracks
		m.selected = startIdx
		m.offset = 0
		m.middleTitle = "Radio: " + msg.seedTitle
		m.activePlaylist = ""
		m.activePlaylistTitle = "Radio: " + msg.seedTitle
		m.ensureVisible(m.middleVisibleRows())
		m.status = "Loaded song radio"
		tr := msg.tracks[startIdx]
		return m.startQueueAndPlay(tr, true)

	case mpvEventMsg:
		ev := player.Event(msg)
		if ev.Event == "property-change" {
			lyrCmd := m.handleProperty(ev)
			if lyrCmd != nil {
				return m, tea.Batch(waitForEvent(m.events), lyrCmd)
			}
			return m, waitForEvent(m.events)
		}
		if ev.Event == "file-loaded" {
			m.retryCount = 0
			m.loadErr = ""
			return m, waitForEvent(m.events)
		}
		if ev.Event == "end-file" {
			switch ev.Reason {
			case "eof":
				return m, waitForEvent(m.events)
			case "error":
				if m.retryCount < 1 && m.q.Pos() >= 0 {
					m.retryCount++
					idx := m.q.Pos()
					return m, tea.Batch(waitForEvent(m.events), tea.Tick(600*time.Millisecond, func(time.Time) tea.Msg {
						return retryMsg{idx: idx}
					}))
				}
				m.loadErr = "failed to play track"
				return m, waitForEvent(m.events)
			default:
				return m, waitForEvent(m.events)
			}
		}
		return m, waitForEvent(m.events)

	case retryMsg:
		if msg.idx >= 0 && msg.idx < len(m.q.Tracks()) {
			_ = m.p.LoadPlaylist(playlistURLs(m.q.Tracks()), msg.idx)
		}
		return m, nil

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
		return m, m.syncCover()

	case playlistsMsg:
		m.playlistsLoading = false
		m.playlistsErr = msg.err
		m.playlists = msg.playlists
		m.playlistSelected = 0
		m.playlistOffset = 0
		for i, pl := range m.playlists {
			if pl.BrowseID == m.activePlaylist {
				m.playlistSelected = i
				break
			}
		}
		m.syncPlaylistOffset()
		return m, nil

	case playlistTracksMsg:
		if msg.browseID != m.activePlaylist {
			return m, nil
		}
		if m.searching || m.lastQuery != "" {
			return m, nil
		}
		m.playlistLoading = false
		m.playlistErr = msg.err
		if msg.err != nil && len(msg.tracks) == 0 {
			return m, nil
		}
		m.results = msg.tracks
		m.selected = 0
		if m.pendingTrackID != "" {
			for i, t := range m.results {
				if t.VideoID == m.pendingTrackID {
					m.selected = i
					break
				}
			}
			m.pendingTrackID = ""
		}
		m.offset = 0
		m.middleTitle = "Playlist: " + msg.title
		m.activePlaylistTitle = msg.title
		m.ensureVisible(m.middleVisibleRows())
		return m, m.syncCover()

	case playlistCreatedMsg:
		m.popupLoading = false
		if msg.err != nil {
			m.popupErr = msg.err.Error()
			return m, nil
		}
		m.popup = popupNone
		m.popupErr = ""
		if msg.addedTrack != nil {
			m.status = fmt.Sprintf("Created %q and added track", msg.title)
		} else {
			m.status = fmt.Sprintf("Created playlist %q", msg.title)
		}
		return m, playlistsCmd()

	case playlistDeletedMsg:
		if msg.err != nil {
			m.status = "delete error: " + msg.err.Error()
		} else {
			m.status = fmt.Sprintf("Deleted playlist %q", msg.title)
			if m.activePlaylist == msg.browseID {
				m.activePlaylist = ""
				m.activePlaylistTitle = ""
			}
		}
		return m, playlistsCmd()

	case trackAddedMsg:
		if msg.err != nil {
			m.status = "add error: " + msg.err.Error()
		} else {
			m.status = fmt.Sprintf("Added to %s", msg.playlistTitle)
		}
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

		if m.popup != popupNone {
			return m.handlePopupKey(msg)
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
				m.activePlaylist = ""
				m.activePlaylistTitle = ""
				m.playlistLoading = false
				m.results = nil
				m.selected = 0
				m.offset = 0
				m.middleTitle = fmt.Sprintf("Search: %s", query)
				m.page = pageMain
				m.pushNavState(m.currentNavState())
				return m, tea.Batch(searchCmd(query), m.spinner.Tick)

			case "esc":
				m.input.Blur()
				m.searching = false
				m.lastQuery = ""
				m.searchErr = nil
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

		case "p", " ", "space":
			_ = m.p.TogglePause()
			return m, nil

		case "n":
			_ = m.p.Next()
			return m, nil

		case "b":
			_ = m.p.Prev()
			return m, nil

		case "s":
			m.shuffle = !m.shuffle
			_ = m.p.SetShuffle(m.shuffle)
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
			_ = m.p.SetRepeat(m.repeat.String())
			return m, nil

		case "h", "left":
			return m.goBack()

		case "l", "right":
			return m.goForward()

		case "enter":
			if m.page == pageHome {
				return m.goForward()
			}
			if m.focus == focusPlaylists && m.playlistsVisible() {
				return m.openPlaylist(m.playlistSelected)
			}
			if len(m.results) > 0 {
				m.q.Replace(m.results...)
				if t, ok := m.q.JumpTo(m.selected); ok {
					return m.startQueueAndPlay(t, true)
				}
			}
			return m, nil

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
			m.page = pageMain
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

		case "R":
			return m.goToSongRadio()

		case "a":
			if tr, ok := m.pointedTrack(); ok {
				m.popup = popupAddToPlaylist
				m.popupSelected = 0
				m.popupTrack = tr
				m.popupErr = ""
				m.popupLoading = false
				return m, nil
			}
			return m, nil

		case "d":
			if m.focus == focusPlaylists && len(m.playlists) > 0 {
				if m.playlistSelected >= 0 && m.playlistSelected < len(m.playlists) {
					m.popup = popupConfirmDelete
					m.popupPlaylist = m.playlists[m.playlistSelected]
					m.popupErr = ""
					return m, nil
				}
			}
			return m, nil

		case "j", "down":
			if m.page == pageMain {
				if m.focus == focusPlaylists && m.playlistsVisible() {
					if m.playlistSelected < len(m.playlists)-1 {
						m.playlistSelected++
						m.syncPlaylistOffset()
					}
				} else if m.selected < len(m.results)-1 {
					m.selected++
					m.ensureVisible(m.middleVisibleRows())
					return m, m.syncCover()
				}
			}
			return m, nil

		case "k", "up":
			if m.page == pageMain {
				if m.focus == focusPlaylists && m.playlistsVisible() {
					if m.playlistSelected > 0 {
						m.playlistSelected--
						m.syncPlaylistOffset()
					}
				} else if m.selected > 0 {
					m.selected--
					m.ensureVisible(m.middleVisibleRows())
					return m, m.syncCover()
				}
			}
			return m, nil

		case "esc":
			if m.focus == focusTracks {
				m.searching = false
				m.results = nil
				m.selected = 0
				m.offset = 0
				m.searchErr = nil
				m.playlistErr = nil
				m.loadErr = ""
				m.lastQuery = ""
				m.middleTitle = ""
				m.status = ""
			}
			return m, nil
		}
	}
	return m, nil
}

func loopActive(data json.RawMessage) bool {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `"no"` || s == "false" || s == "0" {
		return false
	}
	return true
}

func extractVideoID(rawPath string) string {
	if rawPath == "" {
		return ""
	}
	if u, err := url.Parse(rawPath); err == nil {
		if v := u.Query().Get("v"); v != "" {
			return v
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i, p := range parts {
			if (p == "shorts" || p == "embed" || p == "v") && i+1 < len(parts) {
				return parts[i+1]
			}
		}
	}
	if strings.HasPrefix(rawPath, "youtu.be/") {
		v := strings.TrimPrefix(rawPath, "youtu.be/")
		if j := strings.IndexAny(v, "?#"); j >= 0 {
			v = v[:j]
		}
		return v
	}
	return ""
}

func (m *Model) syncRepeatFromMPV() {
	if m.loopFile {
		m.repeat = repeatOne
	} else if m.loopPlaylist {
		m.repeat = repeatAll
	} else {
		m.repeat = repeatOff
	}
}

func (m *Model) onTrackChanged(cur ytmusic.Track) tea.Cmd {
	for ri, rt := range m.results {
		if rt.VideoID == cur.VideoID {
			if m.selected != ri {
				m.selected = ri
				m.ensureVisible(m.middleVisibleRows())
			}
			break
		}
	}

	if m.currentVideoID == cur.VideoID {
		return m.syncCover()
	}

	m.currentVideoID = cur.VideoID
	m.timePos = 0
	m.duration = 0
	m.lyrics = nil
	m.lyricsErr = nil
	m.lyricsLoading = true
	m.lyricsOffset = 0
	m.loadErr = ""
	m.retryCount = 0

	if m.activePlaylist != "" {
		_ = state.Save(state.State{
			PlaylistID:    m.activePlaylist,
			PlaylistTitle: m.activePlaylistTitle,
			TrackVideoID:  cur.VideoID,
		})
	}
	m.syncQueueOffset()

	cmds := []tea.Cmd{lyricsCmd(cur)}
	if c := m.syncCover(); c != nil {
		cmds = append(cmds, c)
	}
	return tea.Batch(cmds...)
}

func (m *Model) syncTrackByIndex(idx int) tea.Cmd {
	tracks := m.q.Tracks()
	if idx < 0 || idx >= len(tracks) {
		return nil
	}
	cur, ok := m.q.JumpTo(idx)
	if !ok {
		return nil
	}
	return m.onTrackChanged(cur)
}

func (m *Model) syncTrackByID(vid string) tea.Cmd {
	if vid == "" {
		return nil
	}
	for i, t := range m.q.Tracks() {
		if t.VideoID == vid {
			cur, ok := m.q.JumpTo(i)
			if !ok {
				return nil
			}
			return m.onTrackChanged(cur)
		}
	}
	return nil
}

func (m *Model) handleProperty(ev player.Event) tea.Cmd {
	if len(ev.Data) == 0 || string(ev.Data) == "null" {
		return nil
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
	case "shuffle":
		var b bool
		if json.Unmarshal(ev.Data, &b) == nil {
			m.shuffle = b
		}
	case "loop-file":
		m.loopFile = loopActive(ev.Data)
		m.syncRepeatFromMPV()
	case "loop-playlist":
		m.loopPlaylist = loopActive(ev.Data)
		m.syncRepeatFromMPV()
	case "path":
		var p string
		if json.Unmarshal(ev.Data, &p) == nil {
			if vid := extractVideoID(p); vid != "" {
				return m.syncTrackByID(vid)
			}
		}
	case "playlist-pos":
		var pos int
		if json.Unmarshal(ev.Data, &pos) == nil && pos >= 0 {
			return m.syncTrackByIndex(pos)
		}
	}
	return nil
}

func (m Model) handlePopupKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "esc" {
		m.popup = popupNone
		m.popupErr = ""
		m.popupInput.Blur()
		return m, nil
	}

	switch m.popup {
	case popupAddToPlaylist:
		total := 1 + len(m.playlists)
		switch key {
		case "j", "down":
			if m.popupSelected < total-1 {
				m.popupSelected++
			}
			return m, nil
		case "k", "up":
			if m.popupSelected > 0 {
				m.popupSelected--
			}
			return m, nil
		case "enter":
			if m.popupSelected == 0 {
				m.popup = popupCreatePlaylist
				m.popupInput.SetValue("")
				m.popupInput.Focus()
				m.popupErr = ""
				return m, m.popupInput.Focus()
			}
			idx := m.popupSelected - 1
			if idx >= 0 && idx < len(m.playlists) {
				pl := m.playlists[idx]
				tr := m.popupTrack
				m.popup = popupNone
				m.popupErr = ""
				if tr.VideoID == "" {
					return m, nil
				}
				return m, addToPlaylistCmd(pl.BrowseID, pl.Title, tr.VideoID)
			}
		}

	case popupCreatePlaylist:
		if key == "enter" {
			title := strings.TrimSpace(m.popupInput.Value())
			if title == "" {
				m.popupErr = "playlist name cannot be empty"
				return m, nil
			}
			m.popupLoading = true
			m.popupErr = ""
			m.popupInput.Blur()
			tr := m.popupTrack
			return m, tea.Batch(createPlaylistCmd(title, &tr), m.spinner.Tick)
		}
		var cmd tea.Cmd
		m.popupInput, cmd = m.popupInput.Update(msg)
		return m, cmd

	case popupConfirmDelete:
		switch key {
		case "y", "Y", "enter":
			pl := m.popupPlaylist
			m.popup = popupNone
			m.popupErr = ""
			return m, deletePlaylistCmd(pl.BrowseID, pl.Title)
		case "n", "N":
			m.popup = popupNone
			m.popupErr = ""
			return m, nil
		}
	}
	return m, nil
}

func (m Model) headerNavLayout(w int) (backStart, backEnd, fwdStart, fwdEnd int) {
	backPlain := "[ ◀ Back ]"
	fwdPlain := "[ Forward ▶ ]"
	midW := len(backPlain) + 3 + len(fwdPlain)
	start := (w - midW) / 2
	if start < 8 {
		start = 8
	}
	backStart = start
	backEnd = backStart + len(backPlain)
	fwdStart = backEnd + 3
	fwdEnd = fwdStart + len(fwdPlain)
	return
}

func (m Model) handleMouseRightClick(x, y int) (tea.Model, tea.Cmd) {
	if m.page != pageMain {
		return m, nil
	}
	headerH := lipgloss.Height(m.headerView())
	bodyH := m.bodyHeight()
	relY := y - headerH
	if relY < 0 || relY >= bodyH {
		return m, nil
	}
	leftW, _, _ := m.contentWidths()
	if leftW <= 0 || x >= leftW {
		return m, nil
	}
	coverLines := m.coverBlockLines(bodyH, leftW)
	ctrlLines := m.leftControlsView(leftW)
	plH := bodyH - len(coverLines) - len(ctrlLines)
	if relY >= plH || relY == 0 {
		return m, nil
	}
	row := relY - 1
	idx := m.playlistOffset + row
	if idx >= 0 && idx < len(m.playlists) {
		m.playlistSelected = idx
		m.focus = focusPlaylists
		m.popup = popupConfirmDelete
		m.popupPlaylist = m.playlists[idx]
		m.popupErr = ""
	}
	return m, nil
}

func (m Model) middleRadioLayout(width int) (startX, endX int) {
	title := m.middleTitle
	if title == "" {
		title = "Tracks"
	}
	btnText := "[ ♫ Radio ]"
	if m.radioLoading {
		btnText = "[ loading... ]"
	}
	maxTitleW := width - len(btnText) - 2
	if maxTitleW < 4 {
		maxTitleW = 4
	}
	titlePlain := truncate(title, maxTitleW)
	startX = lipgloss.Width(titlePlain) + 2
	endX = startX + len(btnText)
	return startX, endX
}

func (m Model) handleMouseClick(x, y int) (tea.Model, tea.Cmd) {
	// Header navigation arrows work on both pages
	headerH := lipgloss.Height(m.headerView())
	if y == 0 {
		w := m.screenWidth()
		bs, be, fs, fe := m.headerNavLayout(w)
		if x >= bs && x < be {
			return m.goBack()
		}
		if x >= fs && x < fe {
			return m.goForward()
		}
		// Right page indicator toggles Home/Library
		if x > w-16 {
			if m.page == pageHome {
				m.page = pageMain
				return m, m.syncCover()
			}
			m.page = pageHome
			m.pushNavState(navState{page: pageHome, focus: m.focus})
			return m, tea.Batch(m.syncCover(), homeTick())
		}
	}

	if m.page == pageHome {
		return m, nil
	}

	bodyH := m.bodyHeight()
	if y < headerH || y >= headerH+bodyH {
		return m, nil
	}
	relY := y - headerH
	leftW, midW, rightW := m.contentWidths()
	midStart := leftW
	if leftW > 0 {
		midStart = leftW + paneGutter
	}
	midEnd := midStart + midW
	rightStart := midEnd
	if rightW > 0 {
		rightStart = midEnd + paneGutter
	}

	// Left pane
	if leftW > 0 && x < leftW {
		coverLines := m.coverBlockLines(bodyH, leftW)
		ctrlLines := m.leftControlsView(leftW)
		plH := bodyH - len(coverLines) - len(ctrlLines)
		if plH < 1 {
			plH = 1
		}

		// Controls: last 2 rows
		if relY == bodyH-2 {
			if x < leftW/2 {
				m.shuffle = !m.shuffle
				_ = m.p.SetShuffle(m.shuffle)
			} else {
				switch m.repeat {
				case repeatOff:
					m.repeat = repeatAll
				case repeatAll:
					m.repeat = repeatOne
				default:
					m.repeat = repeatOff
				}
				_ = m.p.SetRepeat(m.repeat.String())
			}
			return m, nil
		}
		if relY == bodyH-1 {
			if x <= 2 {
				_ = m.p.TogglePause()
				return m, nil
			}
			iconW := 2
			posStr := formatTime(m.timePos)
			durStr := formatTime(m.duration)
			timeStr := posStr + "/" + durStr
			barW := leftW - iconW - len(timeStr) - 1
			if barW >= 4 && m.duration > 0 {
				bx := x - iconW
				if bx >= 0 && bx < barW {
					ratio := float64(bx) / float64(barW)
					target := ratio * m.duration
					_ = m.p.Seek(target)
					m.timePos = target
					m.syncLyricsOffset()
				}
			}
			return m, nil
		}

		// Cover + caption
		coverStart := plH
		if relY >= coverStart && relY < plH+len(coverLines) {
			m.page = pageHome
			m.pushNavState(navState{page: pageHome, focus: m.focus})
			return m, tea.Batch(m.syncCover(), homeTick())
		}

		// Playlists list
		if relY < plH {
			if relY == 0 {
				m.focus = focusPlaylists
				return m, nil
			}
			idx := m.playlistOffset + (relY - 1)
			if idx >= 0 && idx < len(m.playlists) {
				m.focus = focusPlaylists
				return m.openPlaylist(idx)
			}
		}
		return m, nil
	}

	// Middle pane header
	if relY == 0 && x >= midStart && x < midEnd {
		rs, re := m.middleRadioLayout(midW)
		relX := x - midStart
		if relX >= rs && relX < re {
			return m.goToSongRadio()
		}
		m.focus = focusTracks
		return m, nil
	}

	// Right pane header: click Queue / Lyrics tabs
	if relY == 0 && rightW > 0 && x >= rightStart {
		relX := x - rightStart
		if relX < rightW/2 {
			m.pane = paneQueue
		} else {
			m.pane = paneLyrics
		}
		m.syncQueueOffset()
		m.syncLyricsOffset()
		return m, nil
	}

	if relY == 0 {
		return m, nil
	}

	row := relY - 1
	switch {
	case x >= midStart && x < midEnd:
		idx := m.offset + row
		if idx >= 0 && idx < len(m.results) {
			m.focus = focusTracks
			m.selected = idx
			m.ensureVisible(m.middleVisibleRows())
			m.q.Replace(m.results...)
			if t, ok := m.q.JumpTo(idx); ok {
				return m.startQueueAndPlay(t, true)
			}
		}

	case rightW > 0 && x >= rightStart:
		if m.pane == paneQueue {
			rows := m.queueRows(rightW)
			vIdx := m.queueOffset + row
			if vIdx >= 0 && vIdx < len(rows) {
				owner := rows[vIdx].owner
				if owner >= 0 {
					if t, ok := m.q.JumpTo(owner); ok {
						return m.startQueueAndPlay(t, true)
					}
				}
			}
		}
	}
	return m, nil
}

func (m Model) handleMouseWheel(x, y int, button tea.MouseButton) Model {
	if m.page != pageMain {
		return m
	}
	headerH := lipgloss.Height(m.headerView())
	relY := y - headerH
	if relY < 0 || relY >= m.bodyHeight() {
		return m
	}

	delta := 1
	if button == tea.MouseWheelUp {
		delta = -1
	}

	leftW, midW, rightW := m.contentWidths()
	midStart := leftW
	if leftW > 0 {
		midStart = leftW + paneGutter
	}
	midEnd := midStart + midW
	rightStart := midEnd + paneGutter

	switch {
	case leftW > 0 && x < leftW:
		m.focus = focusPlaylists
		m.playlistSelected = clamp(m.playlistSelected+delta, 0, maxInt(0, len(m.playlists)-1))
		m.syncPlaylistOffset()

	case x >= midStart && x < midEnd:
		m.focus = focusTracks
		m.selected = clamp(m.selected+delta, 0, maxInt(0, len(m.results)-1))
		m.ensureVisible(m.middleVisibleRows())

	case rightW > 0 && x >= rightStart:
		if m.pane == paneQueue {
			rows := m.queueRows(rightW)
			maxOff := maxInt(0, len(rows)-1)
			m.queueOffset = clamp(m.queueOffset+delta, 0, maxOff)
		} else {
			rows := m.lyricsRows(rightW)
			maxOff := maxInt(0, len(rows)-1)
			m.lyricsOffset = clamp(m.lyricsOffset+delta, 0, maxOff)
		}
	}
	return m
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (m Model) View() tea.View {
	header := m.headerView()
	bodyH := m.bodyHeight()
	var body string
	if m.page == pageHome {
		body = m.homeView(bodyH)
	} else {
		body = m.bodyView(bodyH)
	}
	popup := ""
	search := ""
	if m.page == pageMain {
		popup = m.popupView()
		search = m.searchView()
	}
	footer := m.footerView()

	parts := []string{header, body}
	if popup != "" {
		parts = append(parts, popup)
	}
	if search != "" {
		parts = append(parts, search)
	}
	parts = append(parts, footer)

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, parts...))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m Model) popupView() string {
	if m.popup == popupNone {
		return ""
	}
	w := m.screenWidth()
	if w > 64 {
		w = 64
	}
	if w < 24 {
		w = 24
	}
	innerW := w - 2

	var lines []string
	switch m.popup {
	case popupAddToPlaylist:
		lines = append(lines, accentStyle.Bold(true).Render(truncate("Add to playlist: "+m.popupTrack.Title, innerW)))
		lines = append(lines, "")
		opts := make([]string, 0, 1+len(m.playlists))
		opts = append(opts, "+ Create new playlist")
		for _, pl := range m.playlists {
			opts = append(opts, pl.Title)
		}
		maxVisible := 8
		start := 0
		if m.popupSelected >= maxVisible {
			start = m.popupSelected - maxVisible + 1
		}
		end := start + maxVisible
		if end > len(opts) {
			end = len(opts)
		}
		for i := start; i < end; i++ {
			label := truncate(opts[i], innerW-2)
			if i == m.popupSelected {
				lines = append(lines, selectedStyle.Width(innerW).Render("> "+padRight(label, innerW-2)))
			} else {
				lines = append(lines, baseLineStyle.Render("  "+label))
			}
		}
		lines = append(lines, "")
		lines = append(lines, dimStyle.Render("j/k move · enter select · esc cancel"))

	case popupCreatePlaylist:
		lines = append(lines, accentStyle.Bold(true).Render(truncate("New playlist for: "+m.popupTrack.Title, innerW)))
		lines = append(lines, "")
		lines = append(lines, m.popupInput.View())
		lines = append(lines, "")
		if m.popupLoading {
			lines = append(lines, dimStyle.Render(m.spinner.View()+" creating..."))
		} else {
			lines = append(lines, dimStyle.Render("enter create · esc cancel"))
		}

	case popupConfirmDelete:
		lines = append(lines, errorStyle.Bold(true).Render(truncate("Delete playlist \""+m.popupPlaylist.Title+"\"?", innerW)))
		lines = append(lines, "")
		lines = append(lines, dimStyle.Render("y confirm · n/esc cancel"))
	}

	if m.popupErr != "" {
		lines = append(lines, errorStyle.Render(truncate(m.popupErr, innerW)))
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(accentColor).
		Background(bgColor).
		Padding(0, 1).
		Width(w).
		Render(strings.Join(lines, "\n"))

	return lipgloss.PlaceHorizontal(m.screenWidth(), lipgloss.Center, box)
}

func (m Model) bodyView(height int) string {
	leftW, midW, rightW := m.contentWidths()
	var panes []string
	var widths []int

	if leftW > 0 {
		panes = append(panes, m.leftPane(height, leftW))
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
			lines = append(lines, baseLineStyle.Width(widths[i]).Render(strings.Repeat(" ", widths[i])))
		}
		w := widths[i]
		for j, l := range lines {
			l = padRightStyled(l, w)
			if i < len(panes)-1 {
				l += baseLineStyle.Render(" ") + dimStyle.Render("│") + baseLineStyle.Render(" ")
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
	pageName := "Home"
	if m.page == pageMain {
		pageName = "Library"
	}

	leftTitle := titleStyle.Render("spb")
	rightPage := dimStyle.Render(fmt.Sprintf("[ %d/2 %s ]", m.page+1, pageName))

	bs, be, fs, fe := m.headerNavLayout(w)
	_ = bs
	_ = be
	_ = fs
	_ = fe

	backPlain := "[ ◀ Back ]"
	fwdPlain := "[ Forward ▶ ]"
	backEnabled := m.navPos > 0
	fwdEnabled := m.navPos+1 < len(m.navStack) || m.page == pageHome

	var backStyled, fwdStyled string
	if backEnabled {
		backStyled = accentStyle.Bold(true).Render(backPlain)
	} else {
		backStyled = dimStyle.Render("[   Back   ]")
	}
	if fwdEnabled {
		fwdStyled = greenStyle.Bold(true).Render(fwdPlain)
	} else {
		fwdStyled = dimStyle.Render("[ Forward ▶ ]")
	}
	navText := backStyled + baseLineStyle.Render("   ") + fwdStyled

	leftW := lipgloss.Width(leftTitle)
	rightW := lipgloss.Width(rightPage)
	navW := lipgloss.Width(navText)

	spacesLeft := 1
	if w >= leftW+navW+rightW+4 {
		spacesLeft = (w-navW)/2 - leftW
		if spacesLeft < 1 {
			spacesLeft = 1
		}
	}
	spacesRight := w - leftW - navW - rightW - spacesLeft
	if spacesRight < 1 {
		spacesRight = 1
	}

	titleLine := leftTitle + baseLineStyle.Render(strings.Repeat(" ", spacesLeft)) + navText + baseLineStyle.Render(strings.Repeat(" ", spacesRight)) + rightPage

	lines := []string{titleLine}
	if t, ok := m.q.Current(); ok {
		marker := accentStyle.Bold(true).Render("▶ ")
		bodyText := nowPlayingStyle.Render(truncate(fmt.Sprintf("%s — %s (%s)", t.Artist, t.Title, t.Duration), w-2))
		plainLen := lipgloss.Width(marker) + lipgloss.Width(bodyText)
		pad := ""
		if plainLen < w {
			pad = baseLineStyle.Render(strings.Repeat(" ", w-plainLen))
		}
		lines = append(lines, marker+bodyText+pad)
	} else {
		lines = append(lines, dimStyle.Width(w).Render(padRight("no track", w)))
	}
	if m.loadErr != "" {
		lines = append(lines, errorStyle.Width(w).Render(padRight(truncate(m.loadErr, w), w)))
	}
	if m.status != "" {
		lines = append(lines, greenStyle.Width(w).Render(padRight(truncate(m.status, w), w)))
	}
	return strings.Join(lines, "\n")
}

func (m Model) searchView() string {
	if !m.input.Focused() {
		return ""
	}
	w := m.screenWidth()
	iw := w - 28
	if iw > 36 {
		iw = 36
	}
	if iw < 10 {
		iw = 10
	}
	m.input.SetWidth(iw)
	inner := accentStyle.Render("/") + baseLineStyle.Render(" ") + m.input.View() + dimStyle.Render("  enter · esc")
	box := searchBarStyle.Render(inner)
	boxW := lipgloss.Width(box)
	if boxW >= w {
		return baseLineStyle.Width(w).Render(padRight(inner, w))
	}
	padL := (w - boxW) / 2
	padR := w - boxW - padL
	return baseLineStyle.Render(strings.Repeat(" ", padL)) + box + baseLineStyle.Render(strings.Repeat(" ", padR))
}

func (m Model) footerView() string {
	w := m.screenWidth()
	var hint string
	switch {
	case m.page == pageHome:
		hint = "Click [ Forward ▶ ] or Enter → Library · space pause · n next · b prev · s shuffle · r repeat · q quit"
	case m.popup != popupNone:
		hint = "popup open · j/k move · enter select · esc cancel"
	case m.input.Focused():
		hint = "type query · enter search · esc close · ctrl+c quit"
	case m.focus == focusPlaylists && m.playlistsVisible():
		hint = "Click playlist to open · right-click delete · d delete · a add · ctrl+j tracks · tab pane · h/l back/fwd · q quit"
	case len(m.results) > 0:
		hint = "Click track to play · click cover = Home · click progress bar seek · a add · R radio · tab queue/lyrics · h/l back/fwd · q quit"
	default:
		hint = "Click panes/buttons or use / search · ctrl+k playlists · tab pane · space pause · n/b next/prev · h/l back/fwd · q quit"
	}
	return dimStyle.Width(w).Render(padRight(truncate(hint, w), w))
}

func (m Model) coverBlockLines(bodyH, width int) []string {
	ctrlH := 2
	maxCoverRows := 8
	if bodyH/3 < maxCoverRows {
		maxCoverRows = bodyH / 3
	}
	if maxCoverRows < 4 {
		maxCoverRows = 4
	}

	caption := func() string {
		var cap string
		if t, ok := m.q.Current(); ok {
			cap = t.Artist + " — " + t.Title
		} else if t, ok := m.pointedTrack(); ok {
			cap = t.Artist + " — " + t.Title
		}
		if strings.TrimSpace(cap) == "" || strings.TrimSpace(cap) == "—" {
			cap = "no track"
		}
		return nowPlayingStyle.Width(width).Render(padRight(truncate(cap, width), width))
	}

	if len(m.coverLines) > 0 {
		rows := len(m.coverLines)
		if rows > maxCoverRows {
			rows = maxCoverRows
		}
		if rows < 1 {
			rows = 1
		}
		var out []string
		for i := 0; i < rows && i < len(m.coverLines); i++ {
			l := m.coverLines[i]
			lw := lipgloss.Width(l)
			if lw < width {
				padL := (width - lw) / 2
				padR := width - lw - padL
				l = baseLineStyle.Render(strings.Repeat(" ", padL)) + l + baseLineStyle.Render(strings.Repeat(" ", padR))
			}
			out = append(out, l)
		}
		out = append(out, caption())
		return out
	}

	if m.coverVideoID != "" && !m.coverErr {
		rows := m.coverRows
		if rows > maxCoverRows {
			rows = maxCoverRows
		}
		if rows < 1 {
			rows = 1
		}
		var out []string
		for i := 0; i < rows; i++ {
			txt := ""
			if i == rows/2 {
				txt = "loading cover..."
			}
			out = append(out, dimStyle.Width(width).Render(padRight(centerPlainText(txt, width), width)))
		}
		out = append(out, caption())
		return out
	}

	if m.coverErr && m.coverVideoID != "" {
		return []string{
			dimStyle.Width(width).Render(padRight(centerPlainText("no cover", width), width)),
			caption(),
		}
	}
	_ = ctrlH
	return nil
}

func (m Model) leftControlsView(width int) []string {
	sTxt := "[ S: Off ]"
	if m.shuffle {
		sTxt = "[ S: ON ]"
	}
	rTxt := "[ R: Off ]"
	switch m.repeat {
	case repeatAll:
		rTxt = "[ R: All ]"
	case repeatOne:
		rTxt = "[ R: One ]"
	}
	sStyled := dimStyle.Render(sTxt)
	if m.shuffle {
		sStyled = accentStyle.Bold(true).Render(sTxt)
	}
	rStyled := dimStyle.Render(rTxt)
	if m.repeat != repeatOff {
		rStyled = accentStyle.Bold(true).Render(rTxt)
	}
	row1 := sStyled + baseLineStyle.Render(" ") + rStyled
	if lw := lipgloss.Width(row1); lw < width {
		row1 += baseLineStyle.Render(strings.Repeat(" ", width-lw))
	} else if lw > width {
		row1 = dimStyle.Width(width).Render(padRight(truncate(sTxt+" "+rTxt, width), width))
	}

	icon := "[▶]"
	if m.paused {
		icon = "[⏸]"
	}
	posStr := formatTime(m.timePos)
	durStr := formatTime(m.duration)
	timeStr := posStr + "/" + durStr
	iconW := 3
	barW := width - iconW - len(timeStr) - 1
	var row2 string
	if barW >= 4 {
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
		bar := progressFilledStyle.Render(strings.Repeat("█", filled)) + progressEmptyStyle.Render(strings.Repeat("░", barW-filled))
		row2 = accentStyle.Bold(true).Render(icon) + bar + baseLineStyle.Render(" "+timeStr)
	} else {
		row2 = accentStyle.Bold(true).Render(icon) + baseLineStyle.Render(truncate(timeStr, maxInt(0, width-iconW)))
	}
	if lw := lipgloss.Width(row2); lw < width {
		row2 += baseLineStyle.Render(strings.Repeat(" ", width-lw))
	} else if lw > width {
		row2 = baseLineStyle.Width(width).Render(padRight(truncate(icon+" "+timeStr, width), width))
	}
	return []string{row1, row2}
}

func (m Model) playlistsListLines(maxH, width int) []string {
	if maxH < 1 {
		return nil
	}
	headerPlain := padRight(truncate("Playlists", width), width)
	header := accentStyle.Bold(true).Width(width).Render(headerPlain)
	if m.focus != focusPlaylists {
		header = dimStyle.Width(width).Render(headerPlain)
	}
	lines := []string{header}
	remaining := maxH - 1
	if remaining < 1 {
		return lines[:1]
	}

	if len(m.playlists) == 0 {
		switch {
		case m.playlistsLoading:
			lines = append(lines, dimStyle.Width(width).Render(padRight(truncate("loading playlists...", width), width)))
		case m.playlistsErr != nil:
			lines = append(lines, errorStyle.Width(width).Render(padRight(truncate("playlists error: "+m.playlistsErr.Error(), width), width)))
		default:
			lines = append(lines, dimStyle.Width(width).Render(padRight(truncate("no playlists", width), width)))
		}
	} else {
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
			playing := pl.BrowseID == m.activePlaylist
			if i == m.playlistSelected && m.focus == focusPlaylists {
				marker = "> "
			} else if playing {
				marker = "♪ "
			}
			rowPlain := padRight(truncate(marker+pl.Title, width), width)
			if i == m.playlistSelected {
				if m.focus == focusPlaylists {
					lines = append(lines, selectedStyle.Width(width).Render(rowPlain))
				} else {
					lines = append(lines, unfocusedSelectedStyle.Width(width).Render(rowPlain))
				}
				continue
			}
			if playing {
				lines = append(lines, accentStyle.Bold(true).Width(width).Render(rowPlain))
			} else {
				lines = append(lines, baseLineStyle.Width(width).Render(rowPlain))
			}
		}
	}

	for len(lines) < maxH {
		lines = append(lines, baseLineStyle.Width(width).Render(strings.Repeat(" ", width)))
	}
	if len(lines) > maxH {
		lines = lines[:maxH]
	}
	return lines
}

func (m Model) leftPane(height, width int) string {
	ctrl := m.leftControlsView(width)
	coverLines := m.coverBlockLines(height, width)
	used := len(coverLines) + len(ctrl)
	plH := height - used
	if plH < 1 {
		plH = 1
	}
	pl := m.playlistsListLines(plH, width)

	lines := make([]string, 0, len(coverLines)+len(pl)+len(ctrl))
	lines = append(lines, pl...)
	lines = append(lines, coverLines...)
	lines = append(lines, ctrl...)
	if len(lines) > height {
		lines = lines[:height]
	}
	return renderPane(lines, height, width)
}

func (m Model) middlePane(height, width int) string {
	title := m.middleTitle
	if title == "" {
		title = "Tracks"
	}
	btnText := "[ ♫ Radio ]"
	if m.radioLoading {
		btnText = "[ loading... ]"
	}
	maxTitleW := width - len(btnText) - 2
	if maxTitleW < 4 {
		maxTitleW = 4
	}
	titlePlain := truncate(title, maxTitleW)
	gapW := 2
	used := lipgloss.Width(titlePlain) + gapW + len(btnText)
	padW := width - used
	if padW < 0 {
		padW = 0
	}
	titleStyled := accentStyle.Bold(true).Render(titlePlain)
	if m.focus != focusTracks {
		titleStyled = dimStyle.Bold(true).Render(titlePlain)
	}
	btnStyled := yellowStyle.Bold(true).Render(btnText)
	if m.radioLoading {
		btnStyled = dimStyle.Render(btnText)
	}
	header := titleStyled + baseLineStyle.Render(strings.Repeat(" ", gapW)) + btnStyled + baseLineStyle.Render(strings.Repeat(" ", padW))

	lines := []string{header}
	remaining := height - 1
	if remaining < 1 {
		remaining = 1
	}

	switch {
	case m.playlistLoading:
		lines = append(lines, dimStyle.Width(width).Render(padRight(m.spinner.View()+" loading playlist...", width)))
	case m.searching:
		lines = append(lines, dimStyle.Width(width).Render(padRight(m.spinner.View()+" searching...", width)))
	case m.playlistErr != nil:
		lines = append(lines, errorStyle.Width(width).Render(padRight(truncate("playlist error: "+m.playlistErr.Error(), width), width)))
	case m.searchErr != nil:
		lines = append(lines, errorStyle.Width(width).Render(padRight(truncate("search error: "+m.searchErr.Error(), width), width)))
	case m.lastQuery != "" && len(m.results) == 0:
		lines = append(lines, dimStyle.Width(width).Render(padRight(truncate(fmt.Sprintf("no results for %q", m.lastQuery), width), width)))
	case strings.HasPrefix(m.middleTitle, "Playlist:") && len(m.results) == 0:
		lines = append(lines, dimStyle.Width(width).Render(padRight(truncate("playlist is empty", width), width)))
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
			lines = append(lines, m.renderRow(t, i+1, i == m.selected, t.VideoID == playingID, width, m.focus == focusTracks))
		}
	}
	return renderPane(lines, height, width)
}

func (m Model) rightPane(height, width int) string {
	half := width / 2
	var qTab, lTab string
	if m.pane == paneQueue {
		qTab = accentStyle.Bold(true).Render(padRight(truncate("[ Queue ]", half), half))
		lTab = dimStyle.Render(padRight(truncate(" Lyrics ", width-half), width-half))
	} else {
		qTab = dimStyle.Render(padRight(truncate(" Queue ", half), half))
		lTab = accentStyle.Bold(true).Render(padRight(truncate("[ Lyrics ]", width-half), width-half))
	}
	header := qTab + lTab
	lines := []string{header}
	if m.pane == paneLyrics {
		lines = append(lines, m.lyricsLines(height-1, width)...)
	} else {
		lines = append(lines, m.queueLines(height-1, width)...)
	}
	return renderPane(lines, height, width)
}

func (m Model) queueRows(width int) []paneRow {
	tracks := m.q.Tracks()
	if len(tracks) == 0 {
		return []paneRow{{text: dimStyle.Width(width).Render(padRight(truncate("queue empty", width), width)), owner: -1}}
	}
	pos := m.q.Pos()
	var rows []paneRow
	const markerW = 6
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
			prefixPlain := "      "
			if j == 0 {
				if i == pos {
					prefixPlain = fmt.Sprintf("♪ %3d ", i+1)
				} else {
					prefixPlain = fmt.Sprintf("  %3d ", i+1)
				}
			}
			rowPlain := padRight(truncate(prefixPlain+line, width), width)
			if i == pos {
				rows = append(rows, paneRow{text: selectedStyle.Width(width).Render(rowPlain), owner: i})
			} else {
				var markerStyled string
				if j == 0 {
					markerStyled = baseLineStyle.Render("  ") + dimStyle.Render(fmt.Sprintf("%3d ", i+1))
				} else {
					markerStyled = baseLineStyle.Render("      ")
				}
				styledLine := baseLineStyle.Render(line)
				if idx := strings.Index(line, " — "); idx >= 0 {
					titlePart := line[:idx]
					rest := line[idx:]
					styledLine = baseLineStyle.Render(titlePart) + secondaryStyle.Render(rest)
				}
				styled := markerStyled + styledLine
				if gap := width - lipgloss.Width(styled); gap > 0 {
					styled += baseLineStyle.Render(strings.Repeat(" ", gap))
				}
				rows = append(rows, paneRow{text: styled, owner: i})
			}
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
		return []paneRow{{text: dimStyle.Width(width).Render(padRight(truncate("loading lyrics...", width), width)), owner: -1}}
	}
	if m.lyricsErr != nil {
		return []paneRow{{text: errorStyle.Width(width).Render(padRight(truncate("lyrics error: "+m.lyricsErr.Error(), width), width)), owner: -1}}
	}
	if m.lyrics == nil || (len(m.lyrics.Synced) == 0 && strings.TrimSpace(m.lyrics.Plain) == "") {
		return []paneRow{{text: dimStyle.Width(width).Render(padRight(truncate("no lyrics", width), width)), owner: -1}}
	}

	var rows []paneRow
	if len(m.lyrics.Synced) > 0 {
		active := m.activeLyricIndex()
		for i, l := range m.lyrics.Synced {
			wrapped := wrapText(l.Text, width)
			for _, line := range wrapped {
				padded := padRight(line, width)
				styled := lyricsStyle.Width(width).Render(padded)
				if i == active {
					styled = lyricsActiveStyle.Width(width).Render(padded)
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
				text:  lyricsStyle.Width(width).Render(padRight(line, width)),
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

func (m Model) renderRow(t ytmusic.Track, num int, selected, playing bool, width int, focused bool) string {
	prefixPlain := "  "
	prefixStyle := baseLineStyle
	if playing {
		prefixPlain = "♪ "
		prefixStyle = greenStyle.Bold(true)
	}
	numPlain := fmt.Sprintf("%3d ", num)
	markerPlain := prefixPlain + numPlain

	const durW = 6
	const gap = 1

	dur := t.Duration
	if dur == "" {
		dur = "-"
	}
	durPlain := padLeft(truncate(dur, durW), durW)

	markerW := lipgloss.Width(markerPlain)
	avail := width - markerW - durW - gap
	if avail < 1 {
		avail = 1
	}

	var mainPlain string
	var titlePlain, artistPlain string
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
		titlePlain = padRight(truncate(t.Title, titleW), titleW)
		artistPlain = padRight(truncate(t.Artist, artistW), artistW)
		mainPlain = titlePlain + " " + artistPlain
	} else {
		mainPlain = padRight(truncate(t.Title+" — "+t.Artist, avail), avail)
		titlePlain = mainPlain
	}

	fullPlain := markerPlain + mainPlain + strings.Repeat(" ", gap) + durPlain
	fullPlain = padRight(truncate(fullPlain, width), width)

	if selected {
		if focused {
			return selectedStyle.Width(width).Render(fullPlain)
		}
		return unfocusedSelectedStyle.Width(width).Render(fullPlain)
	}

	titleStyleRow := baseLineStyle
	if playing {
		titleStyleRow = blueStyle.Bold(true)
	}
	markerStyled := prefixStyle.Render(prefixPlain) + dimStyle.Render(numPlain)

	if avail >= 18 {
		row := markerStyled +
			titleStyleRow.Render(titlePlain) +
			baseLineStyle.Render(" ") +
			secondaryStyle.Render(artistPlain) +
			baseLineStyle.Render(strings.Repeat(" ", gap)) +
			yellowStyle.Render(durPlain)
		if gap := width - lipgloss.Width(row); gap > 0 {
			row += baseLineStyle.Render(strings.Repeat(" ", gap))
		}
		return row
	}

	row := markerStyled +
		titleStyleRow.Render(mainPlain) +
		baseLineStyle.Render(strings.Repeat(" ", gap)) +
		yellowStyle.Render(durPlain)
	if gap := width - lipgloss.Width(row); gap > 0 {
		row += baseLineStyle.Render(strings.Repeat(" ", gap))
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
	used := lipgloss.Height(m.headerView()) + lipgloss.Height(m.footerView())
	if m.page == pageMain {
		if m.input.Focused() {
			used++
		}
		if m.popup != popupNone {
			used += lipgloss.Height(m.popupView())
		}
	}
	h := m.screenHeight() - used
	if h < 1 {
		h = 1
	}
	return h
}

func (m Model) middleVisibleRows() int {
	h := m.bodyHeight() - 1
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
		w := lipgloss.Width(l)
		if w < width {
			l += baseLineStyle.Render(strings.Repeat(" ", width-w))
		}
		if !strings.Contains(l, "\x1b[") {
			l = baseLineStyle.Width(width).Render(l)
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

func padRightStyled(s string, width int) string {
	if gap := width - lipgloss.Width(s); gap > 0 {
		return s + baseLineStyle.Render(strings.Repeat(" ", gap))
	}
	return s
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
