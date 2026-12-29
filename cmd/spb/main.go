package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/msakhraoui/spb-player/internal/importer"
	"github.com/msakhraoui/spb-player/internal/player"
	"github.com/msakhraoui/spb-player/internal/queue"
	"github.com/msakhraoui/spb-player/internal/tui"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

type profProbe struct {
	p        ytmusic.BrowserProfile
	hasYT    bool
	accounts []ytmusic.AccountCandidate
}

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

func ensureCookie() {
	if _, err := ytmusic.LoadCookie(); err == nil {
		return
	}
	pref := ytmusic.LoadPreferredBrowser()
	if pref == "" || pref == "manual" {
		return
	}
	if cookie, _, err := ytmusic.BrowserCookieFor(pref); err == nil {
		_ = ytmusic.SaveCookie(cookie)
	}
}

func probeProfiles(cands []ytmusic.BrowserProfile) []profProbe {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	res := make([]profProbe, len(cands))
	var wg sync.WaitGroup
	for i, p := range cands {
		wg.Add(1)
		go func(idx int, prof ytmusic.BrowserProfile) {
			defer wg.Done()
			pr := profProbe{p: prof}
			if _, _, err := ytmusic.BrowserCookieFor(prof.Key()); err == nil {
				pr.hasYT = true
				pr.accounts = ytmusic.ListAccountsForProfile(ctx, prof)
			}
			res[idx] = pr
		}(i, p)
	}
	wg.Wait()
	return res
}

func chooseAccountFromList(in *bufio.Reader, cands []ytmusic.AccountCandidate) (string, string) {
	if len(cands) == 0 {
		fmt.Print("Could not detect Google accounts. Enter X-Goog-AuthUser [0]: ")
		line, _ := in.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			line = "0"
		}
		return line, ""
	}
	if len(cands) == 1 {
		c := cands[0]
		label := c.Email
		if label == "" {
			label = c.Name
		}
		fmt.Printf("\nDetected account: [authuser %s] %s\n", c.AuthUser, label)
		fmt.Print("Press Enter to use it, or type another X-Goog-AuthUser [0-5]: ")
		line, _ := in.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			return c.AuthUser, c.Email
		}
		if n, err := strconv.Atoi(line); err == nil {
			return strconv.Itoa(n), ""
		}
		return c.AuthUser, c.Email
	}

	fmt.Println("\nChoose Google account for this browser profile:")
	for i, c := range cands {
		label := c.Email
		if label == "" {
			label = c.Name
		}
		if c.Name != "" && c.Name != c.Email && c.Email != "" {
			label += " (" + c.Name + ")"
		}
		fmt.Printf("  %2d) [authuser %s] %s\n", i+1, c.AuthUser, label)
	}
	fmt.Printf("  %2d) Enter X-Goog-AuthUser manually\n", len(cands)+1)
	fmt.Print("Choice [1]: ")
	line, _ := in.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		line = "1"
	}
	idx, err := strconv.Atoi(line)
	if err == nil && idx == len(cands)+1 {
		fmt.Print("X-Goog-AuthUser [0]: ")
		al, _ := in.ReadString('\n')
		al = strings.TrimSpace(al)
		if al == "" {
			al = "0"
		}
		return al, ""
	}
	if err != nil || idx < 1 || idx > len(cands) {
		fmt.Fprintf(os.Stderr, "Invalid account choice %q; using first account.\n", line)
		idx = 1
	}
	c := cands[idx-1]
	return c.AuthUser, c.Email
}

func runAuth(args []string) {
	in := bufio.NewReader(os.Stdin)
	saved := false

	if len(args) > 0 {
		arg := args[0]
		if st, err := os.Stat(arg); err == nil && !st.IsDir() {
			b, err := os.ReadFile(arg)
			if err != nil {
				log.Fatalf("read cookie file: %v", err)
			}
			if err := ytmusic.SaveCookie(string(b)); err != nil {
				log.Fatal(err)
			}
			_ = ytmusic.SavePreferredBrowser("manual")
			saved = true
		} else {
			cookie, src, err := ytmusic.BrowserCookieFor(arg)
			if err != nil {
				log.Fatalf("could not read cookie from %q: %v", arg, err)
			}
			if err := ytmusic.SaveCookie(cookie); err != nil {
				log.Fatal(err)
			}
			_ = ytmusic.SavePreferredBrowser(arg)
			fmt.Printf("Saved YouTube Music cookie from %s\n", src)
			saved = true
		}
	} else {
		browsers := ytmusic.SupportedBrowsers()
		profiles := ytmusic.ListBrowserProfiles()

		byBrowser := map[string][]ytmusic.BrowserProfile{}
		for _, p := range profiles {
			byBrowser[p.BrowserID] = append(byBrowser[p.BrowserID], p)
		}

		fmt.Println("Choose the browser you're signed into music.youtube.com with:")
		for i, b := range browsers {
			n := len(byBrowser[b.ID])
			tag := "not found"
			if n > 0 {
				tag = fmt.Sprintf("%d profile(s)", n)
			}
			fmt.Printf("  %2d) %-15s [%s]\n", i+1, b.Name, tag)
		}
		fmt.Printf("  %2d) Paste cookie manually\n", len(browsers)+1)
		fmt.Print("Choice [1]: ")
		line, _ := in.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			line = "1"
		}

		if n, err := strconv.Atoi(line); err == nil {
			if n == len(browsers)+1 {
				// manual paste below
			} else if n >= 1 && n <= len(browsers) {
				b := browsers[n-1]
				cands := byBrowser[b.ID]
				if len(cands) == 0 {
					fmt.Fprintf(os.Stderr, "No %s profile with cookies found.\n", b.Name)
					os.Exit(1)
				}

				probes := probeProfiles(cands)
				var chosenProbe profProbe

				if len(probes) == 1 {
					chosenProbe = probes[0]
					if !chosenProbe.hasYT {
						fmt.Fprintf(os.Stderr, "%s has no youtube.com cookies.\n", chosenProbe.p.DisplayName())
						os.Exit(1)
					}
				} else {
					fmt.Printf("\nChoose %s profile:\n", b.Name)
					for i, pr := range probes {
						var labels []string
						for _, a := range pr.accounts {
							if a.Email != "" {
								labels = append(labels, a.Email)
							} else if a.Name != "" {
								labels = append(labels, a.Name)
							}
						}
						tag := ""
						if !pr.hasYT {
							tag = " [no youtube cookies]"
						} else if len(labels) > 0 {
							tag = " — " + strings.Join(labels, ", ")
						}
						fmt.Printf("  %2d) %s%s\n", i+1, pr.p.DisplayName(), tag)
					}
					fmt.Print("Choice [1]: ")
					pl, _ := in.ReadString('\n')
					pl = strings.TrimSpace(pl)
					if pl == "" {
						pl = "1"
					}
					idx, err := strconv.Atoi(pl)
					if err != nil || idx < 1 || idx > len(probes) {
						fmt.Fprintf(os.Stderr, "Invalid profile choice %q\n", pl)
						os.Exit(1)
					}
					chosenProbe = probes[idx-1]
					if !chosenProbe.hasYT {
						fmt.Fprintf(os.Stderr, "%s has no youtube.com cookies.\n", chosenProbe.p.DisplayName())
						os.Exit(1)
					}
				}

				cookie, src, err := ytmusic.BrowserCookieFor(chosenProbe.p.Key())
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error reading %s: %v\n", chosenProbe.p.BrowserName, err)
					fmt.Fprintln(os.Stderr, "Existing saved cookie was NOT changed.")
					os.Exit(1)
				}
				if err := ytmusic.SaveCookie(cookie); err != nil {
					log.Fatal(err)
				}
				if err := ytmusic.SavePreferredBrowser(chosenProbe.p.Key()); err != nil {
					log.Printf("warning: save preferred browser: %v", err)
				}
				authUser, email := chooseAccountFromList(in, chosenProbe.accounts)
				_ = ytmusic.SavePreferredAuthUser(authUser)
				if email != "" && !strings.Contains(src, email) {
					src += " — " + email
				}
				fmt.Printf("Saved YouTube Music cookie from %s (authuser %s)\n", src, authUser)
				saved = true
			} else {
				fmt.Fprintf(os.Stderr, "Invalid choice %d\n", n)
				os.Exit(1)
			}
		} else {
			cookie, src, err := ytmusic.BrowserCookieFor(line)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error reading %q: %v\n", line, err)
				fmt.Fprintln(os.Stderr, "Existing saved cookie was NOT changed.")
				os.Exit(1)
			}
			if err := ytmusic.SaveCookie(cookie); err != nil {
				log.Fatal(err)
			}
			_ = ytmusic.SavePreferredBrowser(line)
			fmt.Printf("Saved YouTube Music cookie from %s\n", src)
			saved = true
		}
	}

	if !saved {
		fmt.Fprintln(os.Stdout, "Paste cookie header, then press Ctrl-D (Ctrl-Z Enter on Windows):")
		b, err := io.ReadAll(in)
		if err != nil {
			log.Fatalf("read cookie: %v", err)
		}
		if strings.TrimSpace(string(b)) == "" {
			fmt.Fprintln(os.Stderr, "No cookie provided; existing saved cookie was NOT changed.")
			os.Exit(1)
		}
		if err := ytmusic.SaveCookie(string(b)); err != nil {
			log.Fatal(err)
		}
		_ = ytmusic.SavePreferredBrowser("manual")
		cookie, _ := ytmusic.LoadCookie()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cands := ytmusic.AccountCandidates(ctx, cookie)
		cancel()
		authUser, email := chooseAccountFromList(in, cands)
		_ = ytmusic.SavePreferredAuthUser(authUser)
		if email != "" {
			fmt.Printf("Account: %s (authuser %s)\n", email, authUser)
		}
		saved = true
	}

	if saved {
		if path, err := ytmusic.CookiePath(); err == nil {
			fmt.Printf("Saved YouTube Music cookie to %s\n", path)
		}
		if au := ytmusic.LoadPreferredAuthUser(); au != "" {
			fmt.Printf("Saved authuser: %s\n", au)
		}
	}
}

func runImport(link string) {
	ensureCookie()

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
	ensureCookie()

	sock := filepath.Join(os.TempDir(), fmt.Sprintf("spb-%d.sock", os.Getpid()))
	p, err := player.New(sock)
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		_ = p.Close()
	}()

	if err := p.Observe(
		"pause",
		"time-pos",
		"duration",
		"playlist-pos",
		"path",
		"shuffle",
		"loop-file",
		"loop-playlist",
		"media-title",
	); err != nil {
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
		}
	}

	if _, err := tea.NewProgram(tui.New(p, &q)).Run(); err != nil {
		log.Print(err)
	}
}
