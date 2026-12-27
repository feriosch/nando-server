// Package career keeps up with the Opportunities that Recruiters bring the Owner, from the first message until each
// one closes.
package career

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/feriosch/nando-server/internal/career/repository"
	"github.com/feriosch/nando-server/internal/career/service"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

type Module struct {
	settings      *service.SettingsService
	syncs         *service.SyncsService
	work          *service.WorkService
	notifications *service.NotificationsService
	tickRules     *service.TickRulesService // the rules that need no model
	conversations *service.ConversationsService
	opportunities *service.OpportunitiesService
	companies     *service.CompaniesService
	search        *service.SearchService
	profile       *service.ProfileService
	recruiters    *service.RecruitersService
	overview      *service.OverviewService
	gmailSync     *service.GmailCareerSyncService
}

type Config struct {
	// SyncTriggerURL and SyncTriggerToken are the API trigger of the scheduled task that works through what Syncs
	// bring. Empty, Claude is never woken.
	SyncTriggerURL   string
	SyncTriggerToken string
}

func NewCareerModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	db = coreutils.WithOptions(db)
	conversationsRepo := repository.NewConversations(ctx, db)
	if conversationsRepo.IsError() {
		return nil, conversationsRepo.Error()
	}
	conversations := conversationsRepo.MustGet()
	workRepo := repository.NewWork(ctx, db)
	if workRepo.IsError() {
		return nil, workRepo.Error()
	}
	work := workRepo.MustGet()
	settings, syncs, recruiters := repository.NewSettings(db), repository.NewSyncs(db), repository.NewRecruiters(db)
	opportunities, companies := repository.NewOpportunities(db), repository.NewCompanies(db)
	profile := repository.NewProfile(db)
	scheduledTask := coreutils.NewScheduledTask(repository.NewScheduledTask(db), service.WorkQueue(work),
		coreutils.Trigger{URL: cfg.SyncTriggerURL, Token: cfg.SyncTriggerToken, Env: "CAREER_SYNC_TRIGGER"}, core.Now)
	settingsService := service.NewSettings(settings)
	opportunitiesService := service.NewOpportunities(opportunities, companies, recruiters, core)
	return &Module{
		settings:      settingsService,
		syncs:         service.NewSyncs(scheduledTask, syncs, conversations, recruiters, work, core),
		notifications: service.NewNotifications(settingsService, conversations, opportunities, companies, syncs, work, core.Now),
		tickRules:     service.NewTickRules(opportunities, conversations, work, core.Now),
		work:          service.NewWork(scheduledTask, work, conversations, recruiters, opportunitiesService, settingsService, profile, syncs, core.Now),
		conversations: service.NewConversations(scheduledTask, conversations, recruiters, work, core.Now),
		opportunities: opportunitiesService,
		companies:     service.NewCompanies(companies, opportunities, opportunitiesService),
		search:        service.NewSearch(recruiters, conversations, companies, opportunities, opportunitiesService),
		profile:       service.NewProfile(profile),
		recruiters:    service.NewRecruiters(recruiters, conversations),
		overview:      service.NewOverview(conversations, recruiters, opportunitiesService, settingsService),
		gmailSync:     service.NewGmailCareerSync(repository.NewGmailPasses(db), conversations, core.Now),
	}, nil
}

// Routes are all under /api/career/.
func (m *Module) Routes(mux *http.ServeMux) {
	m.settings.Routes(mux)
	m.opportunities.Routes(mux)
	m.recruiters.Routes(mux)
	m.conversations.Routes(mux)
	m.overview.Routes(mux)
}

func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.notifications
}

// TickJob applies the rules that need no model, sets aside the Items no run could do, and wakes Claude for those
// still waiting.
func (m *Module) TickJob() coremodel.TickJob {
	return tickJob{m}
}

type tickJob struct{ m *Module }

// RunAtTick applies the rules first, so the run is woken for what they queue. Neither failing stops the other.
func (j tickJob) RunAtTick(ctx context.Context) error {
	return errors.Join(j.m.tickRules.Apply(ctx), j.m.work.RunAtTick(ctx))
}

// Assistant receives the Owner's messages to it in the Messenger (ADR 0008).
func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "career"}
}

func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

type toolProvider struct{ m *Module }

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.settings.Tools(), p.m.syncs.Tools(), p.m.work.Tools(), p.m.conversations.Tools(), p.m.opportunities.Tools(), p.m.companies.Tools(), p.m.search.Tools(), p.m.profile.Tools(), p.m.gmailSync.Tools())
}

func (p toolProvider) ToolsDescription() string {
	return "see whether you are Looking for a new role, record the LinkedIn messages your Mac's Sync reads, " +
		"sort your Conversations under Recruiters, keep your Opportunities, their Steps and Companies, " +
		"write Suggested Replies, read and change your Career Profile, file the Gmail threads you labeled Career, " +
		"and delete Steps and Opportunities, which can't be undone"
}
