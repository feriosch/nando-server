package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

type KanjiService struct {
	kanji     model.KanjiRepository
	irregular model.IrregularComponentsRepository // for the Kanji's Components
	words     model.WordsRepository               // for those spelled with it
}

func NewKanji(kanji model.KanjiRepository, irregular model.IrregularComponentsRepository, words model.WordsRepository) *KanjiService {
	return &KanjiService{kanji: kanji, irregular: irregular, words: words}
}

func (s *KanjiService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/kanji", s.getCandidates)
	mux.HandleFunc("GET /api/japanese/kanji/{id}", s.getKanji)
}

// maxCandidates is as many as a Drawing has.
const maxCandidates = 8

// getCandidates answers which of a Drawing's Candidates are stored Kanji, in the order asked.
func (s *KanjiService) getCandidates(w http.ResponseWriter, r *http.Request) {
	candidates := strings.TrimSpace(r.URL.Query().Get("kanji"))
	if utf8.RuneCountInString(candidates) > maxCandidates {
		http.Error(w, fmt.Sprintf("kanji is more than %d kanji", maxCandidates), http.StatusBadRequest)
		return
	}
	stored := s.kanji.GetManyBySpelling(r.Context(), candidates)
	if stored.IsError() {
		coreutils.ServerError(w, stored.Error())
		return
	}
	found := make([]model.CandidateKanjiJSON, len(stored.MustGet()))
	for i, k := range stored.MustGet() {
		found[i] = model.CandidateKanjiJSON{ID: k.ID, Kanji: k.Kanji, Spanish: k.Spanish, V1: k.V1}
	}
	coreutils.WriteJSON(w, http.StatusOK, found)
}

const maxKanjiWords = 50

func (s *KanjiService) getKanji(w http.ResponseWriter, r *http.Request) {
	kanji := s.kanji.GetOneByID(r.Context(), r.PathValue("id"))
	if kanji.IsError() {
		if errors.Is(kanji.Error(), coreutils.ErrNotFound) {
			http.Error(w, "there's no such Kanji", http.StatusNotFound)
			return
		}
		coreutils.ServerError(w, kanji.Error())
		return
	}
	j := s.kanjiJSON(r.Context(), kanji.MustGet())
	if j.IsError() {
		coreutils.ServerError(w, j.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, j.MustGet())
}

func (s *KanjiService) kanjiJSON(ctx context.Context, kanji model.Kanji) mo.Result[model.KanjiJSON] {
	components := s.components(ctx, kanji.Components)
	if components.IsError() {
		return mo.Err[model.KanjiJSON](components.Error())
	}
	words := s.words.GetManyByKanji(ctx, kanji.Kanji, maxKanjiWords)
	if words.IsError() {
		return mo.Err[model.KanjiJSON](words.Error())
	}
	return mo.Ok(model.KanjiJSON{
		ID:         kanji.ID,
		Kanji:      kanji.Kanji,
		Spanish:    kanji.Spanish,
		On:         utils.OrNull(kanji.On),
		Kun:        utils.OrNull(kanji.Kun),
		V1:         kanji.V1,
		V2:         mo.EmptyableToOption(kanji.V2),
		Story:      utils.OrNull(kanji.Story),
		Components: components.MustGet(),
		Words:      utils.ToWordRowJSONs(words.MustGet()),
	})
}

func (s *KanjiService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "japanese_get_kanji",
		Description: "Gets a stored Kanji by its character, as its page shows it: Spanish keyword, on and kun readings, " +
			"its numbers in Heisig's Remembering the Kanji (v1, v2), its story, its Components, and up to 50 Words spelled with it. " +
			"Fails if the Kanji isn't stored.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"kanji":{"type":"string","description":"One character, such as 海."}},"required":["kanji"]}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getKanjiTool(ctx, arguments).Get()
		},
	}}
}

func (s *KanjiService) getKanjiTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Kanji string `json:"kanji"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if utf8.RuneCountInString(args.Kanji) != 1 {
		return mo.Err[any](fmt.Errorf("kanji must be one character, not %q", args.Kanji))
	}
	kanji := s.kanji.GetOneByCharacter(ctx, args.Kanji)
	if kanji.IsError() {
		if errors.Is(kanji.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](fmt.Errorf("%s isn't a stored Kanji", args.Kanji))
		}
		return mo.Err[any](kanji.Error())
	}
	return mo.TupleToResult[any](s.kanjiJSON(ctx, kanji.MustGet()).Get())
}

// components are in the order of keywords. As benkyo worked them out, a keyword stored as an irregular shape is that
// shape even if a Kanji has it too.
func (s *KanjiService) components(ctx context.Context, keywords []string) mo.Result[[]model.ComponentJSON] {
	list := []model.ComponentJSON{}
	if len(keywords) == 0 {
		return mo.Ok(list)
	}
	irregular := s.irregular.GetManyByKeywords(ctx, keywords)
	if irregular.IsError() {
		return mo.Err[[]model.ComponentJSON](irregular.Error())
	}
	kanji := s.kanji.GetManyByKeywords(ctx, keywords)
	if kanji.IsError() {
		return mo.Err[[]model.ComponentJSON](kanji.Error())
	}
	byKeyword := map[string]model.KanjiRowJSON{}
	for _, row := range utils.ToKanjiRowJSONs(kanji.MustGet()) {
		byKeyword[row.Spanish] = row
	}
	for _, keyword := range keywords {
		c := model.ComponentJSON{Name: keyword}
		if row, ok := byKeyword[keyword]; ok && !slices.Contains(irregular.MustGet(), keyword) {
			c.Kanji = &row
		}
		list = append(list, c)
	}
	return mo.Ok(list)
}
