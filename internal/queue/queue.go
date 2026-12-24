package queue

import "github.com/msakhraoui/spb-player/internal/ytmusic"

type Queue struct {
	tracks []ytmusic.Track
	pos    int
}

func (q *Queue) Add(tracks ...ytmusic.Track) {
	q.tracks = append(q.tracks, tracks...)
}

func (q *Queue) Current() (ytmusic.Track, bool) {
	if q.pos < 0 || q.pos >= len(q.tracks) {
		return ytmusic.Track{}, false
	}
	return q.tracks[q.pos], true
}

func (q *Queue) Next() (ytmusic.Track, bool) {
	if q.pos+1 >= len(q.tracks) {
		return ytmusic.Track{}, false
	}
	q.pos++
	return q.tracks[q.pos], true
}

func (q *Queue) Prev() (ytmusic.Track, bool) {
	if q.pos-1 < 0 {
		return ytmusic.Track{}, false
	}
	q.pos--
	return q.tracks[q.pos], true
}

func (q *Queue) Replace(tracks ...ytmusic.Track) {
	q.tracks = append([]ytmusic.Track(nil), tracks...)
	q.pos = 0
}

func (q *Queue) JumpTo(index int) (ytmusic.Track, bool) {
	if index < 0 || index >= len(q.tracks) {
		return ytmusic.Track{}, false
	}
	q.pos = index
	return q.tracks[q.pos], true
}

func (q *Queue) Tracks() []ytmusic.Track {
	out := make([]ytmusic.Track, len(q.tracks))
	copy(out, q.tracks)
	return out
}

func (q *Queue) Pos() int {
	return q.pos
}
