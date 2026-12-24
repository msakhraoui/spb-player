package spotify

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	accountsBase       = "https://accounts.spotify.com"
	apiBase            = "https://api.spotify.com/v1"
	defaultRedirectURI = "http://127.0.0.1:8888/callback"
	scopes             = "playlist-read-private playlist-read-collaborative"
)

var spotifyHTTPClient = &http.Client{Timeout: 30 * time.Second}

type Token struct {
	ClientID     string    `json:"client_id"`
	RedirectURI  string    `json:"redirect_uri"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	Expiry       time.Time `json:"expiry"`
}

type Track struct {
	Title    string
	Artists  []string
	Duration time.Duration
}

func (t Track) Artist() string {
	return strings.Join(t.Artists, ", ")
}

func (t Track) DurationString() string {
	sec := int(t.Duration / time.Second)
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func configDir() (string, error) {
	if d := os.Getenv("SPB_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "spb-player"), nil
}

func tokenPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "spotify_token.json"), nil
}

func loadToken() (*Token, error) {
	path, err := tokenPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var t Token
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func saveToken(t *Token) error {
	path, err := tokenPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// HasToken reports whether a saved Spotify token exists.
func HasToken() bool {
	tok, err := loadToken()
	if err != nil {
		return false
	}
	if tok.AccessToken == "" && tok.RefreshToken == "" {
		return false
	}
	if tok.RefreshToken != "" {
		return true
	}
	return !tok.Expiry.IsZero() && time.Now().Before(tok.Expiry)
}

// ParsePlaylistID extracts a playlist ID from a Spotify URL, URI, or raw ID.
func ParsePlaylistID(link string) (string, error) {
	s := strings.Trim(strings.TrimSpace(link), `"'`)
	if s == "" {
		return "", errors.New("empty spotify link")
	}

	if strings.HasPrefix(s, "spotify:playlist:") {
		id := strings.TrimPrefix(s, "spotify:playlist:")
		if i := strings.IndexAny(id, "?#"); i >= 0 {
			id = id[:i]
		}
		if validID(id) {
			return id, nil
		}
		return "", fmt.Errorf("invalid spotify playlist id %q", id)
	}

	if u, err := url.Parse(s); err == nil && u.Host != "" {
		if !strings.Contains(strings.ToLower(u.Host), "spotify.com") {
			return "", fmt.Errorf("not a spotify link: %s", link)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i, p := range parts {
			if p == "playlist" && i+1 < len(parts) && validID(parts[i+1]) {
				return parts[i+1], nil
			}
		}
		return "", fmt.Errorf("no playlist id in %s", link)
	}

	if validID(s) {
		return s, nil
	}
	return "", fmt.Errorf("invalid spotify playlist link: %s", link)
}

func validID(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		return false
	}
	return true
}

func randomURLSafe(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func codeChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// Login runs the Authorization Code with PKCE flow and saves the token.
func Login(ctx context.Context, in *bufio.Reader, out io.Writer) error {
	tok, _ := loadToken()
	clientID := ""
	redirectURI := ""
	if tok != nil {
		clientID = tok.ClientID
		redirectURI = tok.RedirectURI
	}
	if clientID == "" {
		clientID = os.Getenv("SPB_SPOTIFY_CLIENT_ID")
	}
	if redirectURI == "" {
		redirectURI = os.Getenv("SPB_SPOTIFY_REDIRECT_URI")
	}
	if redirectURI == "" {
		redirectURI = defaultRedirectURI
	}

	if clientID == "" {
		fmt.Fprint(out, "Spotify Client ID: ")
		line, err := in.ReadString('\n')
		if err != nil && len(strings.TrimSpace(line)) == 0 {
			return fmt.Errorf("read client id: %w", err)
		}
		clientID = strings.TrimSpace(line)
	}
	if clientID == "" {
		return errors.New("spotify client ID is required")
	}

	verifier, err := randomURLSafe(64)
	if err != nil {
		return err
	}
	state, err := randomURLSafe(16)
	if err != nil {
		return err
	}

	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("scope", scopes)
	q.Set("code_challenge_method", "S256")
	q.Set("code_challenge", codeChallenge(verifier))
	authURL := accountsBase + "/authorize?" + q.Encode()

	u, err := url.Parse(redirectURI)
	if err != nil {
		return fmt.Errorf("parse redirect uri: %w", err)
	}
	listenAddr := u.Host
	if listenAddr == "" {
		listenAddr = "127.0.0.1:8888"
	}
	callbackPath := u.Path
	if callbackPath == "" {
		callbackPath = "/"
	}

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", listenAddr, err)
	}

	codeCh := make(chan string, 1)
	errCh := make(chan error, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(callbackPath, func(w http.ResponseWriter, r *http.Request) {
		qq := r.URL.Query()
		if e := qq.Get("error"); e != "" {
			http.Error(w, "Spotify login failed: "+e, http.StatusBadRequest)
			select {
			case errCh <- fmt.Errorf("spotify auth error: %s", e):
			default:
			}
			return
		}
		if qq.Get("state") != state {
			http.Error(w, "state mismatch", http.StatusBadRequest)
			select {
			case errCh <- errors.New("spotify auth state mismatch"):
			default:
			}
			return
		}
		code := qq.Get("code")
		if code == "" {
			http.Error(w, "missing code", http.StatusBadRequest)
			select {
			case errCh <- errors.New("spotify auth: missing code"):
			default:
			}
			return
		}
		fmt.Fprintln(w, "Spotify login complete. You can close this window.")
		select {
		case codeCh <- code:
		default:
		}
	})

	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()

	fmt.Fprintf(out, "Register this Redirect URI in your Spotify app: %s\n", redirectURI)
	fmt.Fprintf(out, "Open this URL to authorize Spotify:\n%s\n\nWaiting for callback...\n", authURL)
	openBrowser(authURL)

	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()

	var code string
	select {
	case code = <-codeCh:
	case err := <-errCh:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("timed out waiting for spotify authorization")
	}

	newTok, err := exchangeCode(ctx, clientID, redirectURI, code, verifier)
	if err != nil {
		return err
	}
	newTok.ClientID = clientID
	newTok.RedirectURI = redirectURI
	if err := saveToken(newTok); err != nil {
		return err
	}
	fmt.Fprintln(out, "Spotify login saved.")
	return nil
}

func exchangeCode(ctx context.Context, clientID, redirectURI, code, verifier string) (*Token, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	form.Set("client_id", clientID)
	form.Set("code_verifier", verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, accountsBase+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := spotifyHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("spotify token exchange: %s: %s", resp.Status, spotifySnippet(b))
	}

	var tr struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(b, &tr); err != nil {
		return nil, err
	}
	if tr.AccessToken == "" {
		return nil, errors.New("spotify token exchange: no access_token")
	}
	return &Token{
		AccessToken:  tr.AccessToken,
		RefreshToken: tr.RefreshToken,
		Expiry:       time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second),
	}, nil
}

func refreshAccessToken(ctx context.Context, tok *Token) error {
	if tok.RefreshToken == "" {
		return errors.New("no refresh token; run `spb auth spotify`")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", tok.RefreshToken)
	form.Set("client_id", tok.ClientID)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, accountsBase+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := spotifyHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("spotify token refresh: %s: %s", resp.Status, spotifySnippet(b))
	}

	var tr struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.Unmarshal(b, &tr); err != nil {
		return err
	}
	if tr.AccessToken == "" {
		return errors.New("spotify token refresh: no access_token")
	}
	tok.AccessToken = tr.AccessToken
	if tr.RefreshToken != "" {
		tok.RefreshToken = tr.RefreshToken
	}
	tok.Expiry = time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second)
	return saveToken(tok)
}

func ensureAccessToken(ctx context.Context, force bool) (*Token, error) {
	tok, err := loadToken()
	if err != nil {
		return nil, fmt.Errorf("spotify not logged in (run `spb auth spotify`): %w", err)
	}
	needRefresh := force || tok.AccessToken == "" ||
		(tok.RefreshToken != "" && !tok.Expiry.IsZero() && time.Now().Add(30*time.Second).After(tok.Expiry))
	if needRefresh {
		if tok.RefreshToken == "" {
			return nil, errors.New("spotify token expired and no refresh token; run `spb auth spotify`")
		}
		if err := refreshAccessToken(ctx, tok); err != nil {
			return nil, err
		}
	}
	return tok, nil
}

func openBrowser(u string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}

func spotifySnippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

type Client struct {
	HTTP *http.Client
}

func NewClient() *Client {
	return &Client{HTTP: spotifyHTTPClient}
}

func (c *Client) doGet(ctx context.Context, u string) ([]byte, int, error) {
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := ensureAccessToken(ctx, attempt == 1)
		if err != nil {
			return nil, 0, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		req.Header.Set("User-Agent", "spb-player/0.1")

		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, 0, err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
		resp.Body.Close()

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return b, resp.StatusCode, fmt.Errorf("spotify GET %s: %s: %s", u, resp.Status, spotifySnippet(b))
		}
		return b, resp.StatusCode, nil
	}
	return nil, 0, errors.New("spotify request failed")
}

// Title returns the Spotify playlist title.
func (c *Client) Title(ctx context.Context, playlistID string) (string, error) {
	u := apiBase + "/playlists/" + url.PathEscape(playlistID) + "?fields=name"
	b, _, err := c.doGet(ctx, u)
	if err != nil {
		return "", err
	}
	var r struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	return r.Name, nil
}

type playlistPage struct {
	Next  string         `json:"next"`
	Items []playlistItem `json:"items"`
}

type playlistItem struct {
	Track *rawTrack `json:"track"`
	Item  *rawTrack `json:"item"`
}

type rawTrack struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	DurationMS int    `json:"duration_ms"`
	IsLocal    bool   `json:"is_local"`
	Artists    []struct {
		Name string `json:"name"`
	} `json:"artists"`
}

// Tracks returns playlist tracks in order, following pagination.
func (c *Client) Tracks(ctx context.Context, playlistID string) ([]Track, error) {
	if playlistID == "" {
		return nil, errors.New("empty spotify playlist id")
	}

	next := apiBase + "/playlists/" + url.PathEscape(playlistID) + "/items?limit=100&offset=0"
	fallbackTried := false
	var out []Track

	for next != "" {
		b, status, err := c.doGet(ctx, next)
		if err != nil {
			if status == http.StatusNotFound && !fallbackTried {
				fallbackTried = true
				next = apiBase + "/playlists/" + url.PathEscape(playlistID) + "/tracks?limit=100&offset=0"
				continue
			}
			return nil, err
		}

		var page playlistPage
		if err := json.Unmarshal(b, &page); err != nil {
			return nil, fmt.Errorf("decode spotify playlist page: %w", err)
		}

		for _, it := range page.Items {
			raw := it.Item
			if raw == nil {
				raw = it.Track
			}
			if raw == nil || raw.IsLocal || raw.Name == "" {
				continue
			}
			if raw.Type != "" && raw.Type != "track" {
				continue
			}
			if raw.DurationMS <= 0 {
				continue
			}

			artists := make([]string, 0, len(raw.Artists))
			for _, a := range raw.Artists {
				if a.Name != "" {
					artists = append(artists, a.Name)
				}
			}
			out = append(out, Track{
				Title:    raw.Name,
				Artists:  artists,
				Duration: time.Duration(raw.DurationMS) * time.Millisecond,
			})
		}

		next = page.Next
	}
	return out, nil
}
