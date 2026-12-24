package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	searchURL     = "https://music.youtube.com/youtubei/v1/search?prettyPrint=false"
	userAgent     = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
	contentType   = "application/json"
	clientName    = "WEB_REMIX"
	clientVersion = "1.20261216.01.00"
	songsFilter   = "EgWKAQIIAWoKEAkQBRAKEAMQBA%3D%3D"
)

var searchHTTPClient = &http.Client{Timeout: 15 * time.Second}

// Search runs an unauthenticated YouTube Music search, retrying on
// rate limits (403/429/5xx) and transient network/timeouts with backoff.
func Search(ctx context.Context, query string) ([]Track, error) {
	body := map[string]any{
		"context": map[string]any{
			"client": map[string]any{
				"clientName":    clientName,
				"clientVersion": clientVersion,
				"hl":            "en",
			},
		},
		"query":  query,
		"params": songsFilter,
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			wait := time.Duration(1<<uint(attempt-1)) * time.Second // 1s, 2s, 4s
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}

		reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, searchURL, bytes.NewReader(b))
		if err != nil {
			cancel()
			return nil, err
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("User-Agent", userAgent)

		resp, err := searchHTTPClient.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}

		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		cancel()

		if readErr != nil {
			lastErr = readErr
			continue
		}

		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("ytmusic search: %s", resp.Status)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("ytmusic search: %s: %.200s", resp.Status, string(raw))
		}

		tracks, err := parseSearch(raw)
		if err != nil {
			return nil, err
		}
		return tracks, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("ytmusic search failed")
	}
	return nil, lastErr
}
