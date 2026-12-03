package service

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
)

// SpotifyConfig is Nando's Spotify app, and where Spotify and the web app
// are.
type SpotifyConfig struct {
	// ClientID and ClientSecret are the Spotify app's: without either,
	// connecting sends the Owner back to ?spotify=failed and no Playlist Sync
	// runs.
	ClientID, ClientSecret string
	// AccountsURL is Spotify's accounts service and APIURL its Web API.
	AccountsURL, APIURL string
	// RedirectURL is the callback route's own URL, as the Spotify app
	// lists it, and WebURL the web app's.
	RedirectURL, WebURL string
}

// SpotifyService connects Nando to the Owner's Spotify and keeps the Inbox
// Playlist and the Karaoke Playlist matching the Songs: the Playlist Sync
// (ADR 0022). Changes go one way, from Nando to Spotify.
type SpotifyService struct {
	spotify model.SpotifyRepository
	states  model.SpotifyStatesRepository
	songs   model.SongsRepository
	core    coremodel.CoreService
	cfg     SpotifyConfig
	client  *http.Client

	// syncing serializes the Playlist Syncs.
	syncing sync.Mutex
	// pending guards running, whether a sync runs in the background, done,
	// closed once it stops, and again, whether a Song changed since it
	// started.
	pending        sync.Mutex
	running, again bool
	done           chan struct{}
}

// NewSpotify returns the SpotifyService.
func NewSpotify(spotify model.SpotifyRepository, states model.SpotifyStatesRepository, songs model.SongsRepository,
	core coremodel.CoreService, cfg SpotifyConfig) *SpotifyService {
	cfg.AccountsURL, cfg.APIURL = strings.TrimSuffix(cfg.AccountsURL, "/"), strings.TrimSuffix(cfg.APIURL, "/")
	return &SpotifyService{
		spotify: spotify, states: states, songs: songs, core: core, cfg: cfg,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

// configured is whether Nando has its Spotify app's credentials.
func (s *SpotifyService) configured() bool {
	return s.cfg.ClientID != "" && s.cfg.ClientSecret != ""
}

// Routes adds the web app's routes for Spotify to mux: connecting, its
// callback, and disconnecting.
func (s *SpotifyService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/music/spotify/connect", s.connect)
	mux.HandleFunc("GET /api/music/spotify/callback", s.callback)
	mux.HandleFunc("POST /api/music/spotify/disconnect", s.disconnect)
}

// disconnect forgets Nando's tokens, so no Playlist Sync runs until the
// Owner connects again. The playlists stay in Spotify, and Nando keeps their
// IDs to use again.
func (s *SpotifyService) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := s.spotify.Disconnect(r.Context(), ""); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stateLifetime is how long the Owner has to consent in Spotify.
const stateLifetime = 10 * time.Minute

// scope is what Nando asks to do in the Owner's Spotify: read and change
// their private playlists.
const scope = "playlist-read-private playlist-modify-private"

// connect sends the Owner to Spotify's consent page, with a new state that
// its callback must bring back within stateLifetime.
func (s *SpotifyService) connect(w http.ResponseWriter, r *http.Request) {
	if !s.configured() {
		s.notSetUp(w, r)
		return
	}
	state := rand.Text()
	if err := s.states.Insert(r.Context(), hashOf(state), s.core.Now().Add(stateLifetime)); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	query := url.Values{
		"client_id":     {s.cfg.ClientID},
		"response_type": {"code"},
		"redirect_uri":  {s.cfg.RedirectURL},
		"scope":         {scope},
		"state":         {state},
	}
	http.Redirect(w, r, s.cfg.AccountsURL+"/authorize?"+query.Encode(), http.StatusFound)
}

// notSetUp sends the Owner back to Music's Settings Section as a failed
// connect when the server has no Spotify app yet. Both routes are page
// navigations, so an error page would strand them outside Nando.
func (s *SpotifyService) notSetUp(w http.ResponseWriter, r *http.Request) {
	s.connectFailed(w, r, "the server has no Spotify app (SPOTIFY_CLIENT_ID and SPOTIFY_CLIENT_SECRET)")
}

// connectFailed logs why connecting Spotify failed and sends the Owner back
// to Music's Settings Section as a failed connect.
func (s *SpotifyService) connectFailed(w http.ResponseWriter, r *http.Request, why string) {
	log.Printf("connect Spotify: %s", why)
	http.Redirect(w, r, s.cfg.WebURL+"/settings?spotify=failed", http.StatusFound)
}

// callback is where Spotify sends the Owner back after its consent page:
// with the state connect gave it, and a code to exchange for tokens. Once
// connected, it runs a Playlist Sync, which creates the playlists, and sends
// the Owner back to Music's Settings Section either way.
func (s *SpotifyService) callback(w http.ResponseWriter, r *http.Request) {
	if !s.configured() {
		s.notSetUp(w, r)
		return
	}
	ctx, query := r.Context(), r.URL.Query()
	failed := func(why string) { s.connectFailed(w, r, why) }
	// Taken whatever else the query says, so it is never used twice.
	kept, err := s.states.Take(ctx, hashOf(query.Get("state")), s.core.Now())
	switch {
	case err != nil:
		failed(err.Error())
		return
	case !kept:
		failed("the state is unknown, used or expired")
		return
	case query.Get("error") != "":
		failed("the Owner didn't consent")
		return
	case query.Get("code") == "":
		failed("Spotify sent no code")
		return
	}
	tokens, err := s.requestTokens(ctx, url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {query.Get("code")},
		"redirect_uri": {s.cfg.RedirectURL},
	}, "")
	if err != nil {
		failed(err.Error())
		return
	}
	if err := s.spotify.Connect(ctx, tokens, s.now()); err != nil {
		failed(err.Error())
		return
	}
	if _, err := s.Sync(ctx); err != nil {
		log.Printf("Playlist Sync after connecting Spotify: %v", err)
	}
	http.Redirect(w, r, s.cfg.WebURL+"/settings?spotify=connected", http.StatusFound)
}

// now is Nando's time, as MongoDB keeps it.
func (s *SpotifyService) now() time.Time {
	return s.core.Now().UTC().Truncate(time.Millisecond)
}

// hashOf is how a state is kept: only its hash, so the database never holds
// one the callback would take.
func hashOf(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// WaitForSyncs waits for the Playlist Syncs running in the background, the
// one running now and any it runs after it, until ctx is done.
func (s *SpotifyService) WaitForSyncs(ctx context.Context) {
	for {
		s.pending.Lock()
		running, done := s.running, s.done
		s.pending.Unlock()
		if !running {
			return
		}
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
	}
}

// requestTokens asks Spotify's accounts service for tokens with form, as the
// Spotify app, and returns them, keeping refresh as the refresh token when
// Spotify sends no new one. A refusal is a *tokenError.
func (s *SpotifyService) requestTokens(ctx context.Context, form url.Values, refresh string) (model.SpotifyTokens, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.AccountsURL+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return model.SpotifyTokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(s.cfg.ClientID, s.cfg.ClientSecret)
	resp, err := s.client.Do(req)
	if err != nil {
		return model.SpotifyTokens{}, errUnreachable
	}
	defer resp.Body.Close()
	var answer struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer); err != nil && resp.StatusCode == http.StatusOK {
		return model.SpotifyTokens{}, fmt.Errorf("Spotify's token answer isn't JSON: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return model.SpotifyTokens{}, &tokenError{status: resp.StatusCode, code: answer.Error}
	}
	if answer.AccessToken == "" {
		return model.SpotifyTokens{}, errors.New("Spotify's token answer has no access token")
	}
	lifetime := time.Duration(answer.ExpiresIn) * time.Second
	if lifetime <= 0 {
		// Spotify's access tokens last an hour.
		lifetime = time.Hour
	}
	tokens := model.SpotifyTokens{
		Refresh: cmp.Or(answer.RefreshToken, refresh), Access: answer.AccessToken,
		ExpiresAt: s.now().Add(lifetime),
	}
	if tokens.Refresh == "" {
		return model.SpotifyTokens{}, errors.New("Spotify's token answer has no refresh token")
	}
	return tokens, nil
}

// tokenError is Spotify's accounts service refusing a token request: its
// status and OAuth error code, such as invalid_grant.
type tokenError struct {
	status int
	code   string
}

func (e *tokenError) Error() string {
	return fmt.Sprintf("Spotify refused the token request: %d %s", e.status, e.code)
}

// errUnreachable is Spotify not answering. Its message says no more, as the
// request's error could name what it sent.
var errUnreachable = errors.New("Nando couldn't reach Spotify")

// Tools are what the SpotifyService offers Connectors: running a Playlist
// Sync now.
func (s *SpotifyService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "music_sync_playlists",
		Description: "Runs a Playlist Sync now: makes the Owner's Spotify playlists match the Songs, the Inbox Playlist " +
			"holding every Suggested Song and the Karaoke Playlist every Learning, Chorus or Full Song with a Spotify " +
			"track. Nando runs one after every change anyway; this is for when the Owner says a playlist looks wrong. " +
			"Answers lastSync {at, ok, error}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			if !s.configured() {
				return nil, utils.Refusal{Message: "Spotify isn't set up on the server yet: Nando has no Spotify app"}
			}
			record, err := s.Sync(ctx)
			if err != nil {
				return nil, err
			}
			if record == nil {
				return nil, utils.Refusal{Message: "Spotify isn't connected: the Owner connects it in Music's Settings Section in the web app"}
			}
			return toSyncRecordJSON(*record), nil
		},
	}}
}
