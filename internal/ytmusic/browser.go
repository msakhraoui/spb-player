package ytmusic

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

func firefoxProfileDirs() []string {
	var roots []string
	home, _ := os.UserHomeDir()
	cfg, _ := os.UserConfigDir()

	switch runtime.GOOS {
	case "darwin":
		if home != "" {
			app := filepath.Join(home, "Library", "Application Support")
			roots = append(roots,
				filepath.Join(app, "Firefox", "Profiles"),
				filepath.Join(app, "LibreWolf", "Profiles"),
				filepath.Join(app, "zen", "Profiles"),
				filepath.Join(app, "Waterfox", "Profiles"),
				filepath.Join(app, "Floorp", "Profiles"),
			)
		}
	case "windows":
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			roots = append(roots,
				filepath.Join(appdata, "Mozilla", "Firefox", "Profiles"),
				filepath.Join(appdata, "LibreWolf", "Profiles"),
				filepath.Join(appdata, "zen", "Profiles"),
				filepath.Join(appdata, "Waterfox", "Profiles"),
				filepath.Join(appdata, "Floorp", "Profiles"),
			)
		}
	default:
		if home != "" {
			roots = append(roots,
				filepath.Join(home, ".mozilla", "firefox"),
				filepath.Join(home, ".config", "mozilla", "firefox"),
				filepath.Join(home, ".librewolf"),
				filepath.Join(home, ".config", "librewolf", "librewolf"),
				filepath.Join(home, ".zen"),
				filepath.Join(home, ".config", "zen"),
				filepath.Join(home, ".waterfox"),
				filepath.Join(home, ".floorp"),
				filepath.Join(home, ".config", "floorp"),
				// Flatpak / Snap
				filepath.Join(home, ".var", "app", "org.mozilla.firefox", ".mozilla", "firefox"),
				filepath.Join(home, "snap", "firefox", "common", ".mozilla", "firefox"),
				filepath.Join(home, ".var", "app", "io.github.zen_browser.zen", ".zen"),
			)
		}
		if cfg != "" {
			roots = append(roots,
				filepath.Join(cfg, "mozilla", "firefox"),
				filepath.Join(cfg, "librewolf", "librewolf"),
			)
		}
	}

	var dirs []string
	seen := map[string]bool{}
	add := func(dir string) {
		if dir == "" || seen[dir] {
			return
		}
		if _, err := os.Stat(filepath.Join(dir, "cookies.sqlite")); err == nil {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	for _, root := range roots {
		add(root)
		matches, _ := filepath.Glob(filepath.Join(root, "*"))
		for _, m := range matches {
			st, err := os.Stat(m)
			if err == nil && st.IsDir() {
				add(m)
			}
		}
	}

	sort.Slice(dirs, func(i, j int) bool {
		si, err1 := os.Stat(filepath.Join(dirs[i], "cookies.sqlite"))
		sj, err2 := os.Stat(filepath.Join(dirs[j], "cookies.sqlite"))
		if err1 != nil || err2 != nil {
			return false
		}
		return si.ModTime().After(sj.ModTime())
	})
	return dirs
}

// BrowserCookie reads YouTube cookies from the newest Firefox-family profile.
func BrowserCookie() (string, error) {
	profiles := firefoxProfileDirs()
	if len(profiles) == 0 {
		return "", errors.New("no Firefox/LibreWolf/Zen profile found; paste cookie manually with `spb auth`")
	}

	var lastErr error
	for _, dir := range profiles {
		cookie, err := readFirefoxCookies(dir)
		if err == nil && sapisidFromCookie(cookie) != "" {
			return cookie, nil
		}
		lastErr = err
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", errors.New("browser cookies have no SAPISID (sign in to music.youtube.com in Firefox/LibreWolf/Zen)")
}

// RefreshCookie replaces the saved cookie with fresh cookies from the browser.
func RefreshCookie() (bool, error) {
	cookie, err := BrowserCookie()
	if err != nil {
		return false, err
	}
	if err := SaveCookie(cookie); err != nil {
		return false, err
	}
	return true, nil
}

func readFirefoxCookies(profileDir string) (string, error) {
	tmp, err := os.MkdirTemp("", "spb-cookies-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	src := filepath.Join(profileDir, "cookies.sqlite")
	dst := filepath.Join(tmp, "cookies.sqlite")
	if err := copyFile(src, dst); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(src + suffix); err == nil {
			_ = copyFile(src+suffix, dst+suffix)
		}
	}

	db, err := sql.Open("sqlite", dst)
	if err != nil {
		return "", err
	}
	defer db.Close()

	rows, err := db.Query(`SELECT name, value, host, path FROM moz_cookies
		WHERE host = 'youtube.com' OR host LIKE '%.youtube.com'`)
	if err != nil {
		return "", fmt.Errorf("query moz_cookies: %w", err)
	}
	defer rows.Close()

	type ck struct{ name, value, host, path string }
	var cookies []ck
	for rows.Next() {
		var c ck
		if err := rows.Scan(&c.name, &c.value, &c.host, &c.path); err != nil {
			continue
		}
		if c.name == "" || c.value == "" {
			continue
		}
		cookies = append(cookies, c)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(cookies) == 0 {
		return "", errors.New("no youtube.com cookies found in profile")
	}

	sort.Slice(cookies, func(i, j int) bool {
		if len(cookies[i].path) != len(cookies[j].path) {
			return len(cookies[i].path) > len(cookies[j].path)
		}
		return cookies[i].name < cookies[j].name
	})

	seen := map[string]bool{}
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		if seen[c.name] {
			continue
		}
		seen[c.name] = true
		parts = append(parts, c.name+"="+c.value)
	}
	return strings.Join(parts, "; "), nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}
