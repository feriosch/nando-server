// Package money keeps the Owner's money across Japan and Mexico, from the Statements sent to the Money Assistant
// (ADR 0014).
package money

import (
	"context"
	"net/http"
	"slices"

	"go.mongodb.org/mongo-driver/v2/mongo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
	"github.com/feriosch/nando-server/internal/money/repository"
	"github.com/feriosch/nando-server/internal/money/service"
)

type Module struct {
	settings      *service.SettingsService
	accounts      *service.AccountsService
	statements    *service.StatementsService
	categories    *service.CategoriesService
	merchants     *service.MerchantsService
	subscriptions *service.SubscriptionsService
	rates         *service.RatesService
	totals        *service.TotalsService
	overview      *service.OverviewService
	notifications *service.NotificationsService
}

type Config struct {
	StatementsBucket string    // empty keeps no files, as locally
	RatesURL         string    // empty means https://api.frankfurter.dev
	Files            FileStore // tests' fake bucket, in place of StatementsBucket
}

type FileStore = model.FileStore

func NewMoneyModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	db = coreutils.WithOptions(db)
	files := cfg.Files
	if files == nil && cfg.StatementsBucket != "" {
		bucket := repository.NewBucket(ctx, cfg.StatementsBucket)
		if bucket.IsError() {
			return nil, bucket.Error()
		}
		files = bucket.MustGet()
	}
	statementsRepo := repository.NewStatements(ctx, db)
	if statementsRepo.IsError() {
		return nil, statementsRepo.Error()
	}
	statements := statementsRepo.MustGet()
	merchantsResult := repository.NewMerchants(ctx, db)
	if merchantsResult.IsError() {
		return nil, merchantsResult.Error()
	}
	merchantsRepo := merchantsResult.MustGet()
	subscriptionsRepo := repository.NewSubscriptions(db)
	if cfg.RatesURL == "" {
		cfg.RatesURL = "https://api.frankfurter.dev"
	}
	accountsRepo := repository.NewAccounts(db)
	accounts := service.NewAccounts(accountsRepo, statements)
	settings := service.NewSettings(repository.NewSettings(db), accountsRepo)
	categories := service.NewCategories(repository.NewSubcategories(db), settings, statements, merchantsRepo, subscriptionsRepo)
	merchants := service.NewMerchants(merchantsRepo, categories)
	statementsService := service.NewStatements(statements, accounts, categories, merchants, files, core)
	rates := service.NewRates(repository.NewRates(db), core, cfg.RatesURL)
	totals := service.NewTotals(statements, accounts, categories, rates, statementsService)
	subscriptions := service.NewSubscriptions(subscriptionsRepo, merchants, categories, statements, core)
	return &Module{
		rates:         rates,
		totals:        totals,
		overview:      service.NewOverview(totals, statementsService, accountsRepo, settings, subscriptions, merchantsRepo, rates, core),
		settings:      settings,
		notifications: service.NewNotifications(settings, accountsRepo, statementsService, repository.NewReviews(db)),
		accounts:      accounts,
		statements:    statementsService,
		categories:    categories,
		merchants:     merchants,
		subscriptions: subscriptions,
	}, nil
}

// Routes are the web app's reads; the Money Assistant writes through its Tools.
func (m *Module) Routes(mux *http.ServeMux) {
	m.overview.Routes(mux)
}

// NotificationProvider gives Statement Reminders and Monthly Review asks.
func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.notifications
}

func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "money"}
}

func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

type toolProvider struct{ m *Module }

// ToolsDescription is for the consent page.
func (p toolProvider) ToolsDescription() string {
	return "read and change your Money settings and Accounts, save, read and delete your Statements and their Transactions, keep what each Transaction is: its Category and Subcategory, its Merchant, and your Subscriptions, and work out each month's totals in yen at the European Central Bank's rates"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.settings.Tools(), p.m.accounts.Tools(), p.m.statements.Tools(), p.m.categories.Tools(),
		p.m.merchants.Tools(), p.m.subscriptions.Tools(), p.m.rates.Tools(), p.m.totals.Tools())
}
