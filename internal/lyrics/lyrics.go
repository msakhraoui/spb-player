package lyrics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Line struct {
	Time time.Duration
	Text string
}

type Lyrics struct {
	Synced []Line
	Plain  string
}

var (
	lrcLineRe = regexp.MustCompile(`^\[(\d+):(\d+(?:\.\d+)?)\](.*)$`)
	ansiRe    = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)
	ctrlRe    = regexp.MustCompile(`[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]`)
)

func sanitizeText(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	s = ctrlRe.ReplaceAllString(s, "")
	return s
}

func sanitizePlain(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = sanitizeText(lines[i])
	}
	return strings.Join(lines, "\n")
}

// ParseLRC parses "[mm:ss.xx] text" lines, strips control/ANSI sequences,
// drops metadata tags and empty lines, and sorts by timestamp.
func ParseLRC(s string) []Line {
	var lines []Line
	for _, raw := range strings.Split(s, "\n") {
		m := lrcLineRe.FindStringSubmatch(strings.TrimSpace(raw))
		if m == nil {
			continue
		}
		min, _ := strconv.Atoi(m[1])
		sec, _ := strconv.ParseFloat(m[2], 64)
		text := sanitizeText(strings.TrimSpace(m[3]))
		if text == "" {
			continue
		}
		d := time.Duration(min)*time.Minute + time.Duration(sec*float64(time.Second))
		lines = append(lines, Line{Time: d, Text: text})
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].Time < lines[j].Time })
	return lines
}

type lrclibResult struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
	Instrumental bool    `json:"instrumental"`
}

// Fetch searches LRCLIB for synced lyrics, falling back to plain lyrics.
func Fetch(ctx context.Context, title, artist string) (*Lyrics, error) {
	u := "https://lrclib.net/api/search?track_name=" + url.QueryEscape(title) +
		"&artist_name=" + url.QueryEscape(artist)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "spb-player/0.1 (https://github.com/msakhraoui/spb-player)")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lrclib: %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	var results []lrclibResult
	if err := json.Unmarshal(body, &results); err != nil {
		return nil, err
	}

	for _, r := range results {
		if r.SyncedLyrics != "" {
			return &Lyrics{
				Synced: ParseLRC(r.SyncedLyrics),
				Plain:  sanitizePlain(r.PlainLyrics),
			}, nil
		}
	}
	for _, r := range results {
		if r.PlainLyrics != "" {
			return &Lyrics{Plain: sanitizePlain(r.PlainLyrics)}, nil
		}
	}
	return &Lyrics{}, nil
}
