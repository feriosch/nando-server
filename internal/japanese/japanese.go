// Package japanese is the Module for the Owner's Japanese study: their Words and Kanji.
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

type Module struct {
	search   *service.SearchService
	words    *service.WordsService
	kanji    *service.KanjiService
	reviews  *service.ReviewsService
	settings *service.SettingsService
	lookup   *service.LookupService
	requests *service.WordRequestsService
	// scheduledTask wakes Claude to work through the Word Requests.
	scheduledTask *coreutils.ScheduledTask
}

// Config is where the Module looks Words up; an empty field means the real one.
type Config struct {
	JishoURL    string
	KanjiAPIURL string
	// KanjiAPIPace is how far apart kanjiapi.dev is asked; 0 means a second, which it allows.
	KanjiAPIPace time.Duration

	// WordRequestsTriggerURL and WordRequestsTriggerToken are the scheduled task's API trigger. Empty means none:
	// Claude is never woken.
	WordRequestsTriggerURL   string
	WordRequestsTriggerToken string
}

// NewJapaneseModule returns the Module over db, its own database.
func NewJapaneseModule(ctx context.Context, db *mongo.Database, core coremodel.CoreService, cfg Config) (*Module, error) {
	db = coreutils.WithOptions(db)
	if cfg.JishoURL == "" {
		cfg.JishoURL = "https://jisho.org"
	}
	if cfg.KanjiAPIURL == "" {
		cfg.KanjiAPIURL = "https://kanjiapi.dev"
	}
	if cfg.KanjiAPIPace == 0 {
		cfg.KanjiAPIPace = time.Second
	}
	wordsRepo := repository.NewWords(ctx, db)
	if wordsRepo.IsError() {
		return nil, wordsRepo.Error()
	}
	kanjiRepo := repository.NewKanji(ctx, db)
	if kanjiRepo.IsError() {
		return nil, kanjiRepo.Error()
	}
	requestsRepo := repository.NewWordRequests(ctx, db)
	if requestsRepo.IsError() {
		return nil, requestsRepo.Error()
	}
	cardsRepo := repository.NewCards(ctx, db)
	if cardsRepo.IsError() {
		return nil, cardsRepo.Error()
	}
	reviewsRepo := repository.NewReviews(ctx, db)
	if reviewsRepo.IsError() {
		return nil, reviewsRepo.Error()
	}
	words, kanji, requests := wordsRepo.MustGet(), kanjiRepo.MustGet(), requestsRepo.MustGet()
	cards, reviews := cardsRepo.MustGet(), reviewsRepo.MustGet()

	settings := service.NewSettings(repository.NewSettings(db))
	scheduledTask := coreutils.NewScheduledTask(repository.NewScheduledTask(db), service.WordRequestsQueue(requests),
		coreutils.Trigger{URL: cfg.WordRequestsTriggerURL, Token: cfg.WordRequestsTriggerToken, Env: "WORD_REQUESTS_TRIGGER"}, core.Now)
	return &Module{
		search:        service.NewSearch(words, kanji),
		words:         service.NewWords(words, repository.NewGroups(db), kanji, cards, reviews),
		kanji:         service.NewKanji(kanji, repository.NewIrregularComponents(db), words),
		reviews:       service.NewReviews(words, requests, cards, reviews, repository.NewDecks(db), settings, core),
		settings:      settings,
		lookup:        service.NewLookup(kanji, cfg.JishoURL, cfg.KanjiAPIURL, cfg.KanjiAPIPace),
		requests:      service.NewWordRequests(requests, words, cards, scheduledTask, core.Now),
		scheduledTask: scheduledTask,
	}, nil
}

func (m *Module) Assistant() coremodel.Assistant {
	return coremodel.Assistant{Name: "japanese"}
}

func (m *Module) ToolProvider() coremodel.ToolProvider {
	return toolProvider{m}
}

// NotificationProvider tells the Owner about the Word Requests that need them.
func (m *Module) NotificationProvider() coremodel.NotificationProvider {
	return m.requests
}

// TickJob wakes Claude for Word Requests still waiting, such as those whose run stopped.
func (m *Module) TickJob() coremodel.TickJob {
	return tickJob{m}
}

type tickJob struct{ m *Module }

func (j tickJob) RunAtTick(ctx context.Context) error {
	return j.m.scheduledTask.WakeAtTick(ctx)
}

// toolProvider gathers the Tools of the Module's services.
type toolProvider struct{ m *Module }

func (p toolProvider) ToolsDescription() string {
	return "search your Words and Kanji, add, change, merge and delete your Words, and work through your Word Requests"
}

func (p toolProvider) Tools() []coremodel.Tool {
	return slices.Concat(p.m.words.Tools(), p.m.search.Tools(), p.m.kanji.Tools(), p.m.lookup.Tools(), p.m.requests.Tools())
}

func (m *Module) Routes(mux *http.ServeMux) {
	m.search.Routes(mux)
	m.words.Routes(mux)
	m.kanji.Routes(mux)
	m.reviews.Routes(mux)
	m.settings.Routes(mux)
	m.lookup.Routes(mux)
	m.requests.Routes(mux)
}
