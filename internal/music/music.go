// Package music is the Module that helps the Owner learn songs to sing at
// karaoke, through the Music Assistant (ADR 0022).
//
// The Module is split in three layers: model declares its data and one
// repository interface per collection, service handles Tools and validation,
// and repository holds all database code. The services see only the
// repository and CoreService interfaces, never a database.
package music

import (
	"context"
	"net/http"
	"slices"

	"go.mongodb.org/mongo-driver/v2/mongo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/music/repository"
	"github.com/feriosch/nando-server/internal/music/service"
)

// Module is the Music Module. Its only access to data is its own database
// and Core's service.
type Module struct {
	settings *service.SettingsService
	songs    *service.SongsService
	spotify  *service.SpotifyService
	hunts    *service.HuntsService
}

// Config is what the Module needs besides its database and Core.
type Config struct {
	// SpotifyClientID and SpotifyClientSecret are Nando's Spotify app's.
	// Without either, connecting Spotify sends the Owner back to
	// ?spotify=failed and no Playlist Sync runs.
	SpotifyClientID, SpotifyClientSecret string
	// SpotifyAccountsURL is Spotify's accounts service and SpotifyAPIURL its
	// Web API: empty means https://accounts.spotify.com and
	// https://api.spotify.com/v1. Tests point them at a fake.
	SpotifyAccountsURL, SpotifyAPIURL string
	// RedirectURL is the URL of the route Spotify sends the Owner back to,
	// https://api.<DOMAIN>/api/music/spotify/callback, and WebURL the web
	// app's, https://web.<DOMAIN>.
	RedirectURL, WebURL string
}

// NewMusicModule returns the Music Module reading and writing its own data
// through db and asking Core for Core's data through core.
func NewMusicModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	songs, err := repository.NewSongs(ctx, db)
	if err != nil {
		return nil, err
	}
	hunts, err := repository.NewHunts(ctx, db)
	if err != nil {
		return nil, err
	}
	states, err := repository.NewSpotifyStates(ctx, db)
	if err != nil {
		return nil, err
	}
	if cfg.SpotifyAccountsURL == "" {
		cfg.SpotifyAccountsURL = "https://accounts.spotify.com"
	}
	if cfg.SpotifyAPIURL == "" {
		cfg.SpotifyAPIURL = "https://api.spotify.com/v1"
	}
	spotifyRepo := repository.NewSpotify(db)
	spotify := service.NewSpotify(spotifyRepo, states, songs, core, service.SpotifyConfig{
		ClientID: cfg.SpotifyClientID, ClientSecret: cfg.SpotifyClientSecret,
		AccountsURL: cfg.SpotifyAccountsURL, APIURL: cfg.SpotifyAPIURL,
		RedirectURL: cfg.RedirectURL, WebURL: cfg.WebURL,
	})
	settings := service.NewSettings(repository.NewSettings(db), spotifyRepo, core)
	huntsService := service.NewHunts(hunts, settings, songs, core)
	return &Module{
		settings: settings,
		songs:    service.NewSongs(songs, huntsService, core, spotify),
		spotify:  spotify,
		hunts:    huntsService,
	}, nil
}

// WaitForSyncs waits for the Playlist Syncs running in the background, which
// Song changes start without waiting for them, until ctx is done. A sync
// cut short is made up at a later tick.
func (m *Module) WaitForSyncs(ctx context.Context) {
	m.spotify.WaitForSyncs(ctx)
}

// Routes adds the Module's routes to mux, all under /api/music/: the web
// app's reads, the Owner's taps on Songs, and connecting Spotify. Everything else the Music
// Assistant writes, through its Tools.
func (m *Module) Routes(mux *http.ServeMux) {
	m.settings.Routes(mux)
	m.songs.Routes(mux)
	m.spotify.Routes(mux)
}

// TickJob is what the Module does at every tick, for Core.AddTickJob: a
// Playlist Sync once a day, and again at every tick while the last one
// failed. It never fails the tick.
func (m *Module) TickJob() coremodel.TickJob {
	return m.spotify
}

// NotificationProvider is what the Module tells Core to send: the asks for
// Song Hunts, in the Music chat, for Core.AddNotificationProvider.
func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.hunts
}

// Assistant is the Module's Assistant, for Core to receive the Owner's
// messages to it in the Messenger (ADR 0008, ADR 0022).
func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "music"}
}

// ToolProvider is what the Module offers Connectors: its Tools, for
// Core.AddToolProvider.
func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

// toolProvider gathers the Tools of the Module's services.
type toolProvider struct{ m *Module }

// ToolsDescription says what the Module's Tools let a Connector do, for the
// consent page.
func (p toolProvider) ToolsDescription() string {
	return "read and change your Music settings, add, change and delete your Songs, run Song Hunts, and sync your Spotify playlists"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.settings.Tools(), p.m.songs.Tools(), p.m.spotify.Tools(), p.m.hunts.Tools())
}
