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
}

// Config is what the Module needs besides its database and Core.
type Config struct{}

// NewMusicModule returns the Music Module reading and writing its own data
// through db and asking Core for Core's data through core.
func NewMusicModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	songs, err := repository.NewSongs(ctx, db)
	if err != nil {
		return nil, err
	}
	return &Module{
		settings: service.NewSettings(repository.NewSettings(db), core),
		songs:    service.NewSongs(songs, core),
	}, nil
}

// Routes adds the Module's routes to mux, all under /api/music/: the web
// app's reads and the Owner's taps on Songs. Everything else the Music
// Assistant writes, through its Tools.
func (m *Module) Routes(mux *http.ServeMux) {
	m.settings.Routes(mux)
	m.songs.Routes(mux)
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
	return "read and change your Music settings, and add, change and delete your Songs"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.settings.Tools(), p.m.songs.Tools())
}
