# spb-player

A fast terminal music player for YouTube Music written in Go — browse your playlists, search, play through `mpv`, follow synced lyrics, manage playlists, and import public Spotify playlists without any login.

Built with [Bubble Tea v2](https://github.com/charmbracelet/bubbletea) and [Lip Gloss v2](https://github.com/charmbracelet/lipgloss), using `mpv` as the audio backend over its JSON IPC socket.

---

## Features

- **Three-pane TUI** — Playlists · Tracks / Search · Queue / Lyrics
- **Fast `mpv` playback** — persistent idle `mpv` process controlled via Unix socket IPC, with `pause`, `time-pos`, and `duration` observation
- **Playlist management** — browse YouTube Music playlists, open tracks, create playlists, add a track to any playlist (`a`), and delete playlists (`d` or right-click)
- **Spotify import without login** — import any public Spotify playlist into a private YouTube Music playlist (`spb import <link>`)
- **YouTube Music search** — search directly from the TUI with `/` and play top results
- **Synced lyrics** — fetched from [LRCLIB](https://lrclib.net), sanitized against terminal escape sequences, highlighted and auto-scrolled with playback
- **Bottom control bar** — centered progress bar with shuffle indicator on the left and repeat mode (`off` / `all` / `one`) on the right
- **Shuffle & Repeat** — `s` toggles shuffle; `r` cycles repeat off → all → one
- **Mouse support** — click tracks/playlists/queue items, toggle headers, click bottom controls and seek on the progress bar, scroll wheel, right-click playlist to delete
- **Browser cookie auth** — reads YouTube cookies automatically from Firefox / LibreWolf (`cookies.sqlite` via pure-Go `modernc.org/sqlite`), with manual paste fallback
- **Session restore** — remembers the last opened playlist and selected track in `state.json` without auto-playing on launch
- **Neovim-inspired dark theme** — charcoal background with coral-red accents, soft text hierarchy, and aligned columns
- **song radio** — play suggested songs outside of playlists

---

## Showcase

main view:
<p align="center">
  <img src="pictures/mainview.png" width="800" />
</p>
queue:
<p align="center">
  <img src="pictures/queue.png" width="800" />
</p>
searchbar:
<p align="center">
  <img src="pictures/searchbar.png" width="800" />
</p>

## Requirements

- **Go 1.21+** (when building from source)
- **[mpv](https://mpv.io/)** — audio playback backend
- **[mpv-mpris](https://mpv.io/)** — just for the widget integration and control from it
- **[yt-dlp](https://github.com/yt-dlp/yt-dlp)** — required by `mpv` to resolve YouTube streams
- A logged-in **YouTube Music** session in Firefox or LibreWolf (or a saved cookie file)

Install dependencies:

```bash
# Debian / Ubuntu
sudo apt install mpv mpv-mpris yt-dlp

# Arch
sudo pacman -S mpv mpv-mpris yt-dlp

# Fedora
sudo dnf install mpv mpv-mpris yt-dlp

# macOS
brew install mpv mpv-mpris yt-dlp

# Windows (PowerShell)
winget install mpv mpv
winget install yt-dlp
```

---

## Install

### Build from source

```bash
git clone https://github.com/msakhraoui/spb-player
cd spb-player
go build -o spb ./cmd/spb
mkdir -p ~/.local/bin
mv spb ~/.local/bin/
```

Or with `go install`:

```bash
go install github.com/msakhraoui/spb-player/cmd/spb@latest
```

### Installer scripts

**Linux / macOS:**

```bash
curl -fsSL https://raw.githubusercontent.com/msakhraoui/spb-player/main/install.sh | sh
```

**Windows (PowerShell):**

```powershell
irm https://raw.githubusercontent.com/msakhraoui/spb-player/main/install.ps1 | iex
```

Or from a downloaded copy if execution policy blocks `irm | iex`:

```powershell
powershell -ExecutionPolicy Bypass -File .\install.ps1
```

Installs to `~/.local/bin/spb` on Unix and `%LOCALAPPDATA%\Programs\spb\spb.exe` on Windows. Override with `INSTALL_DIR` if needed.

---

## Quickstart

### 1. Authenticate (one time)

Make sure you are logged into [music.youtube.com](https://music.youtube.com) in any browser you'r using, then:

```bash
spb auth
```

`spb` extracts the YouTube Music cookie from your browser's SQLite database and saves it to:

```text
~/.config/spb-player/cookie
```

If no browser cookie is found, it asks you to paste a `Cookie` header value and stores it with `0600` permissions. If a valid cookie already exists, launching `spb` will **not** overwrite it.

### 2. Launch

```bash
spb
```

Starts the TUI with your playlists loaded, idle `mpv` in the background, and your last playlist restored (without auto-playing).

Or search straight from the CLI:

```bash
spb "daft punk"
```

### 3. Controls

| Key | Action |
| --- | --- |
| `ctrl+k` | Focus Playlists pane |
| `ctrl+j` | Focus Tracks / Search pane |
| `j` / `k` or `↓` / `↑` | Move selection |
| `Enter` | Open playlist / play selected track / confirm popup |
| `/` | Search YouTube Music |
| `space` / `p` | Pause / resume |
| `n` | Next track |
| `b` | Previous track |
| `s` | Toggle shuffle |
| `r` | Cycle repeat: off → all → one |
| `a` | Add pointed track to playlist (popup) |
| `d` | Delete selected playlist (Playlists pane, with confirmation) |
| `tab` | Switch right pane between Queue and Lyrics |
| `esc` | Close search / popup / clear results |
| `q` / `ctrl+c` | Quit |

**Mouse:**

- Click a playlist → open its tracks (does not auto-play)
- Click a track → replace queue and play it
- Click a queue item → jump and play
- Click `Queue` / `Lyrics` header → toggle right pane
- Click `[shuffle]`, play/pause icon, progress bar (seeks), `[repeat]` on the bottom bar
- Right-click a playlist → delete confirmation popup
- Scroll wheel over any pane scrolls it

---

## Spotify playlist import (no Spotify login)

`spb import` converts any **public** Spotify playlist into a private YouTube Music playlist. **No Spotify account or login is required.**

```bash
spb import "https://open.spotify.com/playlist/3nX9SSgDkypYidi4lgYP5O"
```

How it works:

1. Reads the public playlist via Spotify's embed page (`__NEXT_DATA__`) and anonymous API pagination (`/tracks` or `/items`) — no credentials.
2. Searches YouTube Music for each track (paced with backoff/retries to avoid rate limits).
3. Matches candidates by normalized title, artist, and closest duration (within 15s). Titles/artists are normalized for accents, punctuation, parentheses, and `feat.` suffixes.
4. Skips weak matches and lists them as misses.
5. Creates a private YouTube Music playlist (using your saved YT Music cookie) and adds matched video IDs in original order.

Example output:

```text
98/100 matched...
Playlist: https://music.youtube.com/playlist?list=PL...
Missed (2):
  - Je ne sais pas — Joyce Jonathan (3:37): ...
  - Iris — The Goo Goo Dolls (4:49): ...
Done: 98/100 matched
```

Notes:

- The playlist must be **public** (not secret/private) and contain normal tracks (local files and podcast episodes are skipped).
- Import writes to YouTube Music, so your YT Music cookie must be valid (`spb auth`).

---

## Configuration & files

| Path | Purpose |
| --- | --- |
| `~/.config/spb-player/cookie` | YouTube Music cookie header (`0600`) |
| `~/.config/spb-player/state.json` | Last opened playlist and selected track |
| `/tmp/spb-<pid>.sock` | Temporary `mpv` IPC socket |

Environment overrides:

| Variable | Purpose |
| --- | --- |
| `SPB_CONFIG_DIR` | Override config directory |
| `SPB_COOKIE_FILE` | Override cookie file path |
| `SPB_GOOG_AUTHUSER` | Google account index (`0`, `1`, `2`, ...) |
| `SPB_GOOG_PAGEID` | Brand account page ID (if using a brand account) |
| `SPB_YT_API_KEY` | Override InnerTube API key |
| `SPB_INSTALL_DIR` / `INSTALL_DIR` | Override install directory in scripts |

---

## Project layout

```text
spb-player/
├── cmd/spb/                 # CLI entrypoint (TUI, auth, import)
├── internal/
│   ├── player/              # mpv spawn, IPC socket, observe, event stream
│   ├── queue/               # queue state, navigation, replace/jump
│   ├── tui/                 # Bubble Tea model, views, styles, key/mouse/popups
│   ├── ytmusic/             # InnerTube search, playlists, parsing, browser auth
│   ├── spotify/             # Public playlist fetch (embed + anonymous API)
│   ├── importer/            # Spotify → YouTube Music matcher and uploader
│   ├── lyrics/              # LRCLIB fetch, LRC parser, escape-sequence sanitizer
│   └── state/               # Last-playlist session persistence
├── install.sh               # Linux / macOS installer
├── install.ps1              # Windows installer
├── go.mod
└── README.md
```

---

## Development

```bash
go test ./...
go run ./cmd/spb
```

Tests cover:

- `ytmusic`: search parser, playlist parsing, continuation tokens, cookie hashing, playlist durations (`fixedColumns`)
- `queue`: ordering, boundaries, replace/jump
- `tui`: fake player wiring, pause key, auto-advance on `end-file`
- `lyrics`: LRC parser and ANSI/control character sanitization
- `spotify`: playlist URL/URI/ID parsing

---

## Notes & troubleshooting

- `spb` is a work in progress. MPRIS, Last.fm, Discord Rich Presence, and offline audio caching are not implemented yet.
- `~/.config/mpv/mpv.conf` affects `mpv` behavior; if tracks fail to advance, check custom `idle`, `keep-open`, or `loop` settings. `spb` passes `--idle`, `--no-video`, `--keep-open=no`, `--cache=yes`, `--demuxer-readahead-secs=5`, and `--ytdl-format=bestaudio/best`.
- If playlists disappear, sign in to `music.youtube.com` in Firefox/LibreWolf again and run `spb auth` so the rotating `__Secure-*PSIDTS` cookie can refresh.
- If `spb import` reports `403 Forbidden` or timeouts, YouTube Music is rate-limiting anonymous searches; search retries use exponential backoff and imports pause between tracks.
