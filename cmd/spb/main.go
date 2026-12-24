package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/msakhraoui/spb-player/internal/importer"
	"github.com/msakhraoui/spb-player/internal/player"
	"github.com/msakhraoui/spb-player/internal/queue"
	"github.com/msakhraoui/spb-player/internal/spotify"
	"github.com/msakhraoui/spb-player/internal/tui"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

func main() {
	if len(os.Args) < 2 {
		runTUI("")
		return
	}

	switch os.Args[1] {
	case "auth":
		runAuth(os.Args[2:])
	case "import":
		if len(os.Args) < 3 {
			log.Fatal("usage: spb import <spotify-playlist-link>")
		}
		runImport(os.Args[2])
	default:
		runTUI(strings.Join(os.Args[1:], " "))
	}
}

func runAuth(args []string) {
	in := bufio.NewReader(os.Stdin)

	if len(args) > 0 && args[0] == "spotify" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := spotify.Login(ctx, in, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}

	saved := false
	if len(args) > 0 {
		b, err := os.ReadFile(args[0])
		if err != nil {
			log.Fatalf("read cookie file: %v", err)
		}
		if err := ytmusic.SaveCookie(string(b)); err != nil {
			log.Fatal(err)
		}
		saved = true
	} else {
		if cookie, err := ytmusic.BrowserCookie(); err == nil {
			if err := ytmusic.SaveCookie(cookie); err == nil {
				fmt.Println("Saved YouTube Music cookie from Firefox")
				saved = true
			}
		}
		if !saved {
			fmt.Fprintln(os.Stdout, "Paste cookie header, then press Ctrl-D:")
			b, err := io.ReadAll(in)
			if err != nil {
				log.Fatalf("read cookie: %v", err)
			}
			if err := ytmusic.SaveCookie(string(b)); err != nil {
				log.Fatal(err)
			}
			saved = true
		}
	}

	if saved {
		if path, err := ytmusic.CookiePath(); err == nil {
			fmt.Printf("Saved YouTube Music cookie to %s\n", path)
		}
	}

	if !spotify.HasToken() {
		fmt.Fprint(os.Stdout, "Also log in to Spotify for `spb import`? [y/N]: ")
		ans, _ := in.ReadString('\n')
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(ans)), "y") {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if err := spotify.Login(ctx, in, os.Stdout); err != nil {
				log.Print(err)
			}
		}
	}
}

func runImport(link string) {
	if cookie, err := ytmusic.BrowserCookie(); err == nil {
		_ = ytmusic.SaveCookie(cookie)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()

	res, err := importer.Import(ctx, link, func(done, total int) {
		fmt.Printf("\r%d/%d matched...", done, total)
	})
	fmt.Println()

	if res != nil && res.PlaylistURL != "" {
		fmt.Printf("Playlist: %s\n", res.PlaylistURL)
	}
	if res != nil && len(res.Misses) > 0 {
		fmt.Printf("Missed (%d):\n", len(res.Misses))
		for _, m := range res.Misses {
			fmt.Printf("  - %s — %s (%s): %s\n",
				m.Spotify.Title, m.Spotify.Artist(), m.Spotify.DurationString(), m.Reason)
		}
	}
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Done: %d/%d matched\n", len(res.Matched), res.Total)
}

func runTUI(query string) {
	// Pull fresh PSIDTS from Firefox/LibreWolf when available.
	if cookie, err := ytmusic.BrowserCookie(); err == nil {
		_ = ytmusic.SaveCookie(cookie)
	}

	sock := filepath.Join(os.TempDir(), fmt.Sprintf("spb-%d.sock", os.Getpid()))
	p, err := player.New(sock)
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		_ = p.Close()
	}()

	if err := p.Observe("pause", "time-pos", "duration"); err != nil {
		log.Print(err)
		return
	}

	var q queue.Queue

	if query != "" {
		searchCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		tracks, err := ytmusic.Search(searchCtx, query)
		cancel()
		if err != nil {
			log.Print(err)
		} else if len(tracks) == 0 {
			log.Printf("no results for %q", query)
		} else {
			q.Add(tracks...)
			if t, ok := q.Current(); ok {
				if err := p.Load(t.URL()); err != nil {
					log.Print(err)
					return
				}
			}
		}
	}

	if _, err := tea.NewProgram(tui.New(p, &q)).Run(); err != nil {
		log.Print(err)
	}
}
