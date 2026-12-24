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

var authHTTPClient = &http.Client{Timeout: 30 * time.Second}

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

// CookiePath returns $SPB_COOKIE_FILE or ~/.config/spb-player/cookie.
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

func googAuthUser() string {
	if v := os.Getenv("SPB_GOOG_AUTHUSER"); v != "" {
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

// BuildAuthorization builds the multi-hash header:
// SAPISIDHASH ... SAPISID1PHASH ... SAPISID3PHASH ...
func BuildAuthorization(cookie string, now time.Time) (string, error) {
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
		sum := sha1.Sum([]byte(fmt.Sprintf("%d %s %s", ts, p.value, musicOrigin)))
		parts = append(parts, fmt.Sprintf("%s %d_%x", p.scheme, ts, sum))
	}
	if len(parts) == 0 {
		return "", errors.New("cookie has no SAPISID / __Secure-*-PAPISID")
	}
	return strings.Join(parts, " "), nil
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

func newAuthRequest(ctx context.Context, endpoint string, body any) (*http.Request, error) {
	cookie, err := LoadCookie()
	if err != nil {
		return nil, fmt.Errorf("load ytmusic cookie: %w", err)
	}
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
	req.Header.Set("X-Goog-AuthUser", googAuthUser())
	if pid := googPageID(); pid != "" {
		req.Header.Set("X-Goog-PageId", pid)
	}
	return req, nil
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

func authSnippet(b []byte) string {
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

func AddToPlaylist(ctx context.Context, playlistID string, videoIDs []string) error {
	id := strings.TrimPrefix(playlistID, "VL")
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
					return fmt.Errorf("browse/edit_playlist failed: %s", authSnippet(b))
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
	var root any
	if json.Unmarshal(b, &root) != nil {
		return false
	}
	found := false
	ok := true
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if s, isString := x["status"].(string); isString {
				found = true
				if !strings.Contains(strings.ToUpper(s), "SUCCEEDED") {
					ok = false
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
	if !found {
		return true
	}
	return ok
}
