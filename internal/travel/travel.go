// Package travel is the Module that watches flight prices for the Owner's Trips, and the prices of places to stay for
// those that need one, through the Travel Assistant (ADR 0013, ADR 0016).
package travel

import (
	"context"
	"net/http"
	"slices"

	"go.mongodb.org/mongo-driver/v2/mongo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/repository"
	"github.com/feriosch/nando-server/internal/travel/service"
)

type Module struct {
	settings      *service.SettingsService
	trips         *service.TripsService
	fares         *service.FaresService
	verdicts      *service.PriceVerdictsService
	overview      *service.OverviewService
	notifications *service.NotificationsService
}

type Config struct {
	SerpAPIURL string // empty means https://serpapi.com
	SerpAPIKey string // empty turns Price Verdicts off
}

// NewTravelModule returns the Module over db, its own database.
func NewTravelModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	db = coreutils.WithOptions(db)
	if cfg.SerpAPIURL == "" {
		cfg.SerpAPIURL = "https://serpapi.com"
	}
	faresRepo := repository.NewFares(ctx, db)
	if faresRepo.IsError() {
		return nil, faresRepo.Error()
	}
	verdictsRepo := repository.NewPriceVerdicts(ctx, db)
	if verdictsRepo.IsError() {
		return nil, verdictsRepo.Error()
	}
	calls := repository.NewSerpAPICalls(ctx, db)
	if calls.IsError() {
		return nil, calls.Error()
	}
	staysRepo := repository.NewStays(ctx, db)
	if staysRepo.IsError() {
		return nil, staysRepo.Error()
	}
	fares, verdicts, stays := faresRepo.MustGet(), verdictsRepo.MustGet(), staysRepo.MustGet()
	settings := service.NewSettings(repository.NewSettings(db))
	trips := repository.NewTrips(db)
	alerts := repository.NewFareAlerts(db)
	faresService := service.NewFares(repository.NewFareChecks(db), fares, alerts, stays, trips, core)
	return &Module{
		settings:      settings,
		trips:         service.NewTrips(trips, fares, verdicts, alerts, stays, settings, core),
		fares:         faresService,
		overview:      service.NewOverview(trips, verdicts, faresService, settings),
		notifications: service.NewNotifications(settings, trips),
		verdicts:      service.NewPriceVerdicts(verdicts, calls.MustGet(), trips, settings, core, cfg.SerpAPIURL, cfg.SerpAPIKey),
	}, nil
}

// Routes are the web app's reads. The Travel Assistant writes, through the Tools.
func (m *Module) Routes(mux *http.ServeMux) {
	m.overview.Routes(mux)
}

// NotificationProvider asks the Travel Assistant for Fare Checks.
func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.notifications
}

func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "travel"}
}

func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

// toolProvider gathers the Tools of the Module's services.
type toolProvider struct{ m *Module }

func (p toolProvider) ToolsDescription() string {
	return "read and change your Travel settings, set up, change, close and delete your Trips, record and read the Fares and Stays found for them and the Fare Alerts sent, set Target Fares, and fetch Google's Price Verdicts on them"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.settings.Tools(), p.m.trips.Tools(), p.m.fares.Tools(), p.m.verdicts.Tools())
}
