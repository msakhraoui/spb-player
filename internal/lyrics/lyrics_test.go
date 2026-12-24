package lyrics

import (
	"testing"
	"time"
)

func TestParseLRC(t *testing.T) {
	in := `[00:12.34] Hello
[00:05.10] First line
[01:02.50] Later line
[ar:Someone]
[ti:Title]
[00:05.10]
`
	lines := ParseLRC(in)
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3: %+v", len(lines), lines)
	}
	if lines[0].Text != "First line" || lines[0].Time != 5*time.Second+100*time.Millisecond {
		t.Errorf("line 0 = %+v", lines[0])
	}
	if lines[1].Text != "Hello" || lines[1].Time != 12*time.Second+340*time.Millisecond {
		t.Errorf("line 1 = %+v", lines[1])
	}
	if lines[2].Text != "Later line" || lines[2].Time != 62*time.Second+500*time.Millisecond {
		t.Errorf("line 2 = %+v", lines[2])
	}
}

func TestSanitizeTextStripsANSIAndControl(t *testing.T) {
	in := "\x1b[31mHello\x1b[0m\x07 world\x1b]0;title\x07"
	got := sanitizeText(in)
	if got != "Hello world" {
		t.Fatalf("sanitizeText = %q, want %q", got, "Hello world")
	}
}
