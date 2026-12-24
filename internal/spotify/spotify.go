package spotify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	embedBaseURL      = "https://open.spotify.com/embed/playlist/"
	openBaseURL       = "https://open.spotify.com/playlist/"
	openHomeURL       = "https://open.spotify.com/"
	webPlayerTokenURL = "https://open.spotify.com/get_access_token?reason=transport&productType=web_player"
	partnerAPIBase    = "https://api-partner.spotify.com/pathfinder/v1/query"
	apiBase           = "https://api.spotify.com/v1"
	spotifyUA         = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
)

var spotifyHTTPClient = &http.Client{Timeout: 30 * time.Second}

type Track struct {
	Title    string
	Artists  []string
	Duration time.Duration
}

func (t Track) Artist() string {
	return strings.Join(t.Artists, ", ")
}

func (t Track) DurationString() string {
	sec := int(t.Duration / time.Second)
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func configDir() (string, error) {
	if d := os.Getenv("SPB_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "spb-player"), nil
}

// ParsePlaylistID extracts a playlist ID from a Spotify URL, URI, or raw ID.
func ParsePlaylistID(link string) (string, error) {
	s := strings.Trim(strings.TrimSpace(link), `"'`)
	if s == "" {
		return "", errors.New("empty spotify link")
	}

	if strings.HasPrefix(s, "spotify:playlist:") {
		id := strings.TrimPrefix(s, "spotify:playlist:")
		if i := strings.IndexAny(id, "?#"); i >= 0 {
			id = id[:i]
		}
		if validID(id) {
			return id, nil
		}
		return "", fmt.Errorf("invalid spotify playlist id %q", id)
	}

	if u, err := url.Parse(s); err == nil && u.Host != "" {
		if !strings.Contains(strings.ToLower(u.Host), "spotify.com") {
			return "", fmt.Errorf("not a spotify link: %s", link)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i, p := range parts {
			if p == "playlist" && i+1 < len(parts) && validID(parts[i+1]) {
				return parts[i+1], nil
			}
		}
		return "", fmt.Errorf("no playlist id in %s", link)
	}

	if validID(s) {
		return s, nil
	}
	return "", fmt.Errorf("invalid spotify playlist link: %s", link)
}

func validID(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

type pqCandidate struct {
	Op   string
	Hash string
}

type pqCache struct {
	Candidates []pqCandidate `json:"candidates"`
	SavedAt    int64         `json:"saved_at"`
}

var (
	pqMu       sync.Mutex
	pqMemCache []pqCandidate
)

func pqCachePath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "spotify_pq.json"), nil
}

func loadPQCandidates() []pqCandidate {
	pqMu.Lock()
	if len(pqMemCache) > 0 {
		c := append([]pqCandidate(nil), pqMemCache...)
		pqMu.Unlock()
		return c
	}
	pqMu.Unlock()

	p, err := pqCachePath()
	if err != nil {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var cache pqCache
	if json.Unmarshal(b, &cache) != nil {
		return nil
	}
	if time.Since(time.Unix(cache.SavedAt, 0)) > 7*24*time.Hour {
		return nil
	}
	pqMu.Lock()
	pqMemCache = append([]pqCandidate(nil), cache.Candidates...)
	pqMu.Unlock()
	return cache.Candidates
}

func savePQCandidates(cands []pqCandidate) {
	if len(cands) == 0 {
		return
	}
	pqMu.Lock()
	pqMemCache = append([]pqCandidate(nil), cands...)
	pqMu.Unlock()

	p, err := pqCachePath()
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	b, err := json.MarshalIndent(pqCache{
		Candidates: cands,
		SavedAt:    time.Now().Unix(),
	}, "", "  ")
	if err == nil {
		_ = os.WriteFile(p, append(b, '\n'), 0o600)
	}
}

var (
	nextDataRe  = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__" type="application/json">(.*?)</script>`)
	scriptSrcRe = regexp.MustCompile(`(?:src|href)="([^"]+\.js[^"]*)"`)
	hashRe      = regexp.MustCompile(`["']?sha256Hash["']?\s*[:=]\s*["']([0-9a-f]{64})["']`)
)

// FetchPlaylist fetches a public Spotify playlist without any login.
// Uses embed for <100 tracks and Pathfinder GraphQL for 100+ tracks.
func FetchPlaylist(ctx context.Context, link string) (string, []Track, error) {
	id, err := ParsePlaylistID(link)
	if err != nil {
		return "", nil, err
	}

	embedTitle, embedTracks, embedErr := fetchEmbed(ctx, id)

	// If embed returned fewer than 100 tracks, it's the whole playlist.
	if embedErr == nil && len(embedTracks) > 0 && len(embedTracks) < 100 {
		return embedTitle, embedTracks, nil
	}

	// Large playlist: try Pathfinder GraphQL pagination (loads all tracks past 100).
	if title, tracks, perr := fetchPathfinderPlaylist(ctx, id); perr == nil && len(tracks) > 0 {
		if len(tracks) >= len(embedTracks) {
			if title == "" {
				title = embedTitle
			}
			return title, tracks, nil
		}
	}

	// Fallback: anonymous Web API pagination.
	if tok, terr := fetchAnonymousToken(ctx, webPlayerTokenURL); terr == nil {
		apiTitle, apiTracks, aerr := fetchAPI(ctx, id, tok)
		if aerr == nil && len(apiTracks) > len(embedTracks) {
			if apiTitle != "" {
				embedTitle = apiTitle
			}
			return embedTitle, apiTracks, nil
		}
	}

	if embedErr != nil {
		return "", nil, fmt.Errorf("spotify fetch: %v", embedErr)
	}
	if len(embedTracks) == 0 {
		return embedTitle, nil, errors.New("spotify: no tracks found")
	}
	return embedTitle, embedTracks, nil
}

func fetchPathfinderPlaylist(ctx context.Context, id string) (string, []Track, error) {
	token, err := fetchAnonymousToken(ctx, webPlayerTokenURL)
	if err != nil {
		return "", nil, err
	}

	tryCandidate := func(c pqCandidate) (string, []Track, int, bool) {
		body, status, err := doPathfinder(ctx, token, c.Op, c.Hash, id, 0, 100)
		if err != nil || status != http.StatusOK {
			return "", nil, 0, false
		}
		title, tracks, total, err := parsePathfinder(body)
		if err != nil || len(tracks) == 0 {
			return "", nil, 0, false
		}
		return title, tracks, total, true
	}

	cands := loadPQCandidates()
	var winner pqCandidate
	var title string
	var firstTracks []Track
	var total int
	found := false

	for _, c := range cands {
		if t, tr, tot, ok := tryCandidate(c); ok {
			winner = c
			title = t
			firstTracks = tr
			total = tot
			found = true
			break
		}
	}

	if !found {
		discovered := discoverPQCandidates(ctx)
		for _, c := range discovered {
			if t, tr, tot, ok := tryCandidate(c); ok {
				winner = c
				title = t
				firstTracks = tr
				total = tot
				found = true
				savePQCandidates([]pqCandidate{c})
				break
			}
		}
	}

	if !found {
		return "", nil, errors.New("pathfinder: no working persisted query")
	}

	all := append([]Track(nil), firstTracks...)
	if total > 0 && len(all) >= total {
		return title, all, nil
	}
	if len(firstTracks) < 100 {
		return title, all, nil
	}

	offset := 100
	for offset < 20000 {
		if total > 0 && offset >= total {
			break
		}
		body, status, err := doPathfinder(ctx, token, winner.Op, winner.Hash, id, offset, 100)
		if err != nil || status != http.StatusOK {
			break
		}
		_, pageTracks, pageTotal, err := parsePathfinder(body)
		if err != nil || len(pageTracks) == 0 {
			break
		}
		if pageTotal > 0 {
			total = pageTotal
		}
		all = append(all, pageTracks...)
		if total > 0 && len(all) >= total {
			break
		}
		if len(pageTracks) < 100 {
			break
		}
		offset += 100
	}
	return title, all, nil
}

func doPathfinder(ctx context.Context, token, op, hash, playlistID string, offset, limit int) ([]byte, int, error) {
	variables := fmt.Sprintf(`{"uri":"spotify:playlist:%s","offset":%d,"limit":%d}`, playlistID, offset, limit)
	extensions := fmt.Sprintf(`{"persistedQuery":{"version":1,"sha256Hash":"%s"}}`, hash)
	u := partnerAPIBase + "?operationName=" + url.QueryEscape(op) +
		"&variables=" + url.QueryEscape(variables) +
		"&extensions=" + url.QueryEscape(extensions)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", spotifyUA)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("app-platform", "WebPlayer")
	req.Header.Set("Origin", "https://open.spotify.com")
	req.Header.Set("Referer", "https://open.spotify.com/")

	resp, err := spotifyHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		return b, resp.StatusCode, fmt.Errorf("pathfinder: %s", resp.Status)
	}
	return b, resp.StatusCode, nil
}

func parsePathfinder(data []byte) (title string, tracks []Track, total int, err error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return "", nil, 0, err
	}

	var playlist map[string]any
	var walk func(any)
	walk = func(v any) {
		if playlist != nil {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			if p, ok := x["playlistV2"].(map[string]any); ok {
				playlist = p
				return
			}
			if p, ok := x["playlist"].(map[string]any); ok {
				if _, ok := p["content"]; ok {
					playlist = p
					return
				}
				if _, ok := p["tracks"]; ok {
					playlist = p
					return
				}
			}
			for _, val := range x {
				walk(val)
			}
		case []any:
			for _, val := range x {
				walk(val)
			}
		}
	}
	walk(root)
	if playlist == nil {
		return "", nil, 0, errors.New("pathfinder: no playlist in response")
	}
	if n, ok := playlist["name"].(string); ok {
		title = n
	}
	content := playlist["content"]
	if content == nil {
		content = playlist["tracks"]
	}
	cm, ok := content.(map[string]any)
	if !ok {
		return title, nil, 0, errors.New("pathfinder: no content")
	}
	if tc, ok := cm["totalCount"].(float64); ok {
		total = int(tc)
	}

	items, _ := cm["items"].([]any)
	for _, it := range items {
		im, ok := it.(map[string]any)
		if !ok {
			continue
		}
		tr := im
		if sub, ok := im["item"].(map[string]any); ok {
			tr = sub
		} else if sub, ok := im["track"].(map[string]any); ok {
			tr = sub
		}
		if tr == nil {
			continue
		}
		if tn, ok := tr["__typename"].(string); ok && strings.EqualFold(tn, "Episode") {
			continue
		}
		name, _ := tr["name"].(string)
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		durMS := 0
		if td, ok := tr["trackDuration"].(map[string]any); ok {
			if v, ok := td["totalMilliseconds"].(float64); ok {
				durMS = int(v)
			}
		} else if d, ok := tr["duration"].(map[string]any); ok {
			if v, ok := d["totalMilliseconds"].(float64); ok {
				durMS = int(v)
			}
		} else if v, ok := tr["duration_ms"].(float64); ok {
			durMS = int(v)
		}
		if durMS <= 0 {
			continue
		}
		var artists []string
		if am, ok := tr["artists"].(map[string]any); ok {
			if aitems, ok := am["items"].([]any); ok {
				for _, ai := range aitems {
					aim, ok := ai.(map[string]any)
					if !ok {
						continue
					}
					if prof, ok := aim["profile"].(map[string]any); ok {
						if an, ok := prof["name"].(string); ok && an != "" {
							artists = append(artists, an)
							continue
						}
					}
					if an, ok := aim["name"].(string); ok && an != "" {
						artists = append(artists, an)
					}
				}
			}
		} else if alist, ok := tr["artists"].([]any); ok {
			for _, ai := range alist {
				if aim, ok := ai.(map[string]any); ok {
					if an, ok := aim["name"].(string); ok && an != "" {
						artists = append(artists, an)
					}
				}
			}
		}
		tracks = append(tracks, Track{
			Title:    name,
			Artists:  artists,
			Duration: time.Duration(durMS) * time.Millisecond,
		})
	}
	return title, tracks, total, nil
}

func discoverPQCandidates(ctx context.Context) []pqCandidate {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, openHomeURL, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", spotifyUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := spotifyHTTPClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	html, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))

	var candidates []pqCandidate
	seenCand := map[string]bool{}
	var genericHashes []string
	seenHash := map[string]bool{}

	scanBody := func(b []byte) {
		matches := hashRe.FindAllSubmatchIndex(b, -1)
		for _, m := range matches {
			if len(m) < 4 {
				continue
			}
			hash := string(b[m[2]:m[3]])
			start := m[0] - 600
			if start < 0 {
				start = 0
			}
			end := m[1] + 600
			if end > len(b) {
				end = len(b)
			}
			window := string(b[start:end])
			for _, op := range []string{"fetchPlaylist", "playlistV2", "queryPlaylist"} {
				if strings.Contains(window, op) {
					key := op + ":" + hash
					if !seenCand[key] {
						seenCand[key] = true
						candidates = append(candidates, pqCandidate{Op: op, Hash: hash})
					}
				}
			}
			if !seenHash[hash] && len(genericHashes) < 16 {
				seenHash[hash] = true
				genericHashes = append(genericHashes, hash)
			}
		}
	}

	scanBody(html)

	if len(candidates) == 0 {
		var urls []string
		seenURL := map[string]bool{}
		for _, m := range scriptSrcRe.FindAllSubmatch(html, -1) {
			if len(m) != 2 {
				continue
			}
			u := string(m[1])
			if strings.HasPrefix(u, "/") {
				u = "https://open.spotify.com" + u
			}
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				continue
			}
			low := strings.ToLower(u)
			if strings.Contains(low, "web-player") || strings.Contains(low, "vendor") || strings.Contains(low, "xpui") || strings.Contains(low, ".js") {
				if !seenURL[u] {
					seenURL[u] = true
					urls = append(urls, u)
				}
			}
		}
		if len(urls) > 12 {
			urls = urls[:12]
		}

		var wg sync.WaitGroup
		var mu sync.Mutex
		sem := make(chan struct{}, 6)
		for _, u := range urls {
			wg.Add(1)
			go func(u string) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
				if err != nil {
					return
				}
				r.Header.Set("User-Agent", spotifyUA)
				resp, err := spotifyHTTPClient.Do(r)
				if err != nil {
					return
				}
				defer resp.Body.Close()
				if resp.StatusCode != http.StatusOK {
					return
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
				mu.Lock()
				scanBody(body)
				mu.Unlock()
			}(u)
		}
		wg.Wait()
	}

	for _, h := range genericHashes {
		for _, op := range []string{"fetchPlaylist", "playlistV2"} {
			key := op + ":" + h
			if !seenCand[key] {
				seenCand[key] = true
				candidates = append(candidates, pqCandidate{Op: op, Hash: h})
			}
		}
	}
	return candidates
}

func fetchEmbed(ctx context.Context, id string) (title string, tracks []Track, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, embedBaseURL+id, nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", spotifyUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Referer", openBaseURL+id)

	resp, err := spotifyHTTPClient.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("spotify embed: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", nil, err
	}

	m := nextDataRe.FindSubmatch(b)
	if len(m) != 2 {
		return "", nil, errors.New("spotify embed: __NEXT_DATA__ not found")
	}

	var root any
	if err := json.Unmarshal(m[1], &root); err != nil {
		return "", nil, err
	}

	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if tl, ok := x["trackList"].([]any); ok && len(tl) > 0 && len(tracks) == 0 {
				if n, ok := x["name"].(string); ok && n != "" && title == "" {
					title = n
				} else if n, ok := x["title"].(string); ok && n != "" && title == "" {
					title = n
				}
				for _, item := range tl {
					if tr, ok := parseEmbedTrack(item); ok {
						tracks = append(tracks, tr)
					}
				}
			}
			for _, val := range x {
				walk(val)
			}
		case []any:
			for _, val := range x {
				walk(val)
			}
		}
	}
	walk(root)

	if len(tracks) == 0 {
		return title, nil, errors.New("spotify embed: no tracks found")
	}
	return title, tracks, nil
}

func parseEmbedTrack(raw any) (Track, bool) {
	m, ok := raw.(map[string]any)
	if !ok {
		return Track{}, false
	}
	title, _ := m["title"].(string)
	if title == "" {
		title, _ = m["name"].(string)
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return Track{}, false
	}

	subtitle, _ := m["subtitle"].(string)
	var artists []string
	for _, a := range strings.Split(subtitle, ",") {
		a = strings.TrimSpace(a)
		if a != "" {
			artists = append(artists, a)
		}
	}

	durMS := 0
	if d, ok := m["duration"].(float64); ok {
		durMS = int(d)
	} else if d, ok := m["duration_ms"].(float64); ok {
		durMS = int(d)
	}
	if durMS <= 0 {
		return Track{}, false
	}

	return Track{
		Title:    title,
		Artists:  artists,
		Duration: time.Duration(durMS) * time.Millisecond,
	}, true
}

func fetchAnonymousToken(ctx context.Context, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", spotifyUA)
	req.Header.Set("Referer", "https://open.spotify.com/")
	req.Header.Set("Origin", "https://open.spotify.com")

	resp, err := spotifyHTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("spotify token: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var tr struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(b, &tr); err != nil {
		return "", err
	}
	if tr.AccessToken == "" {
		return "", errors.New("spotify token: empty accessToken")
	}
	return tr.AccessToken, nil
}

type apiPage struct {
	Next  string `json:"next"`
	Total int    `json:"total"`
	Items []struct {
		Track *struct {
			Name       string `json:"name"`
			Type       string `json:"type"`
			DurationMS int    `json:"duration_ms"`
			Artists    []struct {
				Name string `json:"name"`
			} `json:"artists"`
		} `json:"track"`
		Item *struct {
			Name       string `json:"name"`
			Type       string `json:"type"`
			DurationMS int    `json:"duration_ms"`
			Artists    []struct {
				Name string `json:"name"`
			} `json:"artists"`
		} `json:"item"`
	} `json:"items"`
}

func fetchAPI(ctx context.Context, id, token string) (string, []Track, error) {
	title := ""

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiBase+"/playlists/"+url.PathEscape(id)+"?fields=name", nil)
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", spotifyUA)
		if resp, err := spotifyHTTPClient.Do(req); err == nil {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var r struct {
					Name string `json:"name"`
				}
				if json.Unmarshal(b, &r) == nil {
					title = r.Name
				}
			}
		}
	}

	offset := 0
	endpoint := "/items"
	next := apiBase + "/playlists/" + url.PathEscape(id) + "/items?limit=100&offset=0"
	total := 0
	var out []Track

	for next != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return title, out, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("User-Agent", spotifyUA)
		resp, err := spotifyHTTPClient.Do(req)
		if err != nil {
			if len(out) > 0 {
				break
			}
			return title, out, err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			if len(out) > 0 {
				break
			}
			return title, out, fmt.Errorf("spotify api: %s", resp.Status)
		}

		var page apiPage
		if err := json.Unmarshal(b, &page); err != nil {
			if len(out) > 0 {
				break
			}
			return title, out, err
		}

		for _, it := range page.Items {
			raw := it.Item
			if raw == nil {
				raw = it.Track
			}
			if raw == nil || raw.Name == "" || raw.DurationMS <= 0 {
				continue
			}
			if raw.Type != "" && raw.Type != "track" {
				continue
			}
			artists := make([]string, 0, len(raw.Artists))
			for _, a := range raw.Artists {
				if a.Name != "" {
					artists = append(artists, a.Name)
				}
			}
			out = append(out, Track{
				Title:    raw.Name,
				Artists:  artists,
				Duration: time.Duration(raw.DurationMS) * time.Millisecond,
			})
		}

		if page.Total > 0 {
			total = page.Total
		}
		offset += len(page.Items)

		if page.Next != "" {
			next = page.Next
		} else if len(page.Items) == 100 && (total == 0 || offset < total) {
			next = apiBase + "/playlists/" + url.PathEscape(id) + endpoint + fmt.Sprintf("?limit=100&offset=%d", offset)
		} else {
			next = ""
		}
	}
	return title, out, nil
}
