package ytmusic

import (
	"os"
	"testing"
)

func TestParseSearchFirstTrack(t *testing.T) {
	data, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	tracks, err := parseSearch(data)
	if err != nil {
		t.Fatalf("parseSearch: %v", err)
	}
	if len(tracks) == 0 {
		t.Fatal("no tracks parsed")
	}
	first := tracks[0]
	if first.VideoID != "khnokW3Mw24" {
		t.Errorf("VideoID = %q, want khnokW3Mw24", first.VideoID)
	}
	if first.Artist != "Daft Punk & Julian Casablancas" {
		t.Errorf("Artist = %q, want %q", first.Artist, "Daft Punk & Julian Casablancas")
	}
}

func TestParseRendererPlaylistFixedColumnsDuration(t *testing.T) {
	raw := map[string]any{
		"playlistItemData": map[string]any{"videoId": "vid9"},
		"flexColumns": []any{
			map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{map[string]any{"text": "Some Song"}}}}},
			map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{map[string]any{"text": "Some Artist"}, map[string]any{"text": " • "}, map[string]any{"text": "Some Album"}}}}},
		},
		"fixedColumns": []any{
			map[string]any{"musicResponsiveListItemFixedColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{map[string]any{"text": "4:05"}}}}},
		},
	}
	tr, ok := parseRenderer(raw)
	if !ok {
		t.Fatal("parseRenderer returned false")
	}
	if tr.Duration != "4:05" {
		t.Fatalf("Duration = %q, want 4:05", tr.Duration)
	}
	if tr.Artist != "Some Artist" {
		t.Fatalf("Artist = %q, want Some Artist", tr.Artist)
	}
}
