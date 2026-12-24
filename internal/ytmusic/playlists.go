package ytmusic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type Playlist struct {
	BrowseID string
	Title    string
}

func normalizePlaylistBrowseID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if strings.HasPrefix(id, "VL") {
		return id
	}
	return "VL" + id
}

func walkByKey(node any, key string, out *[]map[string]any) {
	switch v := node.(type) {
	case map[string]any:
		if r, ok := v[key].(map[string]any); ok {
			*out = append(*out, r)
		}
		for _, val := range v {
			walkByKey(val, key, out)
		}
	case []any:
		for _, item := range v {
			walkByKey(item, key, out)
		}
	}
}

func textFromRuns(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	if s, ok := m["simpleText"].(string); ok && s != "" {
		return strings.TrimSpace(s)
	}
	runs, _ := m["runs"].([]any)
	var b strings.Builder
	for _, r := range runs {
		if rm, ok := r.(map[string]any); ok {
			if s, ok := rm["text"].(string); ok {
				b.WriteString(s)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func parsePlaylists(data []byte) ([]Playlist, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}

	var renderers []map[string]any
	walkByKey(root, "musicTwoRowItemRenderer", &renderers)

	seen := map[string]bool{}
	var out []Playlist
	for _, r := range renderers {
		title := textFromRuns(r["title"])
		if title == "" || strings.EqualFold(title, "New playlist") {
			continue
		}
		browseID := ""
		if ne, ok := r["navigationEndpoint"].(map[string]any); ok {
			if be, ok := ne["browseEndpoint"].(map[string]any); ok {
				browseID, _ = be["browseId"].(string)
			}
		}
		if browseID == "" || seen[browseID] {
			continue
		}
		seen[browseID] = true
		out = append(out, Playlist{BrowseID: browseID, Title: title})
	}
	return out, nil
}

func parsePlaylistTracks(data []byte) ([]Track, error) {
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}

	var renderers []map[string]any

	// Initial page / continuationContents shelf.
	var shelves []map[string]any
	walkByKey(root, "musicPlaylistShelfRenderer", &shelves)
	walkByKey(root, "musicPlaylistShelfContinuation", &shelves)
	for _, sh := range shelves {
		if c, ok := sh["contents"]; ok {
			walkByKey(c, "musicResponsiveListItemRenderer", &renderers)
		}
	}

	// Modern continuation responses.
	var actions []map[string]any
	walkByKey(root, "appendContinuationItemsAction", &actions)
	for _, a := range actions {
		if items, ok := a["continuationItems"]; ok {
			walkByKey(items, "musicResponsiveListItemRenderer", &renderers)
		}
	}

	tracks := make([]Track, 0, len(renderers))
	for _, r := range renderers {
		if t, ok := parseRenderer(r); ok {
			tracks = append(tracks, t)
		}
	}
	return tracks, nil
}

func extractContinuationToken(node map[string]any) string {
	ep, ok := node["continuationEndpoint"].(map[string]any)
	if !ok {
		return ""
	}

	// Legacy direct shape.
	if cc, ok := ep["continuationCommand"].(map[string]any); ok {
		if tok, ok := cc["token"].(string); ok && tok != "" {
			return tok
		}
	}

	// Modern wrapped shape: continuationEndpoint.commandExecutorCommand.commands[].
	if cec, ok := ep["commandExecutorCommand"].(map[string]any); ok {
		if cmds, ok := cec["commands"].([]any); ok {
			for _, c := range cmds {
				cm, ok := c.(map[string]any)
				if !ok {
					continue
				}
				if cc, ok := cm["continuationCommand"].(map[string]any); ok {
					if tok, ok := cc["token"].(string); ok && tok != "" {
						return tok
					}
				}
			}
		}
	}
	return ""
}

func continuationFromArray(conts any) string {
	arr, ok := conts.([]any)
	if !ok {
		return ""
	}
	for _, c := range arr {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"nextContinuationData", "reloadContinuationData"} {
			if m, ok := cm[key].(map[string]any); ok {
				if tok, ok := m["continuation"].(string); ok && tok != "" {
					return tok
				}
			}
		}
	}
	return ""
}

func continuationFromItems(items any) string {
	arr, ok := items.([]any)
	if !ok {
		return ""
	}
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if cir, ok := m["continuationItemRenderer"].(map[string]any); ok {
			if tok := extractContinuationToken(cir); tok != "" {
				return tok
			}
		}
	}
	return ""
}

func shelfContinuation(sh map[string]any) string {
	if tok := continuationFromArray(sh["continuations"]); tok != "" {
		return tok
	}
	if tok := continuationFromItems(sh["contents"]); tok != "" {
		return tok
	}
	if cir, ok := sh["continuationItemRenderer"].(map[string]any); ok {
		if tok := extractContinuationToken(cir); tok != "" {
			return tok
		}
	}
	return ""
}

func gridContinuation(data []byte) string {
	var root any
	if json.Unmarshal(data, &root) != nil {
		return ""
	}

	var grids []map[string]any
	walkByKey(root, "gridRenderer", &grids)
	for _, g := range grids {
		if tok := continuationFromArray(g["continuations"]); tok != "" {
			return tok
		}
		if tok := continuationFromItems(g["items"]); tok != "" {
			return tok
		}
	}

	var sections []map[string]any
	walkByKey(root, "sectionListRenderer", &sections)
	for _, s := range sections {
		if tok := continuationFromArray(s["continuations"]); tok != "" {
			return tok
		}
		if tok := continuationFromItems(s["contents"]); tok != "" {
			return tok
		}
	}

	var actions []map[string]any
	walkByKey(root, "appendContinuationItemsAction", &actions)
	for _, a := range actions {
		if tok := continuationFromItems(a["continuationItems"]); tok != "" {
			return tok
		}
	}
	return ""
}

func findPlaylistContinuation(data []byte) string {
	var root any
	if json.Unmarshal(data, &root) != nil {
		return ""
	}

	var shelves []map[string]any
	walkByKey(root, "musicPlaylistShelfRenderer", &shelves)
	walkByKey(root, "musicPlaylistShelfContinuation", &shelves)
	for _, sh := range shelves {
		if tok := shelfContinuation(sh); tok != "" {
			return tok
		}
	}

	var actions []map[string]any
	walkByKey(root, "appendContinuationItemsAction", &actions)
	for _, a := range actions {
		if tok := continuationFromItems(a["continuationItems"]); tok != "" {
			return tok
		}
	}
	return ""
}

// isSignInPrompt detects YouTube Music's 200-OK signed-out response.
func isSignInPrompt(b []byte) bool {
	s := strings.ToLower(string(b))
	for _, marker := range []string{
		"you must be signed in",
		"musicnotifiershelfrenderer",
		"alertwithbuttonrenderer",
		"me?signin",
		"sign in to",
	} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}

// ListPlaylists returns the authenticated user's YouTube Music playlists.
func ListPlaylists(ctx context.Context) ([]Playlist, error) {
	var all []Playlist
	seen := map[string]bool{}
	continuation := ""
	refreshed := false

	for page := 0; page < 20; page++ {
		var body map[string]any
		if continuation != "" {
			body = baseBody(map[string]any{"continuation": continuation})
		} else {
			body = baseBody(map[string]any{"browseId": "FEmusic_liked_playlists"})
		}

		b, _, err := postAuthed(ctx, "browse", body)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, err
		}
		pls, err := parsePlaylists(b)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, err
		}
		if page == 0 && len(pls) == 0 && isSignInPrompt(b) {
			if !refreshed {
				if ok, _ := RefreshCookie(); ok {
					refreshed = true
					all = nil
					seen = map[string]bool{}
					continuation = ""
					page = -1
					continue
				}
			}
			return nil, fmt.Errorf("youtube music session expired or signed out — sign in to music.youtube.com in Firefox and retry")
		}

		for _, p := range pls {
			if seen[p.BrowseID] {
				continue
			}
			seen[p.BrowseID] = true
			all = append(all, p)
		}
		next := gridContinuation(b)
		if next == "" || next == continuation {
			break
		}
		continuation = next
	}
	return all, nil
}

// PlaylistTracks returns all tracks in a YouTube Music playlist, in order.
func PlaylistTracks(ctx context.Context, browseID string) ([]Track, error) {
	id := normalizePlaylistBrowseID(browseID)
	if id == "" {
		return nil, fmt.Errorf("empty playlist browse id")
	}

	var all []Track
	continuation := ""
	refreshed := false

	for page := 0; page < 30; page++ {
		var body map[string]any
		if continuation != "" {
			body = baseBody(map[string]any{"continuation": continuation})
		} else {
			body = baseBody(map[string]any{"browseId": id})
		}

		b, _, err := postAuthed(ctx, "browse", body)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, err
		}
		tracks, err := parsePlaylistTracks(b)
		if err != nil {
			if len(all) > 0 {
				break
			}
			return nil, err
		}
		if page == 0 && len(tracks) == 0 && isSignInPrompt(b) {
			if !refreshed {
				if ok, _ := RefreshCookie(); ok {
					refreshed = true
					all = nil
					continuation = ""
					page = -1
					continue
				}
			}
			return nil, fmt.Errorf("youtube music session expired or signed out — sign in to music.youtube.com in Firefox and retry")
		}
		all = append(all, tracks...)

		next := findPlaylistContinuation(b)
		if next == "" || next == continuation {
			break
		}
		continuation = next
	}
	return all, nil
}

// DeletePlaylist deletes a YouTube Music playlist owned by the current user.
func DeletePlaylist(ctx context.Context, browseID string) error {
	id := strings.TrimPrefix(strings.TrimSpace(browseID), "VL")
	if id == "" {
		return fmt.Errorf("empty playlist id")
	}
	body := baseBody(map[string]any{
		"playlistId": id,
	})
	_, _, err := postAuthed(ctx, "playlist/delete", body)
	return err
}
