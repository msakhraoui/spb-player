package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type homeTickMsg time.Time

func homeTick() tea.Cmd {
	return tea.Tick(110*time.Millisecond, func(t time.Time) tea.Msg {
		return homeTickMsg(t)
	})
}

func hsvToRGB(h, s, v float64) (int, int, int) {
	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	c := v * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := v - c
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return int((r + m) * 255), int((g + m) * 255), int((b + m) * 255)
}

func gradientText(text string, phase int) string {
	var b strings.Builder
	col := 0
	for _, r := range text {
		if r == ' ' || r == '·' {
			b.WriteRune(r)
			col++
			continue
		}
		h := float64(phase*6 + col*14)
		rr, gg, bb := hsvToRGB(h, 0.85, 1.0)
		fmt.Fprintf(&b, "\x1b[1m\x1b[38;2;%d;%d;%dm%c", rr, gg, bb, r)
		col++
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

var homeBanner = []string{
	" ███████╗██████╗ ██████╗     ██████╗ ██╗      █████╗ ██╗   ██╗███████╗██████╗ ",
	" ██╔════╝██╔══██╗██╔══██╗    ██╔══██╗██║     ██╔══██╗╚██╗ ██╔╝██╔════╝██╔══██╗",
	" ███████╗██████╔╝██████╔╝    ██████╔╝██║     ███████║ ╚████╔╝ █████╗  ██████╔╝",
	" ╚════██║██╔═══╝ ██╔═══╝     ██╔═══╝ ██║     ██╔══██║  ╚██╔╝  ██╔══╝  ██╔══██╗",
	" ███████║██║     ██║         ██║     ███████╗██║  ██║   ██║   ███████╗██║  ██║",
	" ╚══════╝╚═╝     ╚═╝         ╚═╝     ╚══════╝╚═╝  ╚═╝   ╚═╝   ╚══════╝╚═╝  ╚═╝",
}

func colorizeBannerLine(s string, phase int) string {
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == ' ' {
			b.WriteRune(' ')
			col++
			continue
		}
		h := float64(phase + col*7)
		rr, gg, bb := hsvToRGB(h, 0.9, 1.0)
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm%c", rr, gg, bb, r)
		col++
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

func (m Model) equalizerLine(w int) string {
	n := 36
	if w-8 < n {
		n = w - 8
	}
	if n < 8 {
		n = 8
	}
	blocks := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	ph := float64(m.homePhase)
	for i := 0; i < n; i++ {
		v := math.Sin(ph*0.35+float64(i)*0.55)*1.6 + math.Sin(ph*0.17+float64(i)*0.23)*1.4 + 3.2
		idx := int(v)
		if idx < 0 {
			idx = 0
		}
		if idx >= len(blocks) {
			idx = len(blocks) - 1
		}
		h := float64(m.homePhase*5 + i*9)
		rr, gg, bb := hsvToRGB(h, 0.85, 1.0)
		fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm%c", rr, gg, bb, blocks[idx])
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

func centerANSI(s string, w int) string {
	sw := lipgloss.Width(s)
	if sw >= w {
		return s
	}
	padL := (w - sw) / 2
	padR := w - sw - padL
	return baseLineStyle.Render(strings.Repeat(" ", padL)) + s + baseLineStyle.Render(strings.Repeat(" ", padR))
}

func centerPlainText(txt string, w int) string {
	tw := lipgloss.Width(txt)
	if tw >= w {
		return truncate(txt, w)
	}
	padL := (w - tw) / 2
	padR := w - tw - padL
	return strings.Repeat(" ", padL) + txt + strings.Repeat(" ", padR)
}

func (m Model) homeView(height int) string {
	w := m.screenWidth()
	var lines []string
	lines = append(lines, "")

	if w >= 82 && height >= 20 {
		for i, ln := range homeBanner {
			lines = append(lines, centerANSI(colorizeBannerLine(ln, m.homePhase*4+i*25), w))
		}
	} else {
		lines = append(lines, centerANSI(gradientText("S P B   ·   P L A Y E R", m.homePhase), w))
	}
	lines = append(lines, centerANSI(dimStyle.Render("YouTube Music terminal player"), w))
	lines = append(lines, "")
	lines = append(lines, centerANSI(m.equalizerLine(w), w))
	lines = append(lines, "")

	if len(m.coverLines) > 0 {
		for _, cl := range m.coverLines {
			lines = append(lines, centerANSI(cl, w))
		}
	}

	if t, ok := m.q.Current(); ok {
		np := gradientText(fmt.Sprintf("▶ %s — %s (%s)", t.Artist, t.Title, t.Duration), m.homePhase/2)
		lines = append(lines, centerANSI(np, w))
	} else {
		lines = append(lines, centerANSI(dimStyle.Render("no track playing"), w))
	}

	lines = append(lines, "")
	stats := fmt.Sprintf("Playlists: %d   ·   Queue: %d   ·   Page 1/2 Home", len(m.playlists), len(m.q.Tracks()))
	lines = append(lines, centerANSI(secondaryStyle.Render(stats), w))
	lines = append(lines, "")
	btn := accentStyle.Bold(true).Render("[ Enter / → : Go to Library ]")
	lines = append(lines, centerANSI(btn, w))
	lines = append(lines, "")
	lines = append(lines, centerANSI(dimStyle.Render("Click tracks · playlists · cover · progress bar · top arrows    |    keys: space pause · n/b next/prev · s shuffle · r repeat · q quit"), w))

	if len(lines) < height {
		extra := height - len(lines)
		topPad := extra / 2
		if topPad > 0 {
			pad := make([]string, topPad)
			for i := range pad {
				pad[i] = baseLineStyle.Width(w).Render(strings.Repeat(" ", w))
			}
			lines = append(pad, lines...)
		}
		for len(lines) < height {
			lines = append(lines, baseLineStyle.Width(w).Render(strings.Repeat(" ", w)))
		}
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, l := range lines {
		lw := lipgloss.Width(l)
		if lw < w {
			lines[i] = l + baseLineStyle.Render(strings.Repeat(" ", w-lw))
		}
	}
	return strings.Join(lines, "\n")
}
