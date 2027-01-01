package ytmusic

import (
	"encoding/json"
	"regexp"
	"strings"
)

type Track struct {
	VideoID  string
	Title    string
	Artist   string
	Duration string
	ThumbURL string
}

func (t Track) URL() string {
	return "https://www.youtube.com/watch?v=" + t.VideoID
}

var durationRe = regexp.MustCompile(`^\d{1,2}:\d{2}(?::\d{2})?$`)

func isDurationText(s string) bool {
	return durationRe.MatchString(strings.TrimSpace(s))
}

func walk(node any, out *[]map[string]any) {
	switch v := node.(type) {
	case map[string]any:
		if r, ok := v["musicResponsiveListItemRenderer"].(map[string]any); ok {
			*out = append(*out, r)
		}
		for _, val := range v {
			walk(val, out)
		}
	case []any:
		for _, item := range v {
			walk(item, out)
		}
	}
}

func columnRuns(col map[string]any) []any {
	rc, ok := col["musicResponsiveListItemFlexColumnRenderer"].(map[string]any)
	if !ok {
		return nil
	}
	text, ok := rc["text"].(map[string]any)
	if !ok {
		return nil
	}
	runs, _ := text["runs"].([]any)
	return runs
}

func fixedColumnText(col map[string]any) string {
	rc, ok := col["musicResponsiveListItemFixedColumnRenderer"].(map[string]any)
	if !ok {
		return ""
	}
	text, ok := rc["text"].(map[string]any)
	if !ok {
		return ""
	}
	if s, ok := text["simpleText"].(string); ok {
		return strings.TrimSpace(s)
	}
	runs, _ := text["runs"].([]any)
	var b strings.Builder
	for _, raw := range runs {
		if rm, ok := raw.(map[string]any); ok {
			if s, ok := rm["text"].(string); ok {
				b.WriteString(s)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func artistAndDuration(runs []any) (artist, duration string) {
	var b strings.Builder
	seenBullet := false
	for _, raw := range runs {
		rm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		s, _ := rm["text"].(string)
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		if isDurationText(trimmed) {
			duration = trimmed
			continue
		}
		if strings.Contains(s, "•") {
			seenBullet = true
			continue
		}
		if !seenBullet {
			b.WriteString(s)
		}
	}
	artist = strings.TrimSpace(b.String())
	return artist, duration
}

func thumbURLFromRenderer(r map[string]any) string {
	try := func(v any) string {
		m, ok := v.(map[string]any)
		if !ok {
			return ""
		}
		mr, ok := m["musicThumbnailRenderer"].(map[string]any)
		if !ok {
			return ""
		}
		th, ok := mr["thumbnail"].(map[string]any)
		if !ok {
			return ""
		}
		arr, ok := th["thumbnails"].([]any)
		if !ok || len(arr) == 0 {
			return ""
		}
		best := ""
		bestW := -1
		for _, it := range arr {
			im, ok := it.(map[string]any)
			if !ok {
				continue
			}
			u, _ := im["url"].(string)
			if u == "" {
				continue
			}
			wf, _ := im["width"].(float64)
			w := int(wf)
			if w > bestW && w <= 800 {
				best = u
				bestW = w
			}
		}
		if best == "" {
			if im, ok := arr[0].(map[string]any); ok {
				best, _ = im["url"].(string)
			}
		}
		return best
	}
	if u := try(r["thumbnail"]); u != "" {
		return u
	}
	if u := try(r["thumbnailRenderer"]); u != "" {
		return u
	}
	return ""
}

func parseRenderer(r map[string]any) (Track, bool) {
	var t Track

	if pid, ok := r["playlistItemData"].(map[string]any); ok {
		t.VideoID, _ = pid["videoId"].(string)
	}
	if t.VideoID == "" {
		if ne, ok := r["navigationEndpoint"].(map[string]any); ok {
			if we, ok := ne["watchEndpoint"].(map[string]any); ok {
				t.VideoID, _ = we["videoId"].(string)
			}
		}
	}
	if t.VideoID == "" {
		return t, false
	}

	cols, _ := r["flexColumns"].([]any)
	if len(cols) > 0 {
		if c0, ok := cols[0].(map[string]any); ok {
			runs := columnRuns(c0)
			if len(runs) > 0 {
				if r0, ok := runs[0].(map[string]any); ok {
					t.Title, _ = r0["text"].(string)
				}
			}
		}
	}
	if len(cols) > 1 {
		if c1, ok := cols[1].(map[string]any); ok {
			t.Artist, t.Duration = artistAndDuration(columnRuns(c1))
		}
	}

	if fixed, ok := r["fixedColumns"].([]any); ok {
		for _, fc := range fixed {
			fcm, ok := fc.(map[string]any)
			if !ok {
				continue
			}
			if s := fixedColumnText(fcm); isDurationText(s) {
				t.Duration = s
				break
			}
		}
	}

	t.ThumbURL = thumbURLFromRenderer(r)

	return t, true
}

func parseSearch(data []byte) ([]Track, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	var renderers []map[string]any
	walk(root, &renderers)

	tracks := make([]Track, 0, len(renderers))
	for _, r := range renderers {
		t, ok := parseRenderer(r)
		if !ok {
			continue
		}
		tracks = append(tracks, t)
	}
	return tracks, nil
}
