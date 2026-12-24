package ytmusic

import "testing"

func TestParsePlaylists(t *testing.T) {
	raw := []byte(`{
		"contents":{"gridRenderer":{"items":[
			{"musicTwoRowItemRenderer":{
				"title":{"runs":[{"text":"New playlist"}]},
				"navigationEndpoint":{"browseEndpoint":{"browseId":""}}
			}},
			{"musicTwoRowItemRenderer":{
				"title":{"runs":[{"text":"Chill Mix"}]},
				"navigationEndpoint":{"browseEndpoint":{"browseId":"VLPL123"}}
			}}
		]}}
	}`)
	pls, err := parsePlaylists(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(pls) != 1 || pls[0].BrowseID != "VLPL123" || pls[0].Title != "Chill Mix" {
		t.Fatalf("got %+v", pls)
	}
}

func TestParsePlaylistTracks(t *testing.T) {
	raw := []byte(`{
		"contents":{"musicPlaylistShelfRenderer":{"contents":[
			{"musicResponsiveListItemRenderer":{
				"playlistItemData":{"videoId":"vid1"},
				"flexColumns":[
					{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Song One"}]}}},
					{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Artist A"},{"text":" • "},{"text":"3:21"}]}}}
				]
			}},
			{"musicResponsiveListItemRenderer":{
				"playlistItemData":{"videoId":"vid2"},
				"flexColumns":[
					{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Song Two"}]}}},
					{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Artist B"},{"text":" • "},{"text":"4:00"}]}}}
				]
			}}
		]}}
	}`)
	tracks, err := parsePlaylistTracks(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 {
		t.Fatalf("got %d tracks", len(tracks))
	}
	if tracks[0].VideoID != "vid1" || tracks[0].Title != "Song One" || tracks[0].Artist != "Artist A" || tracks[0].Duration != "3:21" {
		t.Fatalf("track0 = %+v", tracks[0])
	}
	if tracks[1].VideoID != "vid2" {
		t.Fatalf("track1 = %+v", tracks[1])
	}
}

func TestGridContinuation(t *testing.T) {
	raw := []byte(`{"contents":{"gridRenderer":{"continuations":[{"nextContinuationData":{"continuation":"tok123"}}]}}}`)
	if got := gridContinuation(raw); got != "tok123" {
		t.Fatalf("gridContinuation got %q", got)
	}
}

func TestFindPlaylistContinuationLegacy(t *testing.T) {
	raw := []byte(`{"contents":{"musicPlaylistShelfRenderer":{"contents":[
		{"musicResponsiveListItemRenderer":{}},
		{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"tok456"}}}}
	]}}}`)
	if got := findPlaylistContinuation(raw); got != "tok456" {
		t.Fatalf("got %q", got)
	}
}

func TestFindPlaylistContinuationCommandExecutor(t *testing.T) {
	raw := []byte(`{"contents":{"musicPlaylistShelfRenderer":{"contents":[
		{"musicResponsiveListItemRenderer":{}},
		{"continuationItemRenderer":{"continuationEndpoint":{"commandExecutorCommand":{"commands":[
			{"clickTrackingParams":"..."},
			{"continuationCommand":{"token":"tok789"}}
		]}}}}
	]}}}`)
	if got := findPlaylistContinuation(raw); got != "tok789" {
		t.Fatalf("got %q", got)
	}
}

func TestParsePlaylistTracksContinuationActions(t *testing.T) {
	raw := []byte(`{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[
		{"musicResponsiveListItemRenderer":{
			"playlistItemData":{"videoId":"vid3"},
			"flexColumns":[
				{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Song Three"}]}}},
				{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Artist C"},{"text":" • "},{"text":"2:10"}]}}}
			]
		}},
		{"continuationItemRenderer":{"continuationEndpoint":{"commandExecutorCommand":{"commands":[
			{"continuationCommand":{"token":"tokNext"}}
		]}}}}
	]}}]}`)
	tracks, err := parsePlaylistTracks(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 1 || tracks[0].VideoID != "vid3" {
		t.Fatalf("got %+v", tracks)
	}
	if got := findPlaylistContinuation(raw); got != "tokNext" {
		t.Fatalf("continuation got %q", got)
	}
}

func TestFindPlaylistContinuationIgnoresGrid(t *testing.T) {
	raw := []byte(`{"contents":{"gridRenderer":{"continuations":[{"nextContinuationData":{"continuation":"tok123"}}]}}}`)
	if got := findPlaylistContinuation(raw); got != "" {
		t.Fatalf("should ignore grid token, got %q", got)
	}
}
