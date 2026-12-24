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
