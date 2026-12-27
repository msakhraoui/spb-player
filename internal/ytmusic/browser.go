package ytmusic

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type BrowserInfo struct {
	ID   string
	Name string
	Kind string
}

type BrowserProfile struct {
	BrowserID   string
	BrowserName string
	Kind        string
	Profile     string
	ProfileName string
	Account     string
	Dir         string
	DBPath      string
	UserData    string
	Mtime       time.Time
}

func (p BrowserProfile) Key() string {
	return p.BrowserID + ":" + p.Dir
}

func (p BrowserProfile) DisplayName() string {
	name := p.BrowserName
	if p.ProfileName != "" && p.ProfileName != p.Profile && !strings.Contains(name, p.ProfileName) {
		name += " · " + p.ProfileName
	}
	if p.Account != "" && !strings.Contains(name, p.Account) {
		name += " — " + p.Account
	}
	return name
}

func SupportedBrowsers() []BrowserInfo {
	return []BrowserInfo{
		{ID: "firefox", Name: "Firefox", Kind: "firefox"},
		{ID: "librewolf", Name: "LibreWolf", Kind: "firefox"},
		{ID: "zen", Name: "Zen Browser", Kind: "firefox"},
		{ID: "waterfox", Name: "Waterfox", Kind: "firefox"},
		{ID: "floorp", Name: "Floorp", Kind: "firefox"},
		{ID: "chrome", Name: "Chrome", Kind: "chromium"},
		{ID: "chromium", Name: "Chromium", Kind: "chromium"},
		{ID: "brave", Name: "Brave", Kind: "chromium"},
		{ID: "edge", Name: "Microsoft Edge", Kind: "chromium"},
		{ID: "vivaldi", Name: "Vivaldi", Kind: "chromium"},
		{ID: "opera", Name: "Opera", Kind: "chromium"},
	}
}

type browserProfile struct {
	browserID   string
	browserName string
	kind        string
	profile     string
	profileName string
	account     string
	dir         string
	dbPath      string
	userData    string
	mtime       time.Time
}

type rootEntry struct {
	id   string
	name string
	dir  string
}

type rawCookie struct {
	name  string
	value string
	host  string
	path  string
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

func PreferredBrowserPath() (string, error) {
	if p := os.Getenv("SPB_BROWSER_FILE"); p != "" {
		return p, nil
	}
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "browser"), nil
}

func LoadPreferredBrowser() string {
	p, err := PreferredBrowserPath()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func SavePreferredBrowser(id string) error {
	p, err := PreferredBrowserPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(strings.TrimSpace(id)+"\n"), 0o600)
}

func firefoxRoots() []rootEntry {
	home := homeDir()
	cfg, _ := os.UserConfigDir()
	var roots []rootEntry
	add := func(id, name, dir string) {
		if dir != "" {
			roots = append(roots, rootEntry{id: id, name: name, dir: dir})
		}
	}

	switch runtime.GOOS {
	case "darwin":
		if home != "" {
			app := filepath.Join(home, "Library", "Application Support")
			add("firefox", "Firefox", filepath.Join(app, "Firefox", "Profiles"))
			add("librewolf", "LibreWolf", filepath.Join(app, "LibreWolf", "Profiles"))
			add("zen", "Zen Browser", filepath.Join(app, "zen", "Profiles"))
			add("waterfox", "Waterfox", filepath.Join(app, "Waterfox", "Profiles"))
			add("floorp", "Floorp", filepath.Join(app, "Floorp", "Profiles"))
		}
	case "windows":
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			add("firefox", "Firefox", filepath.Join(appdata, "Mozilla", "Firefox", "Profiles"))
			add("librewolf", "LibreWolf", filepath.Join(appdata, "LibreWolf", "Profiles"))
			add("zen", "Zen Browser", filepath.Join(appdata, "zen", "Profiles"))
			add("waterfox", "Waterfox", filepath.Join(appdata, "Waterfox", "Profiles"))
			add("floorp", "Floorp", filepath.Join(appdata, "Floorp", "Profiles"))
		}
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			add("firefox", "Firefox", filepath.Join(local, "Mozilla", "Firefox", "Profiles"))
		}
	default:
		if home != "" {
			add("firefox", "Firefox", filepath.Join(home, ".mozilla", "firefox"))
			add("firefox", "Firefox", filepath.Join(home, ".config", "mozilla", "firefox"))
			add("librewolf", "LibreWolf", filepath.Join(home, ".librewolf"))
			add("librewolf", "LibreWolf", filepath.Join(home, ".config", "librewolf", "librewolf"))
			add("zen", "Zen Browser", filepath.Join(home, ".zen"))
			add("zen", "Zen Browser", filepath.Join(home, ".config", "zen"))
			add("waterfox", "Waterfox", filepath.Join(home, ".waterfox"))
			add("floorp", "Floorp", filepath.Join(home, ".floorp"))
			add("floorp", "Floorp", filepath.Join(home, ".config", "floorp"))
			add("firefox", "Firefox (Flatpak)", filepath.Join(home, ".var", "app", "org.mozilla.firefox", ".mozilla", "firefox"))
			add("firefox", "Firefox (Snap)", filepath.Join(home, "snap", "firefox", "common", ".mozilla", "firefox"))
			add("zen", "Zen Browser (Flatpak)", filepath.Join(home, ".var", "app", "io.github.zen_browser.zen", ".zen"))
		}
		if cfg != "" {
			add("firefox", "Firefox", filepath.Join(cfg, "mozilla", "firefox"))
			add("librewolf", "LibreWolf", filepath.Join(cfg, "librewolf", "librewolf"))
		}
	}
	return roots
}

func chromiumRoots() []rootEntry {
	home := homeDir()
	cfg, _ := os.UserConfigDir()
	var roots []rootEntry
	add := func(id, name, dir string) {
		if dir != "" {
			roots = append(roots, rootEntry{id: id, name: name, dir: dir})
		}
	}

	switch runtime.GOOS {
	case "darwin":
		if home != "" {
			app := filepath.Join(home, "Library", "Application Support")
			add("chrome", "Chrome", filepath.Join(app, "Google", "Chrome"))
			add("chromium", "Chromium", filepath.Join(app, "Chromium"))
			add("brave", "Brave", filepath.Join(app, "BraveSoftware", "Brave-Browser"))
			add("edge", "Microsoft Edge", filepath.Join(app, "Microsoft Edge"))
			add("vivaldi", "Vivaldi", filepath.Join(app, "Vivaldi"))
			add("opera", "Opera", filepath.Join(app, "com.operasoftware.Opera"))
		}
	case "windows":
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			add("chrome", "Chrome", filepath.Join(local, "Google", "Chrome", "User Data"))
			add("chromium", "Chromium", filepath.Join(local, "Chromium", "User Data"))
			add("brave", "Brave", filepath.Join(local, "BraveSoftware", "Brave-Browser", "User Data"))
			add("edge", "Microsoft Edge", filepath.Join(local, "Microsoft", "Edge", "User Data"))
			add("vivaldi", "Vivaldi", filepath.Join(local, "Vivaldi", "User Data"))
		}
		if appdata := os.Getenv("APPDATA"); appdata != "" {
			add("opera", "Opera", filepath.Join(appdata, "Opera Software", "Opera Stable"))
		}
	default:
		if home != "" {
			add("chrome", "Chrome", filepath.Join(home, ".config", "google-chrome"))
			add("chromium", "Chromium", filepath.Join(home, ".config", "chromium"))
			add("brave", "Brave", filepath.Join(home, ".config", "BraveSoftware", "Brave-Browser"))
			add("edge", "Microsoft Edge", filepath.Join(home, ".config", "microsoft-edge"))
			add("vivaldi", "Vivaldi", filepath.Join(home, ".config", "vivaldi"))
			add("opera", "Opera", filepath.Join(home, ".config", "opera"))
			add("chrome", "Chrome (Flatpak)", filepath.Join(home, ".var", "app", "com.google.Chrome", "config", "google-chrome"))
			add("chromium", "Chromium (Flatpak)", filepath.Join(home, ".var", "app", "org.chromium.Chromium", "config", "chromium"))
			add("brave", "Brave (Flatpak)", filepath.Join(home, ".var", "app", "com.brave.Browser", "config", "BraveSoftware", "Brave-Browser"))
			add("edge", "Microsoft Edge (Flatpak)", filepath.Join(home, ".var", "app", "com.microsoft.Edge", "config", "microsoft-edge"))
			add("vivaldi", "Vivaldi (Flatpak)", filepath.Join(home, ".var", "app", "com.vivaldi.Vivaldi", "config", "vivaldi"))
			add("chromium", "Chromium (Snap)", filepath.Join(home, "snap", "chromium", "common", "chromium"))
			add("brave", "Brave (Snap)", filepath.Join(home, "snap", "brave", "current", ".config", "BraveSoftware", "Brave-Browser"))
			add("brave", "Brave (Snap)", filepath.Join(home, "snap", "brave", "common", ".config", "BraveSoftware", "Brave-Browser"))
			add("chrome", "Chrome (Snap)", filepath.Join(home, "snap", "chrome", "current", ".config", "google-chrome"))
			add("edge", "Microsoft Edge (Snap)", filepath.Join(home, "snap", "microsoft-edge", "current", ".config", "microsoft-edge"))
		}
		if cfg != "" {
			add("chrome", "Chrome", filepath.Join(cfg, "google-chrome"))
			add("chromium", "Chromium", filepath.Join(cfg, "chromium"))
			add("brave", "Brave", filepath.Join(cfg, "BraveSoftware", "Brave-Browser"))
			add("edge", "Microsoft Edge", filepath.Join(cfg, "microsoft-edge"))
			add("vivaldi", "Vivaldi", filepath.Join(cfg, "vivaldi"))
			add("opera", "Opera", filepath.Join(cfg, "opera"))
		}
	}
	return roots
}

type chromiumInfo struct {
	Name     string
	UserName string
}

func readChromiumInfoCache(userDataDir string) map[string]chromiumInfo {
	out := map[string]chromiumInfo{}
	b, err := os.ReadFile(filepath.Join(userDataDir, "Local State"))
	if err != nil {
		return out
	}
	var root struct {
		Profile struct {
			InfoCache map[string]struct {
				Name     string `json:"name"`
				UserName string `json:"user_name"`
			} `json:"info_cache"`
		} `json:"profile"`
	}
	if json.Unmarshal(b, &root) != nil {
		return out
	}
	for k, v := range root.Profile.InfoCache {
		out[k] = chromiumInfo{Name: v.Name, UserName: v.UserName}
	}
	return out
}

func readFirefoxProfileNames(rootDir string) map[string]string {
	out := map[string]string{}
	candidates := []string{
		filepath.Join(rootDir, "profiles.ini"),
		filepath.Join(filepath.Dir(rootDir), "profiles.ini"),
	}
	for _, path := range candidates {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var section string
		var curPath, curName string
		flush := func() {
			if curPath != "" {
				base := filepath.Base(curPath)
				if curName != "" {
					out[base] = curName
				}
			}
			curPath, curName = "", ""
		}
		for _, raw := range strings.Split(string(b), "\n") {
			line := strings.TrimSpace(raw)
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				flush()
				section = line[1 : len(line)-1]
				continue
			}
			if !strings.HasPrefix(section, "Profile") {
				continue
			}
			if strings.HasPrefix(line, "Name=") {
				curName = strings.TrimPrefix(line, "Name=")
			} else if strings.HasPrefix(line, "Path=") {
				curPath = strings.TrimPrefix(line, "Path=")
			}
		}
		flush()
		if len(out) > 0 {
			return out
		}
	}
	return out
}

func fileMtime(path string) time.Time {
	var latest time.Time
	for _, p := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		if st, err := os.Stat(p); err == nil {
			if st.ModTime().After(latest) {
				latest = st.ModTime()
			}
		}
	}
	return latest
}

func canonicalDir(dir string) string {
	c := filepath.Clean(dir)
	if r, err := filepath.EvalSymlinks(c); err == nil {
		return filepath.Clean(r)
	}
	return c
}

func discoverProfiles() []browserProfile {
	var profiles []browserProfile
	seenDirs := map[string]bool{}

	addProfile := func(p browserProfile) {
		key := canonicalDir(p.dbPath)
		if seenDirs[key] {
			return
		}
		seenDirs[key] = true
		profiles = append(profiles, p)
	}

	for _, root := range firefoxRoots() {
		friendly := readFirefoxProfileNames(root.dir)
		var candidates []string
		if _, err := os.Stat(filepath.Join(root.dir, "cookies.sqlite")); err == nil {
			candidates = append(candidates, root.dir)
		}
		matches, _ := filepath.Glob(filepath.Join(root.dir, "*"))
		for _, m := range matches {
			st, err := os.Stat(m)
			if err != nil || !st.IsDir() {
				continue
			}
			if _, err := os.Stat(filepath.Join(m, "cookies.sqlite")); err == nil {
				candidates = append(candidates, m)
			}
		}
		for _, dir := range candidates {
			db := filepath.Join(dir, "cookies.sqlite")
			profName := filepath.Base(dir)
			display := fmt.Sprintf("%s (%s)", root.name, profName)
			addProfile(browserProfile{
				browserID:   root.id,
				browserName: display,
				kind:        "firefox",
				profile:     profName,
				profileName: friendly[profName],
				dir:         dir,
				dbPath:      db,
				mtime:       fileMtime(db),
			})
		}
	}

	for _, root := range chromiumRoots() {
		st, err := os.Stat(root.dir)
		if err != nil || !st.IsDir() {
			continue
		}
		infoCache := readChromiumInfoCache(root.dir)

		var profileDirs []string
		addDir := func(d string) {
			if d == "" {
				return
			}
			if _, err := os.Stat(d); err == nil {
				profileDirs = append(profileDirs, d)
			}
		}
		if _, err := os.Stat(filepath.Join(root.dir, "Cookies")); err == nil {
			addDir(root.dir)
		} else if _, err := os.Stat(filepath.Join(root.dir, "Network", "Cookies")); err == nil {
			addDir(root.dir)
		}
		addDir(filepath.Join(root.dir, "Default"))
		if matches, _ := filepath.Glob(filepath.Join(root.dir, "Profile *")); len(matches) > 0 {
			for _, m := range matches {
				addDir(m)
			}
		}
		addDir(filepath.Join(root.dir, "Guest Profile"))

		for _, pd := range profileDirs {
			var db string
			for _, rel := range []string{
				filepath.Join("Network", "Cookies"),
				"Cookies",
			} {
				p := filepath.Join(pd, rel)
				if _, err := os.Stat(p); err == nil {
					db = p
					break
				}
			}
			if db == "" {
				continue
			}
			profName := filepath.Base(pd)
			display := fmt.Sprintf("%s (%s)", root.name, profName)
			ci := infoCache[profName]
			userData := root.dir
			if _, err := os.Stat(filepath.Join(pd, "Local State")); err == nil {
				userData = pd
			}
			addProfile(browserProfile{
				browserID:   root.id,
				browserName: display,
				kind:        "chromium",
				profile:     profName,
				profileName: ci.Name,
				account:     ci.UserName,
				dir:         pd,
				dbPath:      db,
				userData:    userData,
				mtime:       fileMtime(db),
			})
		}
	}

	sort.Slice(profiles, func(i, j int) bool {
		return profiles[i].mtime.After(profiles[j].mtime)
	})
	return profiles
}

func ListBrowserProfiles() []BrowserProfile {
	raw := discoverProfiles()
	out := make([]BrowserProfile, 0, len(raw))
	for _, p := range raw {
		out = append(out, BrowserProfile{
			BrowserID:   p.browserID,
			BrowserName: p.browserName,
			Kind:        p.kind,
			Profile:     p.profile,
			ProfileName: p.profileName,
			Account:     p.account,
			Dir:         p.dir,
			DBPath:      p.dbPath,
			UserData:    p.userData,
			Mtime:       p.mtime,
		})
	}
	return out
}

func DetectedBrowserCounts() map[string]int {
	counts := map[string]int{}
	for _, p := range discoverProfiles() {
		counts[p.browserID]++
	}
	return counts
}

func matchesProfile(p browserProfile, want string) bool {
	w := strings.TrimSpace(want)
	if w == "" {
		return true
	}
	if strings.Contains(w, ":") {
		parts := strings.SplitN(w, ":", 2)
		bid, spec := parts[0], parts[1]
		if !strings.EqualFold(p.browserID, bid) {
			return false
		}
		return canonicalDir(spec) == canonicalDir(p.dir)
	}
	return strings.EqualFold(p.browserID, w)
}

func BrowserCookieFor(browser string) (string, string, error) {
	profiles := discoverProfiles()
	var filtered []browserProfile
	for _, p := range profiles {
		if matchesProfile(p, browser) {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 0 {
		return "", "", fmt.Errorf("no %s profile with cookies found", browser)
	}

	if strings.Contains(browser, ":") && len(filtered) > 1 {
		filtered = filtered[:1]
	}

	var lastErr error
	for _, p := range filtered {
		var (
			cookie string
			err    error
		)
		switch p.kind {
		case "firefox":
			cookie, err = readFirefoxCookiesForDomain(p.dbPath, "youtube.com")
		case "chromium":
			cookie, err = readChromiumCookiesForDomain(p.dbPath, p.browserID, p.userData, "youtube.com")
		}
		if err == nil && sapisidFromCookie(cookie) != "" {
			display := p.browserName
			if p.account != "" {
				display += " — " + p.account
			}
			return cookie, display, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr != nil {
		return "", "", lastErr
	}
	return "", "", fmt.Errorf("%s cookies have no SAPISID (sign in to music.youtube.com in %s)", browser, browser)
}

func ProfileGoogleCookie(p BrowserProfile) (string, error) {
	switch p.Kind {
	case "firefox":
		return readFirefoxCookiesForDomain(p.DBPath, "google.com")
	case "chromium":
		return readChromiumCookiesForDomain(p.DBPath, p.BrowserID, p.UserData, "google.com")
	}
	return "", fmt.Errorf("unknown browser kind %q", p.Kind)
}

func BrowserCookie() (string, error) {
	cookie, _, err := BrowserCookieWithSource()
	return cookie, err
}

func BrowserCookieWithSource() (string, string, error) {
	if pref := LoadPreferredBrowser(); pref != "" {
		if pref == "manual" {
			return "", "", errors.New("cookie is managed manually; use `spb auth` to replace it")
		}
		return BrowserCookieFor(pref)
	}

	profiles := discoverProfiles()
	if len(profiles) == 0 {
		return "", "", errors.New("no supported browser profile found; use `spb auth` to choose or paste manually")
	}

	var lastErr error
	for _, p := range profiles {
		var (
			cookie string
			err    error
		)
		switch p.kind {
		case "firefox":
			cookie, err = readFirefoxCookiesForDomain(p.dbPath, "youtube.com")
		case "chromium":
			cookie, err = readChromiumCookiesForDomain(p.dbPath, p.browserID, p.userData, "youtube.com")
		}
		if err == nil && sapisidFromCookie(cookie) != "" {
			display := p.browserName
			if p.account != "" {
				display += " — " + p.account
			}
			return cookie, display, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr != nil {
		return "", "", lastErr
	}
	return "", "", errors.New("browser cookies have no SAPISID (sign in to music.youtube.com)")
}

func RefreshCookie() (bool, error) {
	if pref := LoadPreferredBrowser(); pref == "manual" {
		return false, errors.New("cookie is managed manually; not auto-refreshing")
	}
	cookie, err := BrowserCookie()
	if err != nil {
		return false, err
	}
	if err := SaveCookie(cookie); err != nil {
		return false, err
	}
	return true, nil
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o600)
}

func joinCookies(cookies []rawCookie) string {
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
	return strings.Join(parts, "; ")
}

func readFirefoxCookiesForDomain(dbPath, domain string) (string, error) {
	tmp, err := os.MkdirTemp("", "spb-cookies-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	dst := filepath.Join(tmp, "cookies.sqlite")
	if err := copyFile(dbPath, dst); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(dbPath + suffix); err == nil {
			_ = copyFile(dbPath+suffix, dst+suffix)
		}
	}

	db, err := sql.Open("sqlite", dst)
	if err != nil {
		return "", err
	}
	defer db.Close()

	rows, err := db.Query(`SELECT name, value, host, path FROM moz_cookies
		WHERE host = ? OR host LIKE ?`, domain, "%."+domain)
	if err != nil {
		return "", fmt.Errorf("query moz_cookies: %w", err)
	}
	defer rows.Close()

	var cookies []rawCookie
	for rows.Next() {
		var c rawCookie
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
		return "", fmt.Errorf("no %s cookies found in Firefox profile", domain)
	}
	return joinCookies(cookies), nil
}

func readChromiumCookiesForDomain(dbPath, browserID, userData, domain string) (string, error) {
	tmp, err := os.MkdirTemp("", "spb-chromium-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	dst := filepath.Join(tmp, "Cookies")
	if err := copyFile(dbPath, dst); err != nil {
		return "", err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(dbPath + suffix); err == nil {
			_ = copyFile(dbPath+suffix, dst+suffix)
		}
	}

	db, err := sql.Open("sqlite", dst)
	if err != nil {
		return "", err
	}
	defer db.Close()

	rows, err := db.Query(`SELECT host_key, name, value, encrypted_value, path FROM cookies
		WHERE host_key = ? OR host_key LIKE ?`, domain, "%."+domain)
	if err != nil {
		return "", fmt.Errorf("query chromium cookies: %w", err)
	}
	defer rows.Close()

	important := map[string]bool{
		"SAPISID":           true,
		"__Secure-3PAPISID": true,
		"__Secure-1PAPISID": true,
		"__Secure-1PSIDTS":  true,
		"__Secure-3PSIDTS":  true,
		"LOGIN_INFO":        true,
	}
	var failedImportant []string
	var cookies []rawCookie
	var decryptErr error

	for rows.Next() {
		var hostKey, name, value, path string
		var enc []byte
		if err := rows.Scan(&hostKey, &name, &value, &enc, &path); err != nil {
			continue
		}
		if name == "" {
			continue
		}
		if value == "" && len(enc) > 0 {
			dec, err := decryptChromiumValue(enc, hostKey, browserID, userData)
			if err != nil {
				decryptErr = err
				if important[name] {
					failedImportant = append(failedImportant, name)
				}
				continue
			}
			value = dec
		}
		if value == "" {
			continue
		}
		cookies = append(cookies, rawCookie{name: name, value: value, host: hostKey, path: path})
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(failedImportant) > 0 {
		return "", fmt.Errorf("could not decrypt %s cookies (%s): %v — set SPB_CHROME_PASSWORD or paste manually", browserID, strings.Join(failedImportant, ", "), decryptErr)
	}
	if len(cookies) == 0 {
		if decryptErr != nil {
			return "", fmt.Errorf("could not decrypt %s cookies: %w", browserID, decryptErr)
		}
		return "", fmt.Errorf("no %s cookies found in %s profile", domain, browserID)
	}
	res := joinCookies(cookies)
	if domain == "youtube.com" && sapisidFromCookie(res) == "" {
		return "", fmt.Errorf("%s cookies have no SAPISID (sign in to music.youtube.com in %s)", browserID, browserID)
	}
	return res, nil
}
