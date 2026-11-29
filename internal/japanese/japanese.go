// Package japanese is the Module for the Owner's Japanese study: their Words
// and Kanji.
//
// The Module is split in three layers: model declares its data and one
// repository interface per collection, service handles requests
// (SearchService for the search screen, WordsService for the Word page, KanjiService for the Kanji page, AnkiService for the Anki deck files, ReviewsService for the Review screen and the Home Card, SettingsService for the Settings Section, WordRequestsService for the Owner's Word Requests and their Notifications, with Core's utils.ScheduledTask to wake Claude for them) and repository holds all database
// code. The services see only the repository and CoreService interfaces,
// never a database.
package japanese

import (
	"context"
	"net/http"
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/repository"
	"github.com/feriosch/nando-server/internal/japanese/service"
)

// Module is the Japanese Module. Its only access to data is its own database
// and Core's service.
type Module struct {
	search *service.SearchService
	words  *service.WordsService
	kanji  *service.KanjiService
	anki   *service.AnkiService
	// reviews serves the Review screen (ADR 0018).
	reviews *service.ReviewsService
	// settings are how the Owner reviews: the Japanese Settings Section.
	settings *service.SettingsService
	lookup   *service.LookupService
	// requests are the Owner's Word Requests.
	requests *service.WordRequestsService
	// scheduledTask wakes Claude to work through them.
	scheduledTask *coreutils.ScheduledTask
}

// Config is where the Module finds the outside services it looks Words up
// on. An empty field means the real one; tests set fakes.
type Config struct {
	// JishoURL is jisho.org, whose search API is at /api/v1/search/words.
	JishoURL string
	// KanjiAPIURL is kanjiapi.dev, which grades a Kanji at /v1/kanji/<kanji>.
	KanjiAPIURL string
	// KanjiAPIPace is how far apart kanjiapi.dev is asked; 0 means a
	// second, which it allows.
	KanjiAPIPace time.Duration

	// WordRequestsTriggerURL and WordRequestsTriggerToken are the API
	// trigger of the scheduled task that works through Word Requests, and
	// its bearer token; each scheduled task has its own. Unlike the others,
	// an empty one means none: Claude is never woken.
	WordRequestsTriggerURL   string
	WordRequestsTriggerToken string
}

// NewJapaneseModule returns the Japanese Module reading its own data through
// db and asking Core for Core's data through core.
func NewJapaneseModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	if cfg.JishoURL == "" {
		cfg.JishoURL = "https://jisho.org"
	}
	if cfg.KanjiAPIURL == "" {
		cfg.KanjiAPIURL = "https://kanjiapi.dev"
	}
	if cfg.KanjiAPIPace == 0 {
		cfg.KanjiAPIPace = time.Second
	}
	words, err := repository.NewWords(ctx, db)
	if err != nil {
		return nil, err
	}
	kanji, err := repository.NewKanji(ctx, db)
	if err != nil {
		return nil, err
	}
	requests, err := repository.NewWordRequests(ctx, db)
	if err != nil {
		return nil, err
	}
	cards, err := repository.NewCards(ctx, db)
	if err != nil {
		return nil, err
	}
	reviews, err := repository.NewReviews(ctx, db)
	if err != nil {
		return nil, err
	}
	settings := service.NewSettings(repository.NewSettings(db))
	scheduledTask := coreutils.NewScheduledTask(repository.NewScheduledTask(db), service.WordRequestsQueue(requests),
		coreutils.Trigger{URL: cfg.WordRequestsTriggerURL, Token: cfg.WordRequestsTriggerToken, Env: "WORD_REQUESTS_TRIGGER"}, core.Now)
	return &Module{
		search:        service.NewSearch(words, kanji),
		words:         service.NewWords(words, repository.NewGroups(db), kanji, cards, reviews),
		kanji:         service.NewKanji(kanji, repository.NewIrregularComponents(db), words),
		anki:          service.NewAnki(words, core),
		reviews:       service.NewReviews(words, requests, cards, reviews, repository.NewDecks(db), settings, core),
		settings:      settings,
		lookup:        service.NewLookup(kanji, cfg.JishoURL, cfg.KanjiAPIURL, cfg.KanjiAPIPace),
		requests:      service.NewWordRequests(requests, words, cards, scheduledTask, core.Now),
		scheduledTask: scheduledTask,
	}, nil
}

// Assistant is the Module's Assistant, for Core to receive the Owner's
// messages to it in the Messenger (ADR 0008).
func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "japanese"}
}

// ToolProvider is what the Module offers Connectors: its Tools, for
// Core.AddToolProvider.
func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

// NotificationProvider is what the Module tells Core to send at each tick:
// a Notification for each Word Request that needs the Owner, for
// Core.AddNotificationProvider.
func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.requests
}

// TickJob is what the Module does at every tick, for Core.AddTickJob: it
// wakes Claude for Word Requests still waiting, such as those whose run
// stopped.
func (m *Module) TickJob() coremodel.TickJob {
	return tickJob{m}
}

// tickJob is the Module's work at every tick.
type tickJob struct{ m *Module }

func (j tickJob) RunAtTick(ctx context.Context) error {
	return j.m.scheduledTask.WakeAtTick(ctx)
}

// toolProvider gathers the Tools of the Module's services.
type toolProvider struct{ m *Module }

// ToolsDescription says what the Module's Tools let a Connector do, for the
// consent page.
func (p toolProvider) ToolsDescription() string {
	return "search your Words and Kanji, add, change, merge and delete your Words, and work through your Word Requests"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.words.Tools(), p.m.search.Tools(), p.m.kanji.Tools(), p.m.lookup.Tools(), p.m.requests.Tools())
}

// Routes adds the Module's routes to mux, all under /api/japanese/.
func (m *Module) Routes(mux *http.ServeMux) {
	m.search.Routes(mux)
	m.words.Routes(mux)
	m.kanji.Routes(mux)
	m.anki.Routes(mux)
	m.reviews.Routes(mux)
	m.settings.Routes(mux)
	m.lookup.Routes(mux)
	m.requests.Routes(mux)
}
