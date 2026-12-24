# spb-player

A terminal music player for YouTube Music in Go — search, browse playlists, play through `mpv`, follow synced lyrics, and import Spotify playlists.

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea) and [Lip Gloss](https://github.com/charmbracelet/lipgloss) for the TUI, with `mpv` as the audio backend over its JSON IPC socket.

---

## Features

- **Three-pane TUI** — Playlists · Tracks/Search · Queue/Lyrics
- **YouTube Music search** — search songs directly from the TUI with `/`
- **Playlist browsing** — reads your YouTube Music library using browser cookies
- **Browser auth** — picks up cookies from Firefox / LibreWolf automatically, no manual copy-paste
- **mpv backend** — idle `mpv` process controlled via Unix socket IPC, with property observation (`pause`, `time-pos`, `duration`)
- **Queue control** — play, pause, next, previous, jump to track, auto-advance on track end
- **Synced lyrics** — fetched from [LRCLIB](https://lrclib.net), highlight and auto-scroll with playback
- **Progress bar** — current position, duration, and play/pause indicator above the footer
- **Spotify playlist import** — matches Spotify tracks to YouTube Music and creates a private playlist
- **Pure Go SQLite** — reads browser cookie databases with `modernc.org/sqlite` (no CGO)
- **Persistent auth refresh** — refreshes rotating YouTube cookies from the browser when needed

---

## Requirements

- **Go 1.21+** (to build from source)
- **[mpv](https://mpv.io/)** — audio playback backend
- **[yt-dlp](https://github.com/yt-dlp/yt-dlp)** — required by mpv to resolve YouTube streams
- A logged-in **YouTube Music** session in Firefox or LibreWolf (or a cookie header)

Install dependencies:

```bash
# Debian / Ubuntu
sudo apt install mpv yt-dlp

# Arch
sudo pacman -S mpv yt-dlp

# Fedora
sudo dnf install mpv yt-dlp

# macOS
brew install mpv yt-dlp
```

---

## Install

### Build from source

```bash
git clone https://github.com/msakhraoui/spb-player
cd spb-player
go build -o spb ./cmd/spb
```

Move `spb` anywhere on your `PATH`:

```bash
mkdir -p ~/.local/bin
mv spb ~/.local/bin/
```

Or with `go install`:

```bash
go install github.com/msakhraoui/spb-player/cmd/spb@latest
```

### Installer script (Linux / macOS)

Once a release is published:

```bash
curl -fsSL https://raw.githubusercontent.com/msakhraoui/spb-player/main/install.sh | sh
```

Installs to `~/.local/bin/spb` by default. Override with `INSTALL_DIR=...`.

---

## Quickstart

### 1. Authenticate (one time)

Make sure you are logged into [music.youtube.com](https://music.youtube.com) in Firefox or LibreWolf, then:

```bash
spb auth
```

`spb` reads the cookie from your browser's SQLite database and saves it to:

```text
~/.config/spb-player/cookie
```

If no browser cookie is found, it asks you to paste a `Cookie` header value and stores it with `0600` permissions.

### 2. Launch

```bash
spb
```

Starts the empty TUI with your playlists loaded in the left pane and `mpv` idle in the background.

Or search straight away from the CLI:

```bash
spb "daft punk"
```

### 3. Navigate

| Key | Action |
| --- | --- |
| `ctrl+k` | Focus Playlists pane |
| `ctrl+j` | Focus Tracks / Search pane |
| `j` / `k` or `↓` / `↑` | Move selection |
| `Enter` | Open playlist / play selected track |
| `/` | Search YouTube Music |
| `Esc` | Clear search / close results |
| `p` | Pause / resume |
| `n` | Next track |
| `b` | Previous track |
| `r` | Toggle repeat: Off / All / One |
| `tab` | Switch right pane between Queue and Lyrics |
| `q` / `ctrl+c` | Quit |

Opening a playlist loads its tracks into the middle pane and replaces the queue, without starting playback until you press `Enter` on a track.

---

## Spotify playlist import

`spb import` converts a Spotify playlist into a private YouTube Music playlist.

### One-time Spotify setup (PKCE)

1. Create an app at [developer.spotify.com/dashboard](https://developer.spotify.com/dashboard).
2. Add redirect URI: `http://127.0.0.1:8888/callback`
3. Run:

```bash
spb auth spotify
```

Paste your **Client ID** (no secret required for PKCE) and authorize in the browser. The token is saved to `~/.config/spb-player/spotify_token.json`.

### Import

```bash
spb import "https://open.spotify.com/playlist/..."
```

What it does:

1. Reads the Spotify playlist title and tracks (handles pagination).
2. Searches YouTube Music for each track and picks the closest duration match.
3. Skips weak matches (more than 15 seconds off) and reports them as misses.
4. Creates a private YouTube Music playlist and adds matched tracks in order.
5. Prints the playlist URL and any missed tracks.

Example output:

```text
12/80 matched...
Playlist: https://music.youtube.com/playlist?list=PL...
Missed (2):
  - Some Track — Some Artist (3:21): no close duration match
Done: 78/80 matched
```

---

## Configuration & files

| Path | Purpose |
| --- | --- |
| `~/.config/spb-player/cookie` | YouTube Music cookie header (`0600`) |
| `~/.config/spb-player/spotify_token.json` | Spotify PKCE token (`0600`) |
| `/tmp/spb-<pid>.sock` | Temporary `mpv` IPC socket |

Environment overrides:

| Variable | Purpose |
| --- | --- |
| `SPB_CONFIG_DIR` | Override config directory |
| `SPB_COOKIE_FILE` | Override cookie file path |
| `SPB_GOOG_AUTHUSER` | Google account index (`0`, `1`, `2`, ...) |
| `SPB_GOOG_PAGEID` | Brand account page ID (when needed) |
| `SPB_YT_API_KEY` | Override InnerTube API key |
| `SPB_SPOTIFY_CLIENT_ID` | Spotify app client ID |
| `SPB_SPOTIFY_REDIRECT_URI` | Spotify PKCE redirect URI |

---

## Project layout

```text
spb-player/
├── cmd/spb/                 # CLI entrypoint (TUI, auth, import)
├── internal/
│   ├── player/              # mpv spawn, IPC socket, event stream
│   ├── queue/               # queue state and navigation
│   ├── tui/                 # Bubble Tea model, views, keymap
│   ├── ytmusic/             # InnerTube search, parsing, playlists, auth
│   ├── spotify/             # PKCE login and playlist API
│   ├── importer/            # Spotify → YouTube Music matcher and uploader
│   └── lyrics/              # LRCLIB fetch and LRC parser
├── install.sh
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

- `ytmusic`: search parser, playlist parsing, continuation tokens, cookie hashing
- `queue`: ordering, boundaries, replace/jump
- `tui`: fake player wiring, pause key, auto-advance on `end-file`
- `lyrics`: LRC parser
- `spotify`: playlist ID parsing

---

## Notes

- `spb` is a work in progress. MPRIS, Last.fm, Discord Rich Presence, session resume, and offline cache are not implemented yet.
- Your `~/.config/mpv/mpv.conf` affects `mpv` behavior; if tracks fail to advance, check custom `idle`, `keep-open`, or `loop` settings.
- If YouTube Music library endpoints return empty results, sign in to `music.youtube.com` in Firefox/LibreWolf again so the rotating cookie (`__Secure-*PSIDTS`) can refresh.
