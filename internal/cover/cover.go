package cover

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	client    = &http.Client{Timeout: 10 * time.Second}
	mu        sync.Mutex
	imgCache  = map[string]image.Image{}
	failUntil = map[string]time.Time{}
)

// Fetch downloads and decodes the cover image for videoID, trying thumbURL
// first and falling back to YouTube's i.ytimg.com thumbnails.
func Fetch(ctx context.Context, videoID, thumbURL string) (image.Image, error) {
	if videoID == "" {
		return nil, fmt.Errorf("empty video id")
	}
	mu.Lock()
	if img, ok := imgCache[videoID]; ok {
		mu.Unlock()
		return img, nil
	}
	if t, ok := failUntil[videoID]; ok && time.Now().Before(t) {
		mu.Unlock()
		return nil, fmt.Errorf("cover temporarily unavailable")
	}
	mu.Unlock()

	var urls []string
	if thumbURL != "" {
		urls = append(urls, thumbURL)
	}
	urls = append(urls,
		"https://i.ytimg.com/vi/"+videoID+"/hqdefault.jpg",
		"https://i.ytimg.com/vi/"+videoID+"/mqdefault.jpg",
	)

	var lastErr error
	for _, u := range urls {
		img, err := downloadImage(ctx, u)
		if err == nil {
			mu.Lock()
			imgCache[videoID] = img
			mu.Unlock()
			return img, nil
		}
		lastErr = err
	}
	mu.Lock()
	failUntil[videoID] = time.Now().Add(30 * time.Second)
	mu.Unlock()
	return nil, lastErr
}

func downloadImage(ctx context.Context, u string) (image.Image, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
	req.Header.Set("Accept", "image/jpeg,image/png,image/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cover: %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return img, nil
}

// Render converts img into rows lines of half-block ANSI truecolor, each line
// cols visible cells wide (2 vertical pixels per text row). Lines end with
// ANSI reset.
func Render(img image.Image, cols, rows int) []string {
	if img == nil || cols <= 0 || rows <= 0 {
		return nil
	}
	pixH := rows * 2
	grid := sample(img, cols, pixH)
	if grid == nil {
		return nil
	}
	out := make([]string, rows)
	for r := 0; r < rows; r++ {
		var b strings.Builder
		topRow := grid[r*2]
		botRow := grid[r*2+1]
		for c := 0; c < cols; c++ {
			top := topRow[c]
			bot := botRow[c]
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀",
				top.R, top.G, top.B, bot.R, bot.G, bot.B)
		}
		b.WriteString("\x1b[0m")
		out[r] = b.String()
	}
	return out
}

func sample(img image.Image, pixW, pixH int) [][]color.RGBA {
	b := img.Bounds()
	bw, bh := b.Dx(), b.Dy()
	if bw <= 0 || bh <= 0 {
		return nil
	}
	grid := make([][]color.RGBA, pixH)
	for y := 0; y < pixH; y++ {
		row := make([]color.RGBA, pixW)
		y0 := b.Min.Y + y*bh/pixH
		y1 := b.Min.Y + (y+1)*bh/pixH
		if y1 <= y0 {
			y1 = y0 + 1
		}
		if y1 > b.Max.Y {
			y1 = b.Max.Y
		}
		for x := 0; x < pixW; x++ {
			x0 := b.Min.X + x*bw/pixW
			x1 := b.Min.X + (x+1)*bw/pixW
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if x1 > b.Max.X {
				x1 = b.Max.X
			}
			var sr, sg, sb, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					r, g, bl, _ := img.At(xx, yy).RGBA()
					sr += uint64(r)
					sg += uint64(g)
					sb += uint64(bl)
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			row[x] = color.RGBA{
				R: uint8((sr / n) >> 8),
				G: uint8((sg / n) >> 8),
				B: uint8((sb / n) >> 8),
				A: 255,
			}
		}
		grid[y] = row
	}
	return grid
}
