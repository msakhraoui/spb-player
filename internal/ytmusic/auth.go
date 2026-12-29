package ytmusic

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	musicOrigin       = "https://music.youtube.com"
	authBaseURL       = musicOrigin + "/youtubei/v1"
	authUserAgent     = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
	authClientName    = "WEB_REMIX"
	authClientVersion = "1.20261216.01.00"
	authClientNum     = "67"
)

var (
	authHTTPClient = &http.Client{Timeout: 30 * time.Second}
	emailRe        = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
)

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

func CookiePath() (string, error) {
	if p := os.Getenv("SPB_COOKIE_FILE"); p != "" {
		return p, nil
	}
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cookie"), nil
}

func AuthUserPath() (string, error) {
	if p := os.Getenv("SPB_AUTHUSER_FILE"); p != "" {
		return p, nil
	}
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "authuser"), nil
}

func LoadPreferredAuthUser() string {
	p, err := AuthUserPath()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func SavePreferredAuthUser(u string) error {
	u = strings.TrimSpace(u)
	if u == "" {
		u = "0"
	}
	p, err := AuthUserPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(u+"\n"), 0o600)
}

func googAuthUser() string {
	if v := os.Getenv("SPB_GOOG_AUTHUSER"); v != "" {
		return v
	}
	if v := LoadPreferredAuthUser(); v != "" {
		return v
	}
	return "0"
}

func googPageID() string {
	return os.Getenv("SPB_GOOG_PAGEID")
}

func normalizeCookie(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 7 && strings.EqualFold(raw[:7], "cookie:") {
		raw = strings.TrimSpace(raw[7:])
	}
	if strings.HasPrefix(raw, "-H ") {
		if i := strings.Index(raw, "Cookie:"); i >= 0 {
			raw = strings.TrimSpace(raw[i+len("Cookie:"):])
		}
	}
	raw = strings.Trim(raw, `'"`)
	raw = strings.ReplaceAll(raw, "\r", "")
	raw = strings.ReplaceAll(raw, "\n", " ")
	return strings.TrimRight(strings.TrimSpace(raw), ";")
}

func cookieValue(cookie, name string) string {
	for _, part := range strings.Split(cookie, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		if strings.TrimSpace(kv[0]) == name {
			return strings.Trim(strings.TrimSpace(kv[1]), `"`)
		}
	}
	return ""
}

func sapisidFromCookie(cookie string) string {
	for _, key := range []string{"SAPISID", "__Secure-3PAPISID", "__Secure-1PAPISID"} {
		if v := cookieValue(cookie, key); v != "" {
			return v
		}
	}
	return ""
}

func BuildAuthorizationForOrigin(cookie, origin string, now time.Time) (string, error) {
	ts := now.Unix()
	var parts []string

	for _, p := range []struct {
		scheme string
		value  string
	}{
		{"SAPISIDHASH", cookieValue(cookie, "SAPISID")},
		{"SAPISID1PHASH", cookieValue(cookie, "__Secure-1PAPISID")},
		{"SAPISID3PHASH", cookieValue(cookie, "__Secure-3PAPISID")},
	} {
		if p.value == "" {
			continue
		}
		sum := sha1.Sum([]byte(fmt.Sprintf("%d %s %s", ts, p.value, origin)))
		parts = append(parts, fmt.Sprintf("%s %d_%x", p.scheme, ts, sum))
	}
	if len(parts) == 0 {
		return "", errors.New("cookie has no SAPISID / __Secure-*-PAPISID")
	}
	return strings.Join(parts, " "), nil
}

func BuildAuthorization(cookie string, now time.Time) (string, error) {
	return BuildAuthorizationForOrigin(cookie, musicOrigin, now)
}

func SaveCookie(raw string) error {
	cookie := normalizeCookie(raw)
	if sapisidFromCookie(cookie) == "" {
		return errors.New("cookie has no SAPISID or __Secure-3PAPISID")
	}
	path, err := CookiePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(cookie+"\n"), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func LoadCookie() (string, error) {
	path, err := CookiePath()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	cookie := normalizeCookie(string(b))
	if sapisidFromCookie(cookie) == "" {
		return "", errors.New("saved cookie has no SAPISID; re-copy from music.youtube.com")
	}
	return cookie, nil
}

var (
	apiKeyOnce sync.Once
	apiKeyVal  string
	apiKeyRe   = regexp.MustCompile(`"INNERTUBE_API_KEY":"([^"]+)"`)
)

func resolveAPIKey(ctx context.Context) string {
	if k := os.Getenv("SPB_YT_API_KEY"); k != "" {
		return k
	}
	apiKeyOnce.Do(func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, musicOrigin+"/", nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", authUserAgent)
		resp, err := authHTTPClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if m := apiKeyRe.FindSubmatch(b); len(m) == 2 {
			apiKeyVal = string(m[1])
		}
	})
	return apiKeyVal
}

func baseBody(extra map[string]any) map[string]any {
	m := map[string]any{
		"context": map[string]any{
			"client": map[string]any{
				"clientName":    authClientName,
				"clientVersion": authClientVersion,
				"hl":            "en",
			},
		},
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func newAuthRequestWithCookie(ctx context.Context, cookie, endpoint string, body any, authUser string) (*http.Request, error) {
	authHeader, err := BuildAuthorization(cookie, time.Now())
	if err != nil {
		return nil, err
	}

	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	u := authBaseURL + "/" + strings.TrimPrefix(endpoint, "/") + "?prettyPrint=false"
	if key := resolveAPIKey(ctx); key != "" {
		u += "&key=" + url.QueryEscape(key)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("X-Origin", musicOrigin)
	req.Header.Set("Origin", musicOrigin)
	req.Header.Set("Referer", musicOrigin+"/")
	req.Header.Set("User-Agent", authUserAgent)
	req.Header.Set("X-Youtube-Client-Name", authClientNum)
	req.Header.Set("X-Youtube-Client-Version", authClientVersion)
	req.Header.Set("X-Goog-AuthUser", authUser)
	if pid := googPageID(); pid != "" {
		req.Header.Set("X-Goog-PageId", pid)
	}
	return req, nil
}

func newAuthRequest(ctx context.Context, endpoint string, body any) (*http.Request, error) {
	cookie, err := LoadCookie()
	if err != nil {
		return nil, fmt.Errorf("load ytmusic cookie: %w", err)
	}
	return newAuthRequestWithCookie(ctx, cookie, endpoint, body, googAuthUser())
}

func postAuthed(ctx context.Context, endpoint string, body any) ([]byte, int, error) {
	req, err := newAuthRequest(ctx, endpoint, body)
	if err != nil {
		return nil, 0, err
	}
	resp, err := authHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return b, resp.StatusCode, fmt.Errorf("ytmusic %s: %s: %s", endpoint, resp.Status, authSnippet(b))
	}
	return b, resp.StatusCode, nil
}

func postWithCookie(ctx context.Context, cookie, endpoint string, body any, authUser string) ([]byte, int, error) {
	req, err := newAuthRequestWithCookie(ctx, cookie, endpoint, body, authUser)
	if err != nil {
		return nil, 0, err
	}
	resp, err := authHTTPClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return b, resp.StatusCode, fmt.Errorf("ytmusic %s: %s", endpoint, resp.Status)
	}
	return b, resp.StatusCode, nil
}

func extractEmailField(v any) string {
	var found string
	var walk func(any)
	walk = func(x any) {
		if found != "" {
			return
		}
		switch m := x.(type) {
		case map[string]any:
			if raw, ok := m["email"]; ok {
				switch e := raw.(type) {
				case string:
					if strings.Contains(e, "@") {
						found = e
						return
					}
				case map[string]any:
					txt := textFromRuns(e)
					if strings.Contains(txt, "@") {
						found = txt
						return
					}
				}
			}
			for _, val := range m {
				walk(val)
			}
		case []any:
			for _, val := range m {
				walk(val)
			}
		}
	}
	walk(v)
	return found
}

func extractEmailFromJSON(v any) string {
	if e := extractEmailField(v); e != "" {
		return e
	}
	var found string
	var walk func(any)
	walk = func(x any) {
		if found != "" {
			return
		}
		switch m := x.(type) {
		case map[string]any:
			for _, val := range m {
				walk(val)
			}
		case []any:
			for _, val := range m {
				walk(val)
			}
		case string:
			if match := emailRe.FindString(m); match != "" {
				found = match
			}
		}
	}
	walk(v)
	return found
}

func extractAccountNameFromJSON(v any) string {
	var found string
	var walk func(any)
	walk = func(x any) {
		if found != "" {
			return
		}
		switch m := x.(type) {
		case map[string]any:
			for _, k := range []string{"accountName", "displayName", "channelHandle"} {
				if raw, ok := m[k]; ok {
					if s, ok := raw.(string); ok && s != "" && !strings.Contains(s, "@") {
						found = s
						return
					}
					if mm, ok := raw.(map[string]any); ok {
						if txt := textFromRuns(mm); txt != "" && !strings.Contains(txt, "@") {
							found = txt
							return
						}
					}
				}
			}
			for _, val := range m {
				walk(val)
			}
		case []any:
			for _, val := range m {
				walk(val)
			}
		}
	}
	walk(v)
	return found
}

type AccountCandidate struct {
	AuthUser string
	Email    string
	Name     string
}

const listAccountsURL = "https://accounts.google.com/ListAccounts?gpsia=1&source=ChromiumBrowser&json=standard"

func ListGoogleAccounts(ctx context.Context, googleCookie string) []AccountCandidate {
	googleCookie = normalizeCookie(googleCookie)
	if googleCookie == "" {
		return nil
	}

	fetch := func(withAuth bool) ([]byte, int) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, listAccountsURL, nil)
		if err != nil {
			return nil, 0
		}
		req.Header.Set("User-Agent", authUserAgent)
		req.Header.Set("Cookie", googleCookie)
		req.Header.Set("Accept", "application/json,text/plain,*/*")
		req.Header.Set("X-Goog-AuthUser", "0")
		req.Header.Set("X-Origin", "https://accounts.google.com")
		req.Header.Set("Origin", "https://accounts.google.com")
		if withAuth {
			if h, err := BuildAuthorizationForOrigin(googleCookie, "https://accounts.google.com", time.Now()); err == nil {
				req.Header.Set("Authorization", h)
			}
		}
		resp, err := authHTTPClient.Do(req)
		if err != nil {
			return nil, 0
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		return b, resp.StatusCode
	}

	var body []byte
	var status int
	if sapisidFromCookie(googleCookie) != "" {
		body, status = fetch(true)
		if status != http.StatusOK || len(body) == 0 {
			body, status = fetch(false)
		}
	} else {
		body, status = fetch(false)
	}
	if status != http.StatusOK || len(body) == 0 {
		return nil
	}

	s := strings.TrimSpace(string(body))
	if strings.HasPrefix(s, ")]}'") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		} else {
			s = strings.TrimPrefix(s, ")]}'")
		}
	}

	var root any
	if json.Unmarshal([]byte(s), &root) != nil {
		return nil
	}

	seen := map[string]bool{}
	var out []AccountCandidate

	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			email, _ := x["email"].(string)
			if email == "" {
				if raw, ok := x["email"]; ok {
					if mm, ok := raw.(map[string]any); ok {
						email = textFromRuns(mm)
					}
				}
			}
			if email != "" && strings.Contains(email, "@") && !seen[strings.ToLower(email)] {
				seen[strings.ToLower(email)] = true
				idx := len(out)
				if f, ok := x["index"].(float64); ok {
					idx = int(f)
				} else if f, ok := x["authuser"].(float64); ok {
					idx = int(f)
				} else if u, ok := x["authuser"].(string); ok {
					if n, err := strconv.Atoi(u); err == nil {
						idx = n
					}
				}
				name, _ := x["displayName"].(string)
				if name == "" {
					name, _ = x["name"].(string)
				}
				out = append(out, AccountCandidate{
					AuthUser: strconv.Itoa(idx),
					Email:    email,
					Name:     name,
				})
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

	if len(out) == 0 {
		for i, m := range emailRe.FindAllString(string(body), -1) {
			key := strings.ToLower(m)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, AccountCandidate{AuthUser: strconv.Itoa(i), Email: m})
		}
	}

	sort.Slice(out, func(i, j int) bool {
		ai, _ := strconv.Atoi(out[i].AuthUser)
		aj, _ := strconv.Atoi(out[j].AuthUser)
		return ai < aj
	})
	return out
}

// AccountCandidates probes X-Goog-AuthUser 0..5 in parallel via account_menu.
func AccountCandidates(ctx context.Context, cookie string) []AccountCandidate {
	cookie = normalizeCookie(cookie)
	if sapisidFromCookie(cookie) == "" {
		return nil
	}
	body := baseBody(map[string]any{})

	const maxUsers = 6
	results := make([]*AccountCandidate, maxUsers)
	var wg sync.WaitGroup

	for i := 0; i < maxUsers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			u := strconv.Itoa(idx)
			reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			b, _, err := postWithCookie(reqCtx, cookie, "account/account_menu", body, u)
			if err != nil || len(b) == 0 {
				return
			}
			var root any
			if json.Unmarshal(b, &root) != nil {
				return
			}
			email := extractEmailFromJSON(root)
			name := extractAccountNameFromJSON(root)
			if email == "" && strings.Contains(name, "@") {
				email = name
				name = ""
			}
			if email == "" && name == "" {
				return
			}
			results[idx] = &AccountCandidate{AuthUser: u, Email: email, Name: name}
		}(i)
	}
	wg.Wait()

	seen := map[string]bool{}
	var out []AccountCandidate
	for _, r := range results {
		if r == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(r.Email))
		if key == "" {
			key = "authuser:" + r.AuthUser
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		ai, ei := strconv.Atoi(out[i].AuthUser)
		aj, ej := strconv.Atoi(out[j].AuthUser)
		if ei == nil && ej == nil && ai != aj {
			return ai < aj
		}
		return out[i].Email < out[j].Email
	})
	return out
}

// ListAccountsForProfile merges accounts from accounts.google.com and account_menu.
func ListAccountsForProfile(ctx context.Context, p BrowserProfile) []AccountCandidate {
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		byEmail = map[string]AccountCandidate{}
	)
	add := func(list []AccountCandidate) {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range list {
			key := strings.ToLower(strings.TrimSpace(c.Email))
			if key == "" {
				key = "authuser:" + c.AuthUser
			}
			prev, exists := byEmail[key]
			if !exists {
				byEmail[key] = c
				continue
			}
			if prev.Email == "" && c.Email != "" {
				byEmail[key] = c
			} else if prev.AuthUser == "" && c.AuthUser != "" {
				prev.AuthUser = c.AuthUser
				byEmail[key] = prev
			}
		}
	}

	if gc, err := ProfileGoogleCookie(p); err == nil && gc != "" {
		wg.Add(1)
		go func(cookie string) {
			defer wg.Done()
			add(ListGoogleAccounts(ctx, cookie))
		}(gc)
	}
	if yc, _, err := BrowserCookieFor(p.Key()); err == nil && yc != "" {
		wg.Add(1)
		go func(cookie string) {
			defer wg.Done()
			add(AccountCandidates(ctx, cookie))
		}(yc)
	}
	wg.Wait()

	out := make([]AccountCandidate, 0, len(byEmail))
	for _, c := range byEmail {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		ai, ei := strconv.Atoi(out[i].AuthUser)
		aj, ej := strconv.Atoi(out[j].AuthUser)
		if ei == nil && ej == nil && ai != aj {
			return ai < aj
		}
		return out[i].Email < out[j].Email
	})
	return out
}

func AccountEmail(ctx context.Context, cookie string) string {
	if cands := AccountCandidates(ctx, cookie); len(cands) > 0 {
		return cands[0].Email
	}
	return ""
}

func authSnippet(b []byte) string {
	var root map[string]any
	if json.Unmarshal(b, &root) == nil {
		if e, ok := root["error"].(map[string]any); ok {
			code := ""
			if f, ok := e["code"].(float64); ok {
				code = strconv.Itoa(int(f))
			}
			st, _ := e["status"].(string)
			msg, _ := e["message"].(string)
			parts := make([]string, 0, 3)
			if code != "" {
				parts = append(parts, "code="+code)
			}
			if st != "" {
				parts = append(parts, "status="+st)
			}
			if msg != "" {
				parts = append(parts, "message="+msg)
			}
			if len(parts) > 0 {
				return strings.Join(parts, " ")
			}
		}
		if s, ok := root["status"].(string); ok && s != "" {
			return "status=" + s
		}
	}
	s := strings.TrimSpace(string(b))
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

func CreatePlaylist(ctx context.Context, title string, videoIDs []string) (string, error) {
	if strings.TrimSpace(title) == "" {
		title = "Imported Playlist"
	}
	body := baseBody(map[string]any{
		"title":         title,
		"description":   "",
		"privacyStatus": "PRIVATE",
	})
	b, _, err := postAuthed(ctx, "playlist/create", body)
	if err != nil {
		return "", err
	}

	var resp struct {
		PlaylistID string `json:"playlistId"`
	}
	_ = json.Unmarshal(b, &resp)
	id := resp.PlaylistID
	if id == "" {
		id = findPlaylistID(b)
	}
	if id == "" {
		return "", fmt.Errorf("playlist/create: no playlistId: %s", authSnippet(b))
	}

	if len(videoIDs) > 0 {
		if err := AddToPlaylist(ctx, id, videoIDs); err != nil {
			return id, err
		}
	}
	return id, nil
}

func findPlaylistID(data []byte) string {
	var root any
	if json.Unmarshal(data, &root) != nil {
		return ""
	}
	var walk func(any) string
	walk = func(v any) string {
		switch x := v.(type) {
		case map[string]any:
			if id, ok := x["playlistId"].(string); ok && id != "" {
				return id
			}
			for _, val := range x {
				if id := walk(val); id != "" {
					return id
				}
			}
		case []any:
			for _, val := range x {
				if id := walk(val); id != "" {
					return id
				}
			}
		}
		return ""
	}
	return walk(root)
}

func likeVideo(ctx context.Context, videoID string) error {
	body := baseBody(map[string]any{
		"target": map[string]any{"videoId": videoID},
	})
	b, _, err := postAuthed(ctx, "like/like", body)
	if err != nil {
		return err
	}
	var root map[string]any
	if json.Unmarshal(b, &root) == nil {
		if e, ok := root["error"]; ok && e != nil {
			return fmt.Errorf("like/like failed: %s", authSnippet(b))
		}
	}
	return nil
}

func AddToPlaylist(ctx context.Context, playlistID string, videoIDs []string) error {
	id := strings.TrimPrefix(strings.TrimSpace(playlistID), "VL")

	// Liked Music cannot be edited via browse/edit_playlist.
	if id == "LM" {
		for _, vid := range videoIDs {
			if vid == "" {
				continue
			}
			if err := likeVideo(ctx, vid); err != nil {
				return err
			}
		}
		return nil
	}

	const batchSize = 50

	for start := 0; start < len(videoIDs); start += batchSize {
		end := start + batchSize
		if end > len(videoIDs) {
			end = len(videoIDs)
		}

		actions := make([]map[string]any, 0, end-start)
		for _, vid := range videoIDs[start:end] {
			if vid == "" {
				continue
			}
			actions = append(actions, map[string]any{
				"action":       "ACTION_ADD_VIDEO",
				"addedVideoId": vid,
			})
		}
		if len(actions) == 0 {
			continue
		}

		body := baseBody(map[string]any{
			"playlistId": id,
			"actions":    actions,
		})

		var lastErr error
		for attempt := 0; attempt < 5; attempt++ {
			b, status, err := postAuthed(ctx, "browse/edit_playlist", body)
			if err == nil {
				if !editSucceeded(b) {
					return fmt.Errorf("browse/edit_playlist failed (playlist %s): %s", id, authSnippet(b))
				}
				lastErr = nil
				break
			}
			lastErr = err
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if attempt < 4 && (status == http.StatusBadRequest || status == http.StatusConflict) && isPrecondition(b) {
				time.Sleep(time.Second << attempt)
				continue
			}
			return err
		}
		if lastErr != nil {
			return lastErr
		}
	}
	return nil
}

func isPrecondition(b []byte) bool {
	s := strings.ToLower(string(b))
	return strings.Contains(s, "precondition") || strings.Contains(s, "failed_precondition")
}

func editSucceeded(b []byte) bool {
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return false
	}
	if e, ok := root["error"]; ok && e != nil {
		return false
	}
	if s, ok := root["status"].(string); ok && s != "" {
		return strings.Contains(strings.ToUpper(s), "SUCCEEDED")
	}
	// No top-level status: a 2xx response without an error object is success.
	if results, ok := root["playlistEditResults"].([]any); ok {
		for _, r := range results {
			if rm, ok := r.(map[string]any); ok {
				if s, ok := rm["status"].(string); ok && s != "" &&
					!strings.Contains(strings.ToUpper(s), "SUCCEEDED") {
					return false
				}
			}
		}
	}
	_, hasCtx := root["responseContext"]
	_, hasResults := root["playlistEditResults"]
	return hasCtx || hasResults
}
