// Package music is the Module that helps the Owner learn songs to sing at karaoke, through the Music Assistant
// (ADR 0022).
package music

import (
	"context"
	"net/http"
	"slices"

	"go.mongodb.org/mongo-driver/v2/mongo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/repository"
	"github.com/feriosch/nando-server/internal/music/service"
)

type Module struct {
	settings *service.SettingsService
	songs    *service.SongsService
	spotify  *service.SpotifyService
	hunts    *service.HuntsService
}

type Config struct {
	// Without Nando's Spotify app, connecting fails and no Playlist Sync runs.
	SpotifyClientID, SpotifyClientSecret string
	// Empty means Spotify's own: tests point them at a fake.
	SpotifyAccountsURL, SpotifyAPIURL string
	// RedirectURL is https://api.<DOMAIN>/api/music/spotify/callback, and WebURL https://web.<DOMAIN>.
	RedirectURL, WebURL string
}

// NewMusicModule returns the Module over db, its own database.
func NewMusicModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	db = coreutils.WithOptions(db)
	songsRepo := repository.NewSongs(ctx, db)
	if songsRepo.IsError() {
		return nil, songsRepo.Error()
	}
	hunts := repository.NewHunts(ctx, db)
	if hunts.IsError() {
		return nil, hunts.Error()
	}
	states := repository.NewSpotifyStates(ctx, db)
	if states.IsError() {
		return nil, states.Error()
	}
	if cfg.SpotifyAccountsURL == "" {
		cfg.SpotifyAccountsURL = "https://accounts.spotify.com"
	}
	if cfg.SpotifyAPIURL == "" {
		cfg.SpotifyAPIURL = "https://api.spotify.com/v1"
	}
	songs := songsRepo.MustGet()
	spotifyRepo := repository.NewSpotify(db)
	spotify := service.NewSpotify(spotifyRepo, states.MustGet(), songs, core, service.SpotifyConfig{
		ClientID: cfg.SpotifyClientID, ClientSecret: cfg.SpotifyClientSecret,
		AccountsURL: cfg.SpotifyAccountsURL, APIURL: cfg.SpotifyAPIURL,
		RedirectURL: cfg.RedirectURL, WebURL: cfg.WebURL,
	})
	settings := service.NewSettings(repository.NewSettings(db), spotifyRepo, core)
	huntsService := service.NewHunts(hunts.MustGet(), settings, songs, core)
	return &Module{
		settings: settings,
		songs:    service.NewSongs(songs, huntsService, core, spotify),
		spotify:  spotify,
		hunts:    huntsService,
	}, nil
}

// WaitForSyncs waits, until ctx is done, for the Playlist Syncs Song changes started. One cut short is made up at a
// later tick.
func (m *Module) WaitForSyncs(ctx context.Context) {
	m.spotify.WaitForSyncs(ctx)
}

// Routes are the web app's reads, the Owner's taps on Songs and connecting Spotify. The Music Assistant writes the
// rest, through the Tools.
func (m *Module) Routes(mux *http.ServeMux) {
	m.settings.Routes(mux)
	m.songs.Routes(mux)
	m.spotify.Routes(mux)
}

// TickJob syncs the playlists once a day, and at every tick while the last sync failed. It never fails the tick.
func (m *Module) TickJob() coremodel.TickJob {
	return m.spotify
}

// NotificationProvider asks for Song Hunts in the Music chat.
func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.hunts
}

func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "music"}
}

func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

// toolProvider gathers the Tools of the Module's services.
type toolProvider struct{ m *Module }

func (p toolProvider) ToolsDescription() string {
	return "read and change your Music settings, add, change and delete your Songs, run Song Hunts, and sync your Spotify playlists"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.settings.Tools(), p.m.songs.Tools(), p.m.spotify.Tools(), p.m.hunts.Tools())
}
