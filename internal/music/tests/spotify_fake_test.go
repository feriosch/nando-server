package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/feriosch/nando-server/internal/music"
)

// The fake Spotify app's credentials, and the code its consent page gives.
const (
	spotifyClientID     = "spotify-test-client"
	spotifyClientSecret = "spotify-test-secret"
	spotifyCode         = "spotify-consent-code"
	redirectURL         = "https://api.example.com/api/music/spotify/callback"
)

// fakeSpotify is Spotify's accounts service, at its URL, and its Web API,
// under /v1: it hands out tokens, keeps playlists, answers with the failures
// a test sets, and records every request.
type fakeSpotify struct {
	URL string
	t   *testing.T

	mu        sync.Mutex
	playlists map[string]*fakePlaylist
	created   int
	// issued counts the tokens handed out, to name each one apart.
	issued int
	// access are the access tokens the Web API accepts.
	access map[string]bool
	// refresh is the refresh token the accounts service accepts, if any.
	refresh string
	// expiresIn is how long a new access token lasts, in seconds.
	expiresIn int
	// refuseRefresh answers every refresh with invalid_grant.
	refuseRefresh bool
	// failures answer the next Web API requests, one each, before
	// failAll does.
	failures []fakeFailure
	// failAll, if not 0, answers every Web API request after failures.
	failAll  int
	requests []fakeRequest
	// held, while not nil, keeps every playlist items request waiting
	// until it is closed, telling arrived of each.
	held    chan struct{}
	arrived chan struct{}
	// holdOne holds only the next such request.
	holdOne bool
}

// fakePlaylist is a playlist in the Owner's Spotify.
type fakePlaylist struct {
	Name        string
	Public      bool
	Description string
	URIs        []string
}

// fakeFailure is a status the fake answers a request with, and its
// Retry-After header, if any.
type fakeFailure struct {
	status     int
	retryAfter string
}

// fakeRequest is a request the fake got: its method and path, the grant
// type of a token request, and how many URIs a playlist change sent.
type fakeRequest struct {
	Method, Path, Grant string
	URIs                int
}

func (r fakeRequest) String() string { return r.Method + " " + r.Path }

func newFakeSpotify(t *testing.T) *fakeSpotify {
	t.Helper()
	f := &fakeSpotify{t: t, playlists: map[string]*fakePlaylist{}, access: map[string]bool{}, expiresIn: 3600}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	f.URL = server.URL
	return f
}

// config is music.Config pointing at the fake.
func (f *fakeSpotify) config() music.Config {
	return music.Config{
		SpotifyClientID: spotifyClientID, SpotifyClientSecret: spotifyClientSecret,
		SpotifyAccountsURL: f.URL, SpotifyAPIURL: f.URL + "/v1",
		RedirectURL: redirectURL, WebURL: webOrigin,
	}
}

func (f *fakeSpotify) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/token" {
		f.token(w, r)
		return
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/v1")
	if !ok {
		http.NotFound(w, r)
		return
	}
	isItems := strings.HasSuffix(path, "/items")
	f.mu.Lock()
	held, arrived := f.held, f.arrived
	f.mu.Unlock()
	if isItems && held != nil {
		f.mu.Lock()
		if f.holdOne {
			// Only this request waits.
			f.held, f.holdOne = nil, false
		}
		f.mu.Unlock()
		select {
		case arrived <- struct{}{}:
		default:
		}
		<-held
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	request := fakeRequest{Method: r.Method, Path: r.URL.Path}
	defer func() { f.requests = append(f.requests, request) }()
	if !f.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] {
		writeJSON(w, http.StatusUnauthorized, `{"error":{"status":401,"message":"The access token expired"}}`)
		return
	}
	if len(f.failures) > 0 {
		failure := f.failures[0]
		f.failures = f.failures[1:]
		if failure.retryAfter != "" {
			w.Header().Set("Retry-After", failure.retryAfter)
		}
		writeJSON(w, failure.status, fmt.Sprintf(`{"error":{"status":%d,"message":"made-up failure"}}`, failure.status))
		return
	}
	if f.failAll != 0 {
		writeJSON(w, f.failAll, fmt.Sprintf(`{"error":{"status":%d,"message":"made-up failure"}}`, f.failAll))
		return
	}

	if path == "/me/playlists" && r.Method == http.MethodPost {
		var body struct {
			Name        string `json:"name"`
			Public      *bool  `json:"public"`
			Description string `json:"description"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" || body.Public == nil {
			writeJSON(w, http.StatusBadRequest, `{"error":{"status":400,"message":"bad playlist"}}`)
			return
		}
		f.created++
		id := fmt.Sprintf("playlist%04d", f.created)
		f.playlists[id] = &fakePlaylist{Name: body.Name, Public: *body.Public, Description: body.Description}
		writeJSON(w, http.StatusCreated, fmt.Sprintf(`{"id":%q,"name":%q}`, id, body.Name))
		return
	}
	id, ok := strings.CutPrefix(strings.TrimSuffix(path, "/items"), "/playlists/")
	playlist := f.playlists[id]
	if !isItems || !ok {
		http.NotFound(w, r)
		return
	}
	if playlist == nil {
		writeJSON(w, http.StatusNotFound, `{"error":{"status":404,"message":"Resource not found"}}`)
		return
	}
	switch r.Method {
	case http.MethodGet:
		f.readItems(w, r, playlist)
	case http.MethodPost:
		var body struct {
			URIs []string `json:"uris"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.URIs) == 0 || len(body.URIs) > 100 {
			writeJSON(w, http.StatusBadRequest, `{"error":{"status":400,"message":"send 1 to 100 uris"}}`)
			return
		}
		request.URIs = len(body.URIs)
		playlist.URIs = append(playlist.URIs, body.URIs...)
		writeJSON(w, http.StatusCreated, `{"snapshot_id":"made-up"}`)
	case http.MethodDelete:
		var body struct {
			Items []struct {
				URI string `json:"uri"`
			} `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Items) == 0 || len(body.Items) > 100 {
			writeJSON(w, http.StatusBadRequest, `{"error":{"status":400,"message":"send 1 to 100 items"}}`)
			return
		}
		request.URIs = len(body.Items)
		for _, item := range body.Items {
			playlist.URIs = slices.DeleteFunc(playlist.URIs, func(uri string) bool { return uri == item.URI })
		}
		writeJSON(w, http.StatusOK, `{"snapshot_id":"made-up"}`)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// readItems answers a page of playlist's items, at most 50, as Development
// Mode does: the track under item, or under track in the older shape, which
// the fake gives every other item.
func (f *fakeSpotify) readItems(w http.ResponseWriter, r *http.Request, playlist *fakePlaylist) {
	limit, offset := 20, 0
	if l := r.URL.Query().Get("limit"); l != "" {
		limit, _ = strconv.Atoi(l)
	}
	if o := r.URL.Query().Get("offset"); o != "" {
		offset, _ = strconv.Atoi(o)
	}
	if limit < 1 || limit > 50 || offset < 0 {
		writeJSON(w, http.StatusBadRequest, `{"error":{"status":400,"message":"Invalid limit"}}`)
		return
	}
	items := []map[string]any{}
	for i := offset; i < min(offset+limit, len(playlist.URIs)); i++ {
		key := "item"
		if i%2 == 1 {
			key = "track"
		}
		items = append(items, map[string]any{"added_at": "2026-12-01T00:00:00Z", key: map[string]any{"type": "track", "uri": playlist.URIs[i]}})
	}
	var next *string
	if offset+limit < len(playlist.URIs) {
		u := fmt.Sprintf("%s%s?offset=%d&limit=%d", f.URL, r.URL.Path, offset+limit, limit)
		next = &u
	}
	body, _ := json.Marshal(map[string]any{"items": items, "next": next, "total": len(playlist.URIs), "limit": limit, "offset": offset})
	writeJSON(w, http.StatusOK, string(body))
}

// token answers the accounts service's /api/token: the code exchange and the
// refresh, both with the app's credentials in Basic auth.
func (f *fakeSpotify) token(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	grant := r.PostFormValue("grant_type")
	f.requests = append(f.requests, fakeRequest{Method: r.Method, Path: r.URL.Path, Grant: grant})
	if id, secret, ok := r.BasicAuth(); !ok || id != spotifyClientID || secret != spotifyClientSecret || r.Method != http.MethodPost {
		writeJSON(w, http.StatusUnauthorized, `{"error":"invalid_client"}`)
		return
	}
	f.issued++
	access := fmt.Sprintf("access-token-%d", f.issued)
	switch {
	case grant == "authorization_code" && r.PostFormValue("code") == spotifyCode && r.PostFormValue("redirect_uri") == redirectURL:
		f.refresh = fmt.Sprintf("refresh-token-%d", f.issued)
		f.access[access] = true
		writeJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q,"token_type":"Bearer","expires_in":%d,"refresh_token":%q,"scope":"playlist-read-private playlist-modify-private"}`,
			access, f.expiresIn, f.refresh))
	case grant == "refresh_token" && !f.refuseRefresh && f.refresh != "" && r.PostFormValue("refresh_token") == f.refresh:
		f.access[access] = true
		writeJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":%q,"token_type":"Bearer","expires_in":%d,"scope":"playlist-read-private playlist-modify-private"}`,
			access, f.expiresIn))
	default:
		writeJSON(w, http.StatusBadRequest, `{"error":"invalid_grant","error_description":"Invalid authorization code"}`)
	}
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// calls are the requests the fake got so far, as "METHOD /path".
func (f *fakeSpotify) calls() []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// countCalls is how many requests so far were method to path, such as
// "POST /v1/me/playlists".
func (f *fakeSpotify) countCalls(call string) int {
	n := 0
	for _, r := range f.calls() {
		if r.String() == call {
			n++
		}
	}
	return n
}

// tokenGrants are the grant types of the token requests so far.
func (f *fakeSpotify) tokenGrants() []string {
	grants := []string{}
	for _, r := range f.calls() {
		if r.Path == "/api/token" {
			grants = append(grants, r.Grant)
		}
	}
	return grants
}

// playlist is a copy of the playlist named name, and its ID: false if there
// is none, or more than one.
func (f *fakeSpotify) playlist(name string) (string, fakePlaylist, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var id string
	var found *fakePlaylist
	for pid, p := range f.playlists {
		if p.Name == name {
			if found != nil {
				return "", fakePlaylist{}, false
			}
			id, found = pid, p
		}
	}
	if found == nil {
		return "", fakePlaylist{}, false
	}
	copied := *found
	copied.URIs = slices.Clone(found.URIs)
	return id, copied, true
}

// uris are the URIs in the playlist named name, sorted, failing the test if
// there is no such playlist.
func (f *fakeSpotify) uris(name string) []string {
	f.t.Helper()
	_, p, ok := f.playlist(name)
	if !ok {
		f.t.Fatalf("Spotify has no single playlist %q", name)
	}
	slices.Sort(p.URIs)
	return p.URIs
}

// put sets the URIs in the playlist with id, as the Owner might in Spotify.
func (f *fakeSpotify) put(id string, uris ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.playlists[id].URIs = uris
}

// remove deletes the playlist with id, as the Owner might in Spotify.
func (f *fakeSpotify) remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.playlists, id)
}

// fail answers the next Web API requests with failures, one each.
func (f *fakeSpotify) fail(failures ...fakeFailure) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures = append(f.failures, failures...)
}

// failEvery answers every later Web API request with status; 0 stops it.
func (f *fakeSpotify) failEvery(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failAll = status
}

// expireAccessTokens makes the Web API refuse every access token handed out
// so far.
func (f *fakeSpotify) expireAccessTokens() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.access = map[string]bool{}
}

// refuseRefreshes answers every later refresh with invalid_grant, as when
// the Owner removed Nando's access in Spotify.
func (f *fakeSpotify) refuseRefreshes() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuseRefresh = true
}

// hold keeps every playlist items request waiting until release is called,
// and returns arrived, told of each such request as it starts waiting.
func (f *fakeSpotify) hold() (arrived <-chan struct{}, release func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	held, a := make(chan struct{}), make(chan struct{}, 1)
	f.held, f.arrived = held, a
	return a, func() {
		f.mu.Lock()
		f.held = nil
		f.mu.Unlock()
		close(held)
	}
}

// holdNext is hold for the next playlist items request only.
func (f *fakeSpotify) holdNext() (arrived <-chan struct{}, release func()) {
	arrived, release = f.hold()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.holdOne = true
	return arrived, release
}

// eventually fails the test unless check holds within 10 seconds, checking
// it again every 20 milliseconds.
func eventually(t *testing.T, why string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("waited 10s: %s", why)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
