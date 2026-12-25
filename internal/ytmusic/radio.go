package ytmusic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const ytNextURL = "https://music.youtube.com/youtubei/v1/next?prettyPrint=false"

var nextHTTPClient = &http.Client{Timeout: 15 * time.Second}

// SongRadio fetches YouTube Music's song radio / suggested tracks for a video ID.
func SongRadio(ctx context.Context, videoID string) ([]Track, error) {
	videoID = strings.TrimSpace(videoID)
	if videoID == "" {
		return nil, errors.New("empty video id for radio")
	}

	body := map[string]any{
		"context": map[string]any{
			"client": map[string]any{
				"clientName":    clientName,
				"clientVersion": clientVersion,
				"hl":            "en",
			},
		},
		"videoId":     videoID,
		"isAudioOnly": true,
		"playlistId":  "RDAMVM" + videoID,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ytNextURL, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", userAgent)

	resp, err := nextHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ytmusic radio: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}

	var root any
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}

	var panelItems []map[string]any
	walkByKey(root, "playlistPanelVideoRenderer", &panelItems)

	seen := map[string]bool{}
	var tracks []Track
	for _, item := range panelItems {
		vid, _ := item["videoId"].(string)
		if vid == "" || seen[vid] {
			continue
		}
		title := textFromRuns(item["title"])
		if title == "" {
			continue
		}
		artist := ""
		if byline, ok := item["longBylineText"]; ok {
			artist = textFromRuns(byline)
			if idx := strings.Index(artist, "•"); idx >= 0 {
				artist = strings.TrimSpace(artist[:idx])
			}
		}
		dur := ""
		if lt, ok := item["lengthText"].(map[string]any); ok {
			if s, ok := lt["simpleText"].(string); ok {
				dur = s
			} else if runs, ok := lt["runs"].([]any); ok && len(runs) > 0 {
				if rm, ok := runs[0].(map[string]any); ok {
					dur, _ = rm["text"].(string)
				}
			}
		}
		seen[vid] = true
		tracks = append(tracks, Track{
			VideoID:  vid,
			Title:    title,
			Artist:   artist,
			Duration: dur,
		})
	}
	if len(tracks) == 0 {
		return nil, errors.New("no radio tracks found")
	}
	return tracks, nil
}
