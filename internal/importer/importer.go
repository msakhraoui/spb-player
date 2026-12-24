package importer

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/msakhraoui/spb-player/internal/spotify"
	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

const maxDurationDiff = 15 * time.Second

type Match struct {
	Spotify spotify.Track
	YouTube ytmusic.Track
	Diff    time.Duration
}

type Miss struct {
	Spotify spotify.Track
	Reason  string
}

type Result struct {
	PlaylistID  string
	PlaylistURL string
	Total       int
	Matched     []Match
	Misses      []Miss
}

// Import reads a Spotify playlist, matches tracks by closest duration,
// creates a private YouTube Music playlist, and adds matches in order.
func Import(ctx context.Context, link string, progress func(done, total int)) (*Result, error) {
	playlistID, err := spotify.ParsePlaylistID(link)
	if err != nil {
		return nil, err
	}

	client := spotify.NewClient()
	title, err := client.Title(ctx, playlistID)
	if err != nil {
		return nil, fmt.Errorf("get spotify playlist title: %w", err)
	}
	tracks, err := client.Tracks(ctx, playlistID)
	if err != nil {
		return nil, fmt.Errorf("get spotify playlist tracks: %w", err)
	}
	if strings.TrimSpace(title) == "" {
		title = "Imported Playlist"
	}

	res := &Result{Total: len(tracks)}
	if progress != nil {
		progress(0, len(tracks))
	}

	for i, st := range tracks {
		if err := ctx.Err(); err != nil {
			return res, err
		}

		yt, diff, err := findMatch(ctx, st)
		switch {
		case err != nil:
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return res, err
			}
			res.Misses = append(res.Misses, Miss{Spotify: st, Reason: err.Error()})
		case yt == nil:
			reason := "no close duration match"
			if diff > 0 {
				reason = fmt.Sprintf("no match within %s (closest %s)", maxDurationDiff, diff.Round(time.Second))
			}
			res.Misses = append(res.Misses, Miss{Spotify: st, Reason: reason})
		default:
			res.Matched = append(res.Matched, Match{Spotify: st, YouTube: *yt, Diff: diff})
		}

		if progress != nil {
			progress(i+1, len(tracks))
		}
	}

	if len(res.Matched) == 0 {
		return res, fmt.Errorf("no tracks matched (%d misses)", len(res.Misses))
	}

	videoIDs := make([]string, 0, len(res.Matched))
	for _, m := range res.Matched {
		videoIDs = append(videoIDs, m.YouTube.VideoID)
	}

	createdID, err := ytmusic.CreatePlaylist(ctx, title, nil)
	if err != nil {
		return res, fmt.Errorf("create youtube playlist: %w", err)
	}
	res.PlaylistID = createdID
	res.PlaylistURL = "https://music.youtube.com/playlist?list=" + createdID

	if err := ytmusic.AddToPlaylist(ctx, createdID, videoIDs); err != nil {
		return res, fmt.Errorf("add tracks to playlist: %w", err)
	}

	return res, nil
}

func findMatch(ctx context.Context, st spotify.Track) (*ytmusic.Track, time.Duration, error) {
	query := strings.TrimSpace(st.Title + " " + strings.Join(st.Artists, " "))
	if query == "" {
		return nil, 0, errors.New("empty search query")
	}

	results, err := ytmusic.Search(ctx, query)
	if err != nil {
		return nil, 0, fmt.Errorf("search %q: %w", query, err)
	}

	var best *ytmusic.Track
	var bestDiff time.Duration

	for i := range results {
		r := &results[i]
		if r.VideoID == "" {
			continue
		}
		d, ok := parseDuration(r.Duration)
		if !ok {
			continue
		}
		diff := d - st.Duration
		if diff < 0 {
			diff = -diff
		}
		if best == nil || diff < bestDiff {
			best = r
			bestDiff = diff
		}
	}

	if best == nil {
		return nil, 0, nil
	}
	if bestDiff > maxDurationDiff {
		return nil, bestDiff, nil
	}
	return best, bestDiff, nil
}

func parseDuration(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}

	var h, m, sec int
	var err error

	switch len(parts) {
	case 2:
		m, err = strconv.Atoi(parts[0])
		if err != nil {
			return 0, false
		}
		sec, err = strconv.Atoi(parts[1])
		if err != nil {
			return 0, false
		}
	case 3:
		h, err = strconv.Atoi(parts[0])
		if err != nil {
			return 0, false
		}
		m, err = strconv.Atoi(parts[1])
		if err != nil {
			return 0, false
		}
		sec, err = strconv.Atoi(parts[2])
		if err != nil {
			return 0, false
		}
	}

	if h < 0 || m < 0 || sec < 0 {
		return 0, false
	}
	return time.Duration(h)*time.Hour + time.Duration(m)*time.Minute + time.Duration(sec)*time.Second, true
}
