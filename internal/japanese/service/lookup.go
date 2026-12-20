package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

// LookupService looks Words and Kanji up on jisho.org and kanjiapi.dev, for Claude to decide how to store them.
type LookupService struct {
	kanji       model.KanjiRepository
	jishoURL    string
	kanjiAPIURL string
	client      *http.Client

	// kanjiAPIPace is across every call on this instance; next is when kanjiapi.dev may be asked again.
	kanjiAPIPace time.Duration
	paceMu       sync.Mutex
	next         time.Time
}

// kanjiAPIAttempts is how many times kanjiapi.dev is asked about one Kanji before its answer counts as unknown.
const kanjiAPIAttempts = 3

func NewLookup(kanji model.KanjiRepository, jishoURL, kanjiAPIURL string, kanjiAPIPace time.Duration) *LookupService {
	return &LookupService{
		kanji:        kanji,
		jishoURL:     strings.TrimSuffix(jishoURL, "/"),
		kanjiAPIURL:  strings.TrimSuffix(kanjiAPIURL, "/"),
		client:       &http.Client{Timeout: 15 * time.Second},
		kanjiAPIPace: kanjiAPIPace,
	}
}

func (s *LookupService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/lookup/kanji/{kanji}", s.getKanjiLookup)
}

const maxLookupWords = 5

// getKanjiLookup asks kanjiapi.dev and jisho.org at once, only about a kanji the Owner hasn't stored.
func (s *LookupService) getKanjiLookup(w http.ResponseWriter, r *http.Request) {
	character := r.PathValue("kanji")
	if first, size := utf8.DecodeRuneInString(character); size != len(character) || !isKanji(first) {
		http.Error(w, "kanji must be one kanji", http.StatusBadRequest)
		return
	}
	stored := s.kanji.GetOneByCharacter(r.Context(), character)
	switch {
	case stored.IsOk():
		coreutils.WriteJSON(w, http.StatusConflict, model.StoredKanjiJSON{ID: stored.MustGet().ID})
		return
	case !errors.Is(stored.Error(), coreutils.ErrNotFound):
		coreutils.ServerError(w, stored.Error())
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	var words []model.LookupWordJSON
	done := make(chan struct{})
	go func() {
		defer close(done)
		words = s.commonWordsWith(ctx, character)
	}()
	asked := s.askKanjiAPI(ctx, character)
	k := asked.OrEmpty()
	if asked.IsError() || !k.known || !k.found {
		cancel() // Jisho's words would go unused: don't wait for them
	}
	<-done
	if asked.IsError() {
		if r.Context().Err() == nil { // otherwise the app gave up on the request: nothing to answer
			coreutils.ServerError(w, asked.Error())
		}
		return
	}
	if !k.known {
		http.Error(w, "kanjiapi.dev couldn't be asked; try again later", http.StatusServiceUnavailable)
		return
	}
	if !k.found {
		http.Error(w, "kanjiapi.dev doesn't know this kanji", http.StatusNotFound)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, model.KanjiLookupJSON{
		Kanji:    character,
		Meanings: utils.OrEmptyList(k.Meanings),
		On:       utils.OrEmptyList(k.OnReadings),
		Kun:      utils.OrEmptyList(k.KunReadings),
		Strokes:  k.StrokeCount,
		Grade:    k.Grade,
		Joyo:     isJoyo(k.Grade),
		JLPT:     mo.PointerToOption(k.JLPT),
		Words:    words,
	})
}

// commonWordsWith is none if jisho.org doesn't answer.
func (s *LookupService) commonWordsWith(ctx context.Context, character string) []model.LookupWordJSON {
	words := []model.LookupWordJSON{}
	found := s.searchJisho(ctx, character)
	if found.IsError() {
		return words
	}
	for _, d := range found.MustGet().Data {
		if len(words) == maxLookupWords {
			break
		}
		if !d.IsCommon || len(d.Japanese) == 0 || len(d.Senses) == 0 {
			continue
		}
		first := d.Japanese[0]
		spelling := first.Word
		if spelling == "" {
			spelling = first.Reading
		}
		if !strings.Contains(spelling, character) {
			continue
		}
		words = append(words, model.LookupWordJSON{Word: spelling, Reading: first.Reading, Meanings: utils.OrEmptyList(d.Senses[0].English)})
	}
	return words
}

func (s *LookupService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "japanese_lookup_jisho",
		Description: "Looks a word or phrase up on jisho.org, as the add-word rules need: each entry's slug, spellings with readings " +
			"(the usual one first), JLPT level (such as jlpt-n2, which decides the Group), whether it is common, and its senses with English meanings, " +
			"parts of speech, jisho's tags (such as \"Usually written using kana alone\"), see also and antonyms. " +
			"A phrase jisho doesn't list is a collocation, not an Expression. Answers {\"entries\": [...]}, best match first.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"keyword":{"type":"string","description":"A spelling, a reading, or an English word, as jisho.org's search takes it."}},` +
			`"required":["keyword"]}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.lookupJishoTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_check_joyo",
		Description: "Checks each Kanji in a text, as the jōyō check before any write needs: whether it is a stored Kanji, " +
			"and whether it is jōyō by kanjiapi.dev's grade (1 to 8 is jōyō; none, 9 or 10 isn't). " +
			"A Word with a Kanji that isn't jōyō gets the joyogai Word Tag. joyo is null when kanjiapi.dev couldn't tell " +
			"(it rate-limits): check again later, and never take null as not jōyō. kanjiapi.dev is asked about one Kanji a second. " +
			"Answers {\"kanji\": [{\"kanji\", \"stored\", \"joyo\", \"grade\"}]}, each Kanji once.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"text":{"type":"string","description":"A Word's spelling, or any text with Kanji in it."}},"required":["text"]}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.checkJoyoTool(ctx, arguments).Get()
		},
	}}
}

func (s *LookupService) checkJoyoTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	var characters []string
	for _, r := range args.Text {
		if isKanji(r) && !slices.Contains(characters, string(r)) {
			characters = append(characters, string(r))
		}
	}
	if len(characters) == 0 {
		return mo.Err[any](fmt.Errorf("%q has no Kanji", args.Text))
	}
	stored := s.kanji.GetManyBySpelling(ctx, args.Text)
	if stored.IsError() {
		return mo.Err[any](stored.Error())
	}
	answer := model.JoyoJSON{}
	for _, character := range characters {
		asked := s.askKanjiAPI(ctx, character)
		if asked.IsError() {
			return mo.Err[any](asked.Error())
		}
		k := asked.MustGet()
		j := model.KanjiJoyoJSON{
			Kanji:  character,
			Stored: slices.ContainsFunc(stored.MustGet(), func(k model.Kanji) bool { return k.Kanji == character }),
			Grade:  k.Grade,
		}
		if k.known {
			j.Joyo = mo.Some(isJoyo(k.Grade))
		}
		answer.Kanji = append(answer.Kanji, j)
	}
	return mo.Ok[any](answer)
}

// isJoyo is whether kanjiapi.dev's grade is 1 to 8. None, as for a kanji it doesn't know, isn't jōyō.
func isJoyo(grade mo.Option[int]) bool {
	g, ok := grade.Get()
	return ok && g >= 1 && g <= 8
}

// kanjiAPIKanji is what kanjiapi.dev said about a kanji. known is false if it couldn't tell, as when it rate-limits;
// found is false when it doesn't know the kanji (404).
type kanjiAPIKanji struct {
	found, known bool
	Grade        mo.Option[int]
	StrokeCount  int
	Meanings     []string
	KunReadings  []string
	OnReadings   []string
	// JLPT is a pointer, as one in an unexpected shape decodes to 0 there, and to None in a mo.Option.
	JLPT *int
}

// askKanjiAPI asks at most kanjiAPIAttempts times, at kanjiapi.dev's pace.
func (s *LookupService) askKanjiAPI(ctx context.Context, character string) mo.Result[kanjiAPIKanji] {
	address := s.kanjiAPIURL + "/v1/kanji/" + url.PathEscape(character)
	for range kanjiAPIAttempts {
		if err := s.waitForKanjiAPI(ctx); err != nil {
			return mo.Err[kanjiAPIKanji](err)
		}
		status, body, err := s.fetch(ctx, address)
		switch {
		case err != nil:
			continue
		case status == http.StatusNotFound:
			return mo.Ok(kanjiAPIKanji{known: true})
		case status != http.StatusOK:
			continue
		}
		var k kanjiAPIKanji
		var reply map[string]json.RawMessage
		if json.Unmarshal(body, &reply) != nil {
			continue
		}
		raw, ok := reply["grade"]
		if !ok {
			continue // rate limited: kanjiapi.dev answers without a grade
		}
		if json.Unmarshal(raw, &k.Grade) != nil {
			continue
		}
		// The rest is read field by field: one in a shape nobody expected is left empty rather
		// than losing the grade, which japanese_check_joyo depends on.
		_ = json.Unmarshal(reply["stroke_count"], &k.StrokeCount)
		_ = json.Unmarshal(reply["meanings"], &k.Meanings)
		_ = json.Unmarshal(reply["kun_readings"], &k.KunReadings)
		_ = json.Unmarshal(reply["on_readings"], &k.OnReadings)
		_ = json.Unmarshal(reply["jlpt"], &k.JLPT)
		k.found, k.known = true, true
		return mo.Ok(k)
	}
	return mo.Ok(kanjiAPIKanji{})
}

// waitForKanjiAPI also books the next turn.
func (s *LookupService) waitForKanjiAPI(ctx context.Context) error {
	s.paceMu.Lock()
	defer s.paceMu.Unlock()
	if wait := time.Until(s.next); wait > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	s.next = time.Now().Add(s.kanjiAPIPace)
	return nil
}

func (s *LookupService) fetch(ctx context.Context, address string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, nil, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, body, err
}

func (s *LookupService) lookupJishoTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Keyword string `json:"keyword"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	keyword := strings.TrimSpace(args.Keyword)
	if keyword == "" {
		return mo.Err[any](errors.New("keyword is required"))
	}
	found := s.searchJisho(ctx, keyword)
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	answer := model.JishoJSON{Entries: []model.JishoEntryJSON{}}
	for _, d := range found.MustGet().Data {
		entry := model.JishoEntryJSON{Slug: d.Slug, IsCommon: d.IsCommon, JLPT: utils.OrEmptyList(d.JLPT)}
		for _, j := range d.Japanese {
			entry.Japanese = append(entry.Japanese, model.JishoJapaneseJSON(j))
		}
		for _, sense := range d.Senses {
			entry.Senses = append(entry.Senses, model.JishoSenseJSON{
				English:       utils.OrEmptyList(sense.English),
				PartsOfSpeech: utils.OrEmptyList(sense.PartsOfSpeech),
				Tags:          utils.OrEmptyList(sense.Tags),
				SeeAlso:       utils.OrEmptyList(sense.SeeAlso),
				Antonyms:      utils.OrEmptyList(sense.Antonyms),
			})
		}
		answer.Entries = append(answer.Entries, entry)
	}
	return mo.Ok[any](answer)
}

// jishoSearch is jisho.org's word search answer.
type jishoSearch struct {
	Data []struct {
		Slug     string   `json:"slug"`
		IsCommon bool     `json:"is_common"`
		JLPT     []string `json:"jlpt"`
		Japanese []struct {
			Word    string `json:"word"`
			Reading string `json:"reading"`
		} `json:"japanese"`
		Senses []struct {
			English       []string `json:"english_definitions"`
			PartsOfSpeech []string `json:"parts_of_speech"`
			Tags          []string `json:"tags"`
			SeeAlso       []string `json:"see_also"`
			Antonyms      []string `json:"antonyms"`
		} `json:"senses"`
	} `json:"data"`
}

func (s *LookupService) searchJisho(ctx context.Context, keyword string) mo.Result[jishoSearch] {
	var found jishoSearch
	if err := s.get(ctx, s.jishoURL+"/api/v1/search/words?"+url.Values{"keyword": {keyword}}.Encode(), &found); err != nil {
		return mo.Err[jishoSearch](err)
	}
	return mo.Ok(found)
}

// get decodes address's JSON into v, failing unless it answers 200.
func (s *LookupService) get(ctx context.Context, address string, v any) error {
	host := address
	if u, err := url.Parse(address); err == nil {
		host = u.Host
	}
	status, body, err := s.fetch(ctx, address)
	if err != nil {
		return fmt.Errorf("asking %s: %w", host, err)
	}
	if status != http.StatusOK {
		return fmt.Errorf("%s answered %d %s; try again later", host, status, http.StatusText(status))
	}
	return json.Unmarshal(body, v)
}
