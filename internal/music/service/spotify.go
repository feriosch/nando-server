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

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
)

// SpotifyConfig is Nando's Spotify app, and where Spotify and the web app are.
type SpotifyConfig struct {
	ClientID, ClientSecret string
	AccountsURL, APIURL    string
	RedirectURL, WebURL    string
}

// SpotifyService connects the Owner's Spotify and runs the Playlist Sync (ADR 0022).
type SpotifyService struct {
	spotify model.SpotifyRepository
	states  model.SpotifyStatesRepository
	songs   model.SongsRepository
	core    coremodel.CoreService
	cfg     SpotifyConfig
	client  *http.Client

	syncing sync.Mutex // one Playlist Sync at a time
	// pending guards the background sync: running, done once it stops, and again if a Song changed since it started.
	pending        sync.Mutex
	running, again bool
	done           chan struct{}
}

func NewSpotify(spotify model.SpotifyRepository, states model.SpotifyStatesRepository, songs model.SongsRepository,
	core coremodel.CoreService, cfg SpotifyConfig) *SpotifyService {
	cfg.AccountsURL, cfg.APIURL = strings.TrimSuffix(cfg.AccountsURL, "/"), strings.TrimSuffix(cfg.APIURL, "/")
	return &SpotifyService{
		spotify: spotify, states: states, songs: songs, core: core, cfg: cfg,
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *SpotifyService) configured() bool {
	return s.cfg.ClientID != "" && s.cfg.ClientSecret != ""
}

func (s *SpotifyService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/music/spotify/connect", s.connect)
	mux.HandleFunc("GET /api/music/spotify/callback", s.callback)
	mux.HandleFunc("POST /api/music/spotify/disconnect", s.disconnect)
}

// disconnect keeps the playlists' IDs, as the playlists stay in Spotify.
func (s *SpotifyService) disconnect(w http.ResponseWriter, r *http.Request) {
	if disconnected := s.spotify.Disconnect(r.Context(), ""); disconnected.IsError() {
		coreutils.ServerError(w, disconnected.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// stateLifetime is how long the Owner has to consent in Spotify.
const stateLifetime = 10 * time.Minute

const scope = "playlist-read-private playlist-modify-private"

// connect sends the Owner to Spotify's consent page.
func (s *SpotifyService) connect(w http.ResponseWriter, r *http.Request) {
	if !s.configured() {
		s.notSetUp(w, r)
		return
	}
	state := rand.Text()
	if inserted := s.states.Insert(r.Context(), hashOf(state), s.core.Now().Add(stateLifetime)); inserted.IsError() {
		coreutils.ServerError(w, inserted.Error())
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

// notSetUp redirects rather than answering an error: both routes are page navigations, and an error page would strand
// the Owner outside Nando.
func (s *SpotifyService) notSetUp(w http.ResponseWriter, r *http.Request) {
	s.connectFailed(w, r, "the server has no Spotify app (SPOTIFY_CLIENT_ID and SPOTIFY_CLIENT_SECRET)")
}

func (s *SpotifyService) connectFailed(w http.ResponseWriter, r *http.Request, why string) {
	log.Printf("connect Spotify: %s", why)
	http.Redirect(w, r, s.cfg.WebURL+"/settings?spotify=failed", http.StatusFound)
}

// callback runs a Playlist Sync once connected, which creates the playlists.
func (s *SpotifyService) callback(w http.ResponseWriter, r *http.Request) {
	if !s.configured() {
		s.notSetUp(w, r)
		return
	}
	ctx, query := r.Context(), r.URL.Query()
	failed := func(why string) { s.connectFailed(w, r, why) }
	// Taken whatever else the query says, so it is never used twice.
	kept := s.states.Take(ctx, hashOf(query.Get("state")), s.core.Now())
	switch {
	case kept.IsError():
		failed(kept.Error().Error())
		return
	case !kept.MustGet():
		failed("the state is unknown, used or expired")
		return
	case query.Get("error") != "":
		failed("the Owner didn't consent")
		return
	case query.Get("code") == "":
		failed("Spotify sent no code")
		return
	}
	tokens := s.requestTokens(ctx, url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {query.Get("code")},
		"redirect_uri": {s.cfg.RedirectURL},
	}, "")
	if tokens.IsError() {
		failed(tokens.Error().Error())
		return
	}
	if connected := s.spotify.Connect(ctx, tokens.MustGet(), s.now()); connected.IsError() {
		failed(connected.Error().Error())
		return
	}
	if synced := s.Sync(ctx); synced.IsError() {
		log.Printf("Playlist Sync after connecting Spotify: %v", synced.Error())
	}
	http.Redirect(w, r, s.cfg.WebURL+"/settings?spotify=connected", http.StatusFound)
}

// now is as MongoDB keeps it.
func (s *SpotifyService) now() time.Time {
	return s.core.Now().UTC().Truncate(time.Millisecond)
}

// hashOf: only a state's hash is kept, so the database never holds one the callback would take.
func hashOf(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}

// WaitForSyncs waits for the background sync, and any it runs after it, until ctx is done.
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

// requestTokens keeps refresh when Spotify sends no new refresh token. A refusal is a *tokenError.
func (s *SpotifyService) requestTokens(ctx context.Context, form url.Values, refresh string) mo.Result[model.SpotifyTokens] {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.AccountsURL+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return mo.Err[model.SpotifyTokens](err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(s.cfg.ClientID, s.cfg.ClientSecret)
	resp, err := s.client.Do(req)
	if err != nil {
		return mo.Err[model.SpotifyTokens](errUnreachable)
	}
	defer resp.Body.Close()
	var answer struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Error        string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer); err != nil && resp.StatusCode == http.StatusOK {
		return mo.Err[model.SpotifyTokens](fmt.Errorf("Spotify's token answer isn't JSON: %w", err))
	}
	if resp.StatusCode != http.StatusOK {
		return mo.Err[model.SpotifyTokens](&tokenError{status: resp.StatusCode, code: answer.Error})
	}
	if answer.AccessToken == "" {
		return mo.Err[model.SpotifyTokens](errors.New("Spotify's token answer has no access token"))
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
		return mo.Err[model.SpotifyTokens](errors.New("Spotify's token answer has no refresh token"))
	}
	return mo.Ok(tokens)
}

// tokenError's code is OAuth's, such as invalid_grant.
type tokenError struct {
	status int
	code   string
}

func (e *tokenError) Error() string {
	return fmt.Sprintf("Spotify refused the token request: %d %s", e.status, e.code)
}

// errUnreachable says no more, as the request's own error could name what it sent.
var errUnreachable = errors.New("Nando couldn't reach Spotify")

func (s *SpotifyService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "music_sync_playlists",
		Description: "Runs a Playlist Sync now: makes the Owner's Spotify playlists match the Songs, the Inbox Playlist " +
			"holding every Suggested Song and the Karaoke Playlist every Learning, Chorus or Full Song with a Spotify " +
			"track. Nando runs one after every change anyway; this is for when the Owner says a playlist looks wrong. " +
			"Answers lastSync {at, ok, error}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return s.syncPlaylistsTool(ctx).Get()
		},
	}}
}

func (s *SpotifyService) syncPlaylistsTool(ctx context.Context) mo.Result[any] {
	if !s.configured() {
		return mo.Err[any](utils.Refusal{Message: "Spotify isn't set up on the server yet: Nando has no Spotify app"})
	}
	synced := s.Sync(ctx)
	if synced.IsError() {
		return mo.Err[any](synced.Error())
	}
	record, ok := synced.MustGet().Get()
	if !ok {
		return mo.Err[any](utils.Refusal{Message: "Spotify isn't connected: the Owner connects it in Music's Settings Section in the web app"})
	}
	return mo.Ok[any](toSyncRecordJSON(record))
}
