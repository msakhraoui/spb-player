package queue

import (
	"testing"

	"github.com/msakhraoui/spb-player/internal/ytmusic"
)

func track(id string) ytmusic.Track { return ytmusic.Track{VideoID: id} }

func TestEmpty(t *testing.T) {
	var q Queue
	if _, ok := q.Current(); ok {
		t.Error("Current on empty should be false")
	}
	if _, ok := q.Next(); ok {
		t.Error("Next on empty should be false")
	}
	if _, ok := q.Prev(); ok {
		t.Error("Prev on empty should be false")
	}
}

func TestNextAtLast(t *testing.T) {
	var q Queue
	q.Add(track("a"), track("b"), track("c"))
	q.Next() // pos 1
	q.Next() // pos 2, last
	if _, ok := q.Next(); ok {
		t.Error("Next at last track should return false")
	}
	cur, ok := q.Current()
	if !ok || cur.VideoID != "c" {
		t.Errorf("Current after Next-at-last: %+v ok=%v, want c", cur, ok)
	}
}

func TestPrevAtFirst(t *testing.T) {
	var q Queue
	q.Add(track("a"), track("b"), track("c"))
	if _, ok := q.Prev(); ok {
		t.Error("Prev at first track should return false")
	}
	cur, ok := q.Current()
	if !ok || cur.VideoID != "a" {
		t.Errorf("Current after Prev-at-first: %+v ok=%v, want a", cur, ok)
	}
}

func TestFlow(t *testing.T) {
	var q Queue
	q.Add(track("a"), track("b"), track("c"))
	if cur, ok := q.Current(); !ok || cur.VideoID != "a" {
		t.Fatalf("initial current: %+v ok=%v", cur, ok)
	}
	if n, ok := q.Next(); !ok || n.VideoID != "b" {
		t.Errorf("next 1: %+v ok=%v", n, ok)
	}
	if n, ok := q.Next(); !ok || n.VideoID != "c" {
		t.Errorf("next 2: %+v ok=%v", n, ok)
	}
	if p, ok := q.Prev(); !ok || p.VideoID != "b" {
		t.Errorf("prev: %+v ok=%v", p, ok)
	}
}

func TestPosNeverOutOfRange(t *testing.T) {
	var q Queue
	q.Add(track("a"), track("b"), track("c"))
	for i := 0; i < 10; i++ {
		q.Prev()
	}
	if cur, ok := q.Current(); !ok || cur.VideoID != "a" {
		t.Fatalf("after 10x Prev: %+v ok=%v", cur, ok)
	}
	for i := 0; i < 10; i++ {
		q.Next()
	}
	if cur, ok := q.Current(); !ok || cur.VideoID != "c" {
		t.Fatalf("after 10x Next: %+v ok=%v", cur, ok)
	}
}

func TestReplace(t *testing.T) {
	var q Queue
	q.Add(track("a"), track("b"), track("c"))
	q.Next() // pos 1

	q.Replace(track("x"), track("y"))
	if cur, ok := q.Current(); !ok || cur.VideoID != "x" {
		t.Fatalf("Current after Replace: %+v ok=%v, want x", cur, ok)
	}
	if n, ok := q.Next(); !ok || n.VideoID != "y" {
		t.Fatalf("Next after Replace: %+v ok=%v, want y", n, ok)
	}
	if _, ok := q.Next(); ok {
		t.Fatal("Next past end after Replace should be false")
	}
	if p, ok := q.Prev(); !ok || p.VideoID != "x" {
		t.Fatalf("Prev after Replace: %+v ok=%v, want x", p, ok)
	}
}

func TestReplaceEmpty(t *testing.T) {
	var q Queue
	q.Add(track("a"))
	q.Replace()
	if _, ok := q.Current(); ok {
		t.Error("Current after empty Replace should be false")
	}
	if _, ok := q.Next(); ok {
		t.Error("Next after empty Replace should be false")
	}
}

func TestReplaceCopiesSlice(t *testing.T) {
	tracks := []ytmusic.Track{track("a"), track("b")}
	var q Queue
	q.Replace(tracks...)
	tracks[0] = track("mutated")
	if cur, ok := q.Current(); !ok || cur.VideoID != "a" {
		t.Errorf("Replace aliased caller slice: got %q, want a", cur.VideoID)
	}
}

func TestJumpTo(t *testing.T) {
	var q Queue
	q.Add(track("a"), track("b"), track("c"))

	if t2, ok := q.JumpTo(2); !ok || t2.VideoID != "c" {
		t.Errorf("JumpTo(2): %+v ok=%v, want c", t2, ok)
	}
	if cur, ok := q.Current(); !ok || cur.VideoID != "c" {
		t.Errorf("Current after JumpTo(2): %+v ok=%v, want c", cur, ok)
	}
	if _, ok := q.JumpTo(3); ok {
		t.Error("JumpTo(3) out of bounds should be false")
	}
	if _, ok := q.JumpTo(-1); ok {
		t.Error("JumpTo(-1) out of bounds should be false")
	}
	// Failed jump must leave pos unchanged.
	if cur, ok := q.Current(); !ok || cur.VideoID != "c" {
		t.Errorf("Current after failed JumpTo: %+v ok=%v, want c", cur, ok)
	}
	if t1, ok := q.JumpTo(1); !ok || t1.VideoID != "b" {
		t.Errorf("JumpTo(1): %+v ok=%v, want b", t1, ok)
	}
}

func TestJumpToEmpty(t *testing.T) {
	var q Queue
	if _, ok := q.JumpTo(0); ok {
		t.Error("JumpTo(0) on empty queue should be false")
	}
}

func TestTracksCopy(t *testing.T) {
	var q Queue
	q.Add(track("a"), track("b"))

	got := q.Tracks()
	if len(got) != 2 || got[0].VideoID != "a" || got[1].VideoID != "b" {
		t.Fatalf("Tracks() = %+v, want [a b]", got)
	}
	got[0] = track("mutated")
	if cur, ok := q.Current(); !ok || cur.VideoID != "a" {
		t.Errorf("queue mutated through Tracks(): got %q, want a", cur.VideoID)
	}
}

func TestPos(t *testing.T) {
	var q Queue
	if q.Pos() != 0 {
		t.Errorf("empty Pos() = %d, want 0", q.Pos())
	}
	q.Add(track("a"), track("b"), track("c"))
	if q.Pos() != 0 {
		t.Errorf("Pos() after Add = %d, want 0", q.Pos())
	}
	q.Next()
	if q.Pos() != 1 {
		t.Errorf("Pos() after Next = %d, want 1", q.Pos())
	}
	q.JumpTo(2)
	if q.Pos() != 2 {
		t.Errorf("Pos() after JumpTo(2) = %d, want 2", q.Pos())
	}
	q.Prev()
	if q.Pos() != 1 {
		t.Errorf("Pos() after Prev = %d, want 1", q.Pos())
	}
}
