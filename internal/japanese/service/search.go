package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/samber/mo"
	"golang.org/x/text/unicode/norm"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

// SearchService answers the search screen from Words and Kanji: it serves no single collection.
type SearchService struct {
	words model.WordsRepository
	kanji model.KanjiRepository
}

func NewSearch(words model.WordsRepository, kanji model.KanjiRepository) *SearchService {
	return &SearchService{words: words, kanji: kanji}
}

func (s *SearchService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/search", s.search)
}

const (
	maxWords   = 50
	maxKanji   = 20
	maxQLength = 100
)

func (s *SearchService) search(w http.ResponseWriter, r *http.Request) {
	q := normalize(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > maxQLength {
		http.Error(w, "q is longer than 100 characters", http.StatusBadRequest)
		return
	}
	if q == "" {
		coreutils.WriteJSON(w, http.StatusOK, model.SearchJSON{Words: []model.WordRowJSON{}, Kanji: []model.KanjiRowJSON{}})
		return
	}
	found := s.searchAll(r.Context(), q)
	if found.IsError() {
		coreutils.ServerError(w, found.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, found.MustGet())
}

// normalize is q in NFC, so an accent or dakuten sent as a combining mark matches the stored, composed letter.
func normalize(q string) string {
	return norm.NFC.String(strings.TrimSpace(q))
}

func (s *SearchService) searchAll(ctx context.Context, q string) mo.Result[model.SearchJSON] {
	words := s.words.GetManyBySearch(ctx, q, maxWords)
	if words.IsError() {
		return mo.Err[model.SearchJSON](words.Error())
	}
	kanji := s.kanji.GetManyBySearch(ctx, q, maxKanji)
	if kanji.IsError() {
		return mo.Err[model.SearchJSON](kanji.Error())
	}
	return mo.Ok(model.SearchJSON{Words: utils.ToWordRowJSONs(words.MustGet()), Kanji: utils.ToKanjiRowJSONs(kanji.MustGet())})
}

func (s *SearchService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "japanese_search",
		Description: "Searches the stored Words and Kanji as the search screen does: Words whose spelling, reading or " +
			"Spanish meaning contains q, exact matches first, then shorter ones; and Kanji in q or whose Spanish meaning contains it. " +
			"Spanish ignores accents and case. With \"in\", it searches one field of the Words only, and no Kanji: " +
			"\"spelling\" finds Word Link candidates sharing a Kanji (q is the Kanji), \"spanish\" those with a similar meaning. " +
			"Answers {\"words\": [rows], \"kanji\": [rows]}, at most 50 Words and 20 Kanji.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"q":{"type":"string","description":"What to find, at most 100 characters."},` +
			`"in":{"type":"string","enum":["spelling","spanish"],"description":"Search only this field of the Words."}},` +
			`"required":["q"]}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.searchTool(ctx, arguments).Get()
		},
	}}
}

func (s *SearchService) searchTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Q  string `json:"q"`
		In string `json:"in"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	q := normalize(args.Q)
	switch {
	case q == "":
		return mo.Err[any](errors.New("q is required"))
	case utf8.RuneCountInString(q) > maxQLength:
		return mo.Err[any](errors.New("q is longer than 100 characters"))
	case args.In == "":
		return mo.TupleToResult[any](s.searchAll(ctx, q).Get())
	}
	field := model.WordField(args.In)
	if field != model.SpellingField && field != model.SpanishField {
		return mo.Err[any](fmt.Errorf(`"in" must be %q or %q, not %q`, model.SpellingField, model.SpanishField, args.In))
	}
	words := s.words.GetManyBySearchIn(ctx, q, field, maxWords)
	if words.IsError() {
		return mo.Err[any](words.Error())
	}
	return mo.Ok[any](model.SearchJSON{Words: utils.ToWordRowJSONs(words.MustGet()), Kanji: []model.KanjiRowJSON{}})
}
