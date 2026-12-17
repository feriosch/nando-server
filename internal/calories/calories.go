// Package calories is the Module for what the Owner eats and burns each Day, and their weekly weight.
package calories

import (
	"context"
	"net/http"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/feriosch/nando-server/internal/calories/repository"
	"github.com/feriosch/nando-server/internal/calories/service"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

type Module struct {
	meals         *service.MealsService
	entries       *service.EntriesService
	dailyLimits   *service.DailyLimitsService
	days          *service.DaysService
	activity      *service.ActivityService
	settings      *service.SettingsService
	weighIns      *service.WeighInsService
	notifications *service.NotificationsService
}

type Config struct {
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// NewCaloriesModule returns the Module over db, its own database.
func NewCaloriesModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	db = coreutils.WithOptions(db)
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	entriesRepo := repository.NewEntries(ctx, db)
	if entriesRepo.IsError() {
		return nil, entriesRepo.Error()
	}
	healthSyncs := repository.NewHealthSyncs(ctx, db)
	if healthSyncs.IsError() {
		return nil, healthSyncs.Error()
	}
	walks := repository.NewTreadmillWalks(ctx, db)
	if walks.IsError() {
		return nil, walks.Error()
	}
	entries := entriesRepo.MustGet()
	meals := repository.NewMeals(db)
	dailyLimits := repository.NewDailyLimits(db)
	weighIns := repository.NewWeighIns(db)

	activity := service.NewActivity(healthSyncs.MustGet(), walks.MustGet(), weighIns, core, now)
	days := service.NewDays(entries, dailyLimits, activity, core)
	settings := service.NewSettings(repository.NewSettings(db))
	return &Module{
		meals:         service.NewMeals(meals, entries, core, now),
		entries:       service.NewEntries(entries, meals, dailyLimits, core, now),
		dailyLimits:   service.NewDailyLimits(dailyLimits, core),
		days:          days,
		activity:      activity,
		settings:      settings,
		weighIns:      service.NewWeighIns(weighIns, core),
		notifications: service.NewNotifications(settings, days, activity),
	}, nil
}

func (m *Module) Routes(mux *http.ServeMux) {
	m.meals.Routes(mux)
	m.entries.Routes(mux)
	m.dailyLimits.Routes(mux)
	m.days.Routes(mux)
	m.settings.Routes(mux)
	m.weighIns.Routes(mux)
	m.activity.Routes(mux)
}

// SyncKeyRoutes are the routes a Sync Key may call, for Core.OpenToSyncKeys (ADR 0015).
func (m *Module) SyncKeyRoutes() []string {
	return m.activity.SyncKeyRoutes()
}

func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.notifications
}

func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "calories"}
}

func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

// toolProvider gathers the Tools of the Module's services.
type toolProvider struct{ m *Module }

func (p toolProvider) ToolsDescription() string {
	return "read your Days and Daily Limit, log, correct and delete what you eat, save, change and archive your Meals, " +
		"read, log and delete your weekly Weigh-ins, log, correct and delete your Treadmill Walks, correct a Day's steps the iPhone missed, and set your Daily Limit and when Calories Notifications come"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.meals.Tools(), p.m.entries.Tools(), p.m.days.Tools(), p.m.dailyLimits.Tools(), p.m.settings.Tools(), p.m.weighIns.Tools(), p.m.activity.Tools())
}
