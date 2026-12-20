package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

// WordsService answers the Word page. It reads Cards and their Reviews to show how the Word's Cards stand and to
// delete them with the Word.
type WordsService struct {
	words   model.WordsRepository
	groups  model.GroupsRepository
	kanji   model.KanjiRepository
	cards   model.CardsRepository
	reviews model.ReviewsRepository
}

func NewWords(words model.WordsRepository, groups model.GroupsRepository, kanji model.KanjiRepository,
	cards model.CardsRepository, reviews model.ReviewsRepository) *WordsService {
	return &WordsService{words: words, groups: groups, kanji: kanji, cards: cards, reviews: reviews}
}

func (s *WordsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/words/{id}", s.getWord)
}

func (s *WordsService) getWord(w http.ResponseWriter, r *http.Request) {
	word := s.words.GetOneByID(r.Context(), r.PathValue("id"))
	if word.IsError() {
		if errors.Is(word.Error(), coreutils.ErrNotFound) {
			http.Error(w, "there's no such Word", http.StatusNotFound)
			return
		}
		coreutils.ServerError(w, word.Error())
		return
	}
	j := s.wordJSON(r.Context(), word.MustGet())
	if j.IsError() {
		coreutils.ServerError(w, j.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, j.MustGet())
}

func (s *WordsService) wordJSON(ctx context.Context, word model.Word) mo.Result[model.WordJSON] {
	groupRes := s.groups.GetOneByKey(ctx, word.Group)
	if groupRes.IsError() && !errors.Is(groupRes.Error(), coreutils.ErrNotFound) {
		return mo.Err[model.WordJSON](groupRes.Error())
	}
	// Every Word's Group is stored; if one isn't, its key is all there is to show.
	group := groupRes.OrElse(model.Group{Key: word.Group, Name: word.Group})
	j := model.WordJSON{
		ID:        word.ID,
		Word:      word.Word,
		Hiragana:  utils.OrNull(word.Hiragana),
		Spanish:   word.Spanish,
		Type:      word.Type,
		Group:     model.GroupJSON{Key: group.Key, Name: group.Name, ImageURL: utils.OrNull(group.ImageURL)},
		Tags:      utils.OrEmptyList(word.Tags),
		Register:  model.ToRegisterJSON(word.Register),
		Notes:     utils.OrNull(word.Notes),
		Sentences: []model.SentenceJSON{},
		Hints:     []model.HintJSON{},
	}
	if j.Type == nil {
		j.Type = map[string]int{}
	}
	for _, sentence := range word.Sentences {
		j.Sentences = append(j.Sentences, model.SentenceJSON(sentence))
	}
	wordLinks := s.wordLinkJSONs(ctx, word.WordLinks)
	if wordLinks.IsError() {
		return mo.Err[model.WordJSON](wordLinks.Error())
	}
	j.WordLinks = wordLinks.MustGet()
	for _, hint := range word.Hints {
		j.Hints = append(j.Hints, model.HintJSON{Text: hint.Text, Note: utils.OrNull(hint.Note)})
	}
	kanji := s.kanji.GetManyBySpelling(ctx, word.Word)
	if kanji.IsError() {
		return mo.Err[model.WordJSON](kanji.Error())
	}
	j.Kanji = utils.ToKanjiRowJSONs(kanji.MustGet())
	cards := s.cardJSONs(ctx, word)
	if cards.IsError() {
		return mo.Err[model.WordJSON](cards.Error())
	}
	j.Cards = cards.MustGet()
	return mo.Ok(j)
}

// cardJSONs are paused while the Word isn't studied for the JLPT.
func (s *WordsService) cardJSONs(ctx context.Context, word model.Word) mo.Result[[]model.WordCardJSON] {
	cards := s.cards.GetManyByWord(ctx, word.ID)
	if cards.IsError() {
		return mo.Err[[]model.WordCardJSON](cards.Error())
	}
	paused := !model.StudiedForJLPT(word.Group, word.Tags)
	list := []model.WordCardJSON{}
	for _, card := range cards.MustGet() {
		reviews := s.reviews.CountByCard(ctx, card.ID)
		if reviews.IsError() {
			return mo.Err[[]model.WordCardJSON](reviews.Error())
		}
		j := model.WordCardJSON{
			Deck: card.Deck, State: states[card.Schedule.State], Lapses: card.Schedule.Lapses,
			Leech: card.Leech, Reviews: reviews.MustGet(), Paused: paused,
		}
		if card.Schedule.State != fsrs.New {
			j.Due = mo.Some(card.Schedule.Due)
		}
		list = append(list, j)
	}
	return mo.Ok(list)
}

// deleteCards deletes the Reviews first, so that a delete or merge stopped halfway still finds the Cards when run
// again.
func (s *WordsService) deleteCards(ctx context.Context, wordID string) mo.Result[bool] {
	cards := s.cards.GetManyByWord(ctx, wordID)
	if cards.IsError() {
		return mo.Err[bool](cards.Error())
	}
	ids := make([]string, len(cards.MustGet()))
	for i, card := range cards.MustGet() {
		ids[i] = card.ID
	}
	deletion := s.reviews.DeleteByCards(ctx, ids)
	if deletion.IsError() {
		return deletion
	}
	return s.cards.DeleteByWord(ctx, wordID)
}

// wordLinkJSONs leave out any to a Word that isn't stored.
func (s *WordsService) wordLinkJSONs(ctx context.Context, wordLinks []model.WordLink) mo.Result[[]model.WordLinkJSON] {
	list := []model.WordLinkJSON{}
	if len(wordLinks) == 0 {
		return mo.Ok(list)
	}
	ids := make([]string, len(wordLinks))
	for i, wordLink := range wordLinks {
		ids[i] = wordLink.WordID
	}
	others := s.words.GetManyByIDs(ctx, ids)
	if others.IsError() {
		return mo.Err[[]model.WordLinkJSON](others.Error())
	}
	byID := map[string]model.WordRowJSON{}
	for _, row := range utils.ToWordRowJSONs(others.MustGet()) {
		byID[row.ID] = row
	}
	for _, wordLink := range wordLinks {
		other, ok := byID[wordLink.WordID]
		if !ok {
			continue
		}
		list = append(list, model.WordLinkJSON{
			Kind:       wordLink.Kind,
			Note:       utils.OrNull(wordLink.Note),
			NuanceTags: utils.OrEmptyList(wordLink.NuanceTags),
			Word:       other,
		})
	}
	return mo.Ok(list)
}

func (s *WordsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "japanese_get_word",
		Description: "Gets the stored Words with an id, or with a spelling or reading (\"word\" matches either), " +
			"with every field: reading, Spanish meaning, type, Group, Word Tags, notes, example sentences, " +
			"Word Links (with the other Word's spelling, reading, Spanish meaning and Group), Hints, the Kanji in its spelling, " +
			"and its Cards, one per Deck: state, due, lapses (how often it was forgotten), leech, reviews and paused. No Tool changes a Card's schedule. " +
			"Use it to see whether a Word is already stored before adding it. Answers {\"words\": [...]}, empty if none match.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string","description":"A Word's id."},` +
			`"word":{"type":"string","description":"A spelling or a reading, such as 足跡 or あしあと."}}}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getWordTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_list_tags",
		Description: "Lists the Word Tags and the Nuance Tags in use, each with how many times, most used first. " +
			"Check it before inventing a tag, and reuse an existing one rather than add a near-duplicate (rare, not uncommon). " +
			"Answers {\"wordTags\": [{\"tag\", \"count\"}], \"nuanceTags\": [...]}.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listTagsTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_add_word",
		Description: "Adds a new Word. word is its kanji spelling if it has one, however rare, with the reading in hiragana; " +
			"a Word with no kanji spelling is stored in kana with no hiragana (a reading equal to its kana spelling counts as none). spanish is short, comma-separated senses with context in parentheses. " +
			"type maps parts of speech (noun, suru, no_adj, na_adj, i_adj, adv, verb, adj_noun, adv_noun, counter) to the form shown: " +
			"1 or 2 plain, 3 ～に, 4 ～と, 5 ～的, 6 ～的に, 7 ～たる, 8 ～を. group must be a stored Group's key. " +
			"tags are Word Tags in snake_case; check japanese_list_tags first. written, spoken, casual and formal aren't Word Tags: " +
			"register rates the Word instead, medium from -2 (very spoken) to 2 (very written) and formality from -2 (very casual) to 2 (very formal), 0 neutral; " +
			"rate every Word you add. " +
			"Refused if a Word with the same spelling and reading is stored (another reading of a spelling is a different Word). " +
			"Add Word Links and Hints afterwards. Answers {\"id\"}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"word":{"type":"string","description":"The kanji spelling, or the kana if it has none."},` +
			`"hiragana":{"type":"string","description":"The reading; leave out for a kana Word."},` +
			`"spanish":{"type":"string"},` +
			`"type":{"type":"object","additionalProperties":{"type":"integer","minimum":1,"maximum":8}},` +
			`"group":{"type":"string","description":"A Group's key, such as jlpt_n2."},` +
			`"tags":{"type":"array","items":{"type":"string"}},` +
			registerSchema + `,` +
			`"notes":{"type":"string","description":"Such as JLPT N2, or a short Spanish note."},` +
			`"sentences":{"type":"array","items":{"type":"object","properties":{` +
			`"sentence":{"type":"string"},"translation":{"type":"string","description":"In English."}},` +
			`"required":["sentence","translation"]}}},` +
			`"required":["word","spanish","type","group"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.addWordTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_update_word",
		Description: "Changes only the fields given of the Word with id, leaving the rest as they are: word, hiragana, spanish, type, " +
			"tags (the whole list), register, notes, sentences (the whole list). An empty hiragana makes it a kana Word; empty notes removes them. " +
			"register rates the Word as japanese_add_word says, replacing any rating, and removes the Word Tags written, spoken, casual and formal; " +
			"rate an Unrated Word (register null) whenever you work on it. " +
			"Use it to improve a Word already stored, such as moving a kana Word to its kanji spelling with usually_kana. " +
			"It never changes the Group (japanese_change_group) or Word Links and Hints (their own Tools). " +
			"Refused if the new spelling and reading are another Word's. Answers the Word as it is now.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string"},"word":{"type":"string"},"hiragana":{"type":"string"},"spanish":{"type":"string"},` +
			`"type":{"type":"object","additionalProperties":{"type":"integer","minimum":1,"maximum":8}},` +
			`"tags":{"type":"array","items":{"type":"string"}},` + registerSchema + `,"notes":{"type":"string"},` +
			`"sentences":{"type":"array","items":{"type":"object","properties":{` +
			`"sentence":{"type":"string"},"translation":{"type":"string"}},"required":["sentence","translation"]}}},` +
			`"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.updateWordTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_list_unrated_words",
		Description: "Lists a batch of Unrated Words, those whose register is null, to rate with japanese_rate_words: " +
			"Words with Cards (studied for the JLPT) first, then the rest, each oldest first. limit is 1 to 50, 25 if left out. " +
			"Each Word comes with what rating it needs: its Word Tags (written, spoken, casual and formal among them on Words not yet rated), " +
			"notes, first example sentence, and its sides of its Word Links, each with its Nuance Tags (how the other Word differs from this one) " +
			"and the other Word's register (null while Unrated). A Word skipped stays first in the next batch. " +
			"Answers {\"words\": [...], \"remaining\"}: how many Words are Unrated in all, this batch included.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"limit":{"type":"integer","minimum":1,"maximum":` + strconv.Itoa(maxRatedAtOnce) + `}}}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listUnratedWordsTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_rate_words",
		Description: "Rates many Words' Registers at once, as japanese_update_word's register does: each one's medium from -2 (very spoken) " +
			"to 2 (very written) and formality from -2 (very casual) to 2 (very formal), replacing any rating and removing the Word Tags " +
			"written, spoken, casual and formal. ratings is 1 to 50 of {id, medium, formality}. Every rating is checked first: " +
			"if any is invalid or names a Word that isn't stored, none is written. Answers {\"rated\", \"remaining\"}: " +
			"how many Words are still Unrated.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"ratings":{"type":"array","minItems":1,"maxItems":` +
			strconv.Itoa(maxRatedAtOnce) + `,"items":{"type":"object","properties":{"id":{"type":"string"},` +
			`"medium":{"type":"integer","minimum":-2,"maximum":2},"formality":{"type":"integer","minimum":-2,"maximum":2}},` +
			`"required":["id","medium","formality"]}}},"required":["ratings"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.rateWordsTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_add_word_link",
		Description: "Links two stored Words both ways. from gets a side about to: kind (synonym, antonym or related), " +
			"note (in English: how the to Word differs from the from Word, no JLPT level) and nuanceTags " +
			"(how the to Word is used compared with the from Word, such as formal, written, rare, expression, part). " +
			"to gets the way back automatically, with noteBack (the same note if left out) and the opposite Nuance Tags: " +
			"formal and casual, spoken and written, expression and part swap; others stay. " +
			"A side is skipped if that Word already links to the other; change it with japanese_update_word_link. " +
			"Answers {\"fromSideWritten\", \"backSideWritten\"}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"from":{"type":"string","description":"A Word's id."},"to":{"type":"string","description":"The other Word's id."},` +
			`"kind":{"type":"string","enum":["synonym","antonym","related"]},` +
			`"note":{"type":"string"},"nuanceTags":{"type":"array","items":{"type":"string"}},` +
			`"noteBack":{"type":"string","description":"The way back's note, about the from Word."}},` +
			`"required":["from","to","kind"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.addWordLinkTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_update_word_link",
		Description: "Changes only from's side of its Word Link to to: the kind, note or nuanceTags given (nuanceTags is the whole list). " +
			"The way back is left as it is; change it with another call, from the other Word. Answers the from Word as it is now.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"from":{"type":"string"},"to":{"type":"string"},` +
			`"kind":{"type":"string","enum":["synonym","antonym","related"]},` +
			`"note":{"type":"string"},"nuanceTags":{"type":"array","items":{"type":"string"}}},` +
			`"required":["from","to"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.updateWordLinkTool(ctx, arguments).Get()
		},
	}, {
		Name:        "japanese_remove_word_link",
		Description: "Removes the Word Link between two Words: both sides. Answers {\"fromSideRemoved\", \"backSideRemoved\"}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"from":{"type":"string"},"to":{"type":"string"}},"required":["from","to"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.removeWordLinkTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_add_hint",
		Description: "Adds a Hint to a Word: a one-way, text-only pointer to an everyday word that isn't stored as a Word, " +
			"such as 天気, with an optional note. It has no other side. A stored Word gets a Word Link instead (japanese_add_word_link), " +
			"so text that a stored Word is spelled or read as is refused. A Hint with the same text is skipped. Answers {\"written\"}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"word":{"type":"string","description":"The id of the Word that gets the Hint."},` +
			`"text":{"type":"string","description":"The everyday word, such as 天気."},"note":{"type":"string"}},` +
			`"required":["word","text"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.addHintTool(ctx, arguments).Get()
		},
	}, {
		Name:        "japanese_remove_hint",
		Description: "Removes a Word's Hint with that text.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"word":{"type":"string","description":"The id of the Word with the Hint."},"text":{"type":"string"}},` +
			`"required":["word","text"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.removeHintTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_delete_word",
		Description: "Deletes a Word, every Word Link to it, on every other Word, and its Cards with their Reviews. It can't be undone: ask the Owner first. " +
			"To keep what a duplicate holds, use japanese_merge_words instead.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.deleteWordTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_merge_words",
		Description: "Merges two Words that are the same: keeps one and deletes the other. Merge first, then set the kept Word's " +
			"fields with japanese_update_word, which can only take the removed Word's spelling and reading once it is gone. The removed Word's Word Links and Hints move to the kept one, except those it already has " +
			"and any link between the two; Word Links on other Words that pointed at the removed Word now point at the kept one. " +
			"The removed Word's Cards and their Reviews are deleted; the kept Word keeps its own. " +
			"It can't be undone: ask the Owner first. Answers the kept Word as it is now.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"keep":{"type":"string","description":"The id of the Word that stays."},` +
			`"remove":{"type":"string","description":"The id of the Word merged into it and deleted."}},` +
			`"required":["keep","remove"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.mergeWordsTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_change_group",
		Description: "Moves a Word to another stored Group, such as from gaming to jlpt_n2 once jisho tags it N2. " +
			"Ask the Owner first. Answers the Word as it is now.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string"},"group":{"type":"string","description":"A stored Group's key."}},"required":["id","group"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.changeGroupTool(ctx, arguments).Get()
		},
	}}
}

// deleteWordTool removes the Word Links to the Word first, so that a delete that fails halfway can be run again.
func (s *WordsService) deleteWordTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	wordRes := s.storedWord(ctx, args.ID)
	if wordRes.IsError() {
		return mo.Err[any](wordRes.Error())
	}
	word := wordRes.MustGet()
	unlinked := s.words.RemoveWordLinksTo(ctx, word.ID)
	if unlinked.IsError() {
		return mo.Err[any](unlinked.Error())
	}
	cardsDeleted := s.deleteCards(ctx, word.ID)
	if cardsDeleted.IsError() {
		return mo.Err[any](cardsDeleted.Error())
	}
	deletion := s.words.Delete(ctx, word.ID)
	if deletion.IsError() {
		return mo.Err[any](deletion.Error())
	}
	return mo.Ok[any](model.WordDeletedJSON{Deleted: word.ID})
}

// mergeWordsTool's steps are separate writes, each safe to run again: a merge that fails halfway is finished by
// merging again.
func (s *WordsService) mergeWordsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Keep   string `json:"keep"`
		Remove string `json:"remove"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if args.Keep == args.Remove {
		return mo.Err[any](errors.New("keep and remove must be two different Words"))
	}
	keepRes := s.storedWord(ctx, args.Keep)
	if keepRes.IsError() {
		return mo.Err[any](keepRes.Error())
	}
	removeRes := s.storedWord(ctx, args.Remove)
	if removeRes.IsError() {
		return mo.Err[any](removeRes.Error())
	}
	keep, remove := keepRes.MustGet(), removeRes.MustGet()
	for _, side := range remove.WordLinks {
		if side.WordID == keep.ID {
			continue
		}
		added := s.words.AddWordLinkSide(ctx, keep.ID, side)
		if added.IsError() {
			return mo.Err[any](added.Error())
		}
	}
	for _, hint := range remove.Hints {
		added := s.words.AddHint(ctx, keep.ID, hint)
		if added.IsError() {
			return mo.Err[any](added.Error())
		}
	}
	repointed := s.words.RepointWordLinks(ctx, remove.ID, keep.ID)
	if repointed.IsError() {
		return mo.Err[any](repointed.Error())
	}
	// The Word kept keeps its own Cards; the removed Word's go with it.
	cardsDeleted := s.deleteCards(ctx, remove.ID)
	if cardsDeleted.IsError() {
		return mo.Err[any](cardsDeleted.Error())
	}
	deletion := s.words.Delete(ctx, remove.ID)
	if deletion.IsError() {
		return mo.Err[any](deletion.Error())
	}
	return mo.TupleToResult[any](s.wordPage(ctx, keep.ID).Get())
}

func (s *WordsService) changeGroupTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID    string `json:"id"`
		Group string `json:"group"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if err := s.checkGroup(ctx, args.Group); err != nil {
		return mo.Err[any](err)
	}
	moved := s.words.SetGroup(ctx, args.ID, args.Group)
	if moved.IsError() {
		return mo.Err[any](noWord(args.ID, moved.Error()))
	}
	return mo.TupleToResult[any](s.wordPage(ctx, args.ID).Get())
}

// storedWord fails saying there's no Word with id.
func (s *WordsService) storedWord(ctx context.Context, id string) mo.Result[model.Word] {
	word := s.words.GetOneByID(ctx, id)
	if word.IsError() {
		return mo.Err[model.Word](noWord(id, word.Error()))
	}
	return word
}

// wordPage is what the Tools that change a Word answer.
func (s *WordsService) wordPage(ctx context.Context, id string) mo.Result[model.WordJSON] {
	word := s.storedWord(ctx, id)
	if word.IsError() {
		return mo.Err[model.WordJSON](word.Error())
	}
	return s.wordJSON(ctx, word.MustGet())
}

func noWord(id string, err error) error {
	if errors.Is(err, coreutils.ErrNotFound) {
		return fmt.Errorf("there's no Word with id %q", id)
	}
	return err
}

func (s *WordsService) addHintTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Word string `json:"word"`
		Text string `json:"text"`
		Note string `json:"note"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	text := checkSpelling(args.Text)
	if text.IsError() {
		return mo.Err[any](errors.New("text is required, at most 100 characters"))
	}
	note := checkNotes(args.Note)
	if note.IsError() {
		return mo.Err[any](note.Error())
	}
	word := s.storedWord(ctx, args.Word)
	if word.IsError() {
		return mo.Err[any](word.Error())
	}
	stored := s.words.GetManyBySpellingOrReading(ctx, text.MustGet())
	if stored.IsError() {
		return mo.Err[any](stored.Error())
	}
	if len(stored.MustGet()) > 0 {
		return mo.Err[any](fmt.Errorf("%s is a stored Word (id %s): link it with japanese_add_word_link instead", text.MustGet(), stored.MustGet()[0].ID))
	}
	written := s.words.AddHint(ctx, args.Word, model.Hint{Text: text.MustGet(), Note: note.MustGet()})
	if written.IsError() {
		return mo.Err[any](written.Error())
	}
	return mo.Ok[any](model.HintWrittenJSON{Written: written.MustGet()})
}

func (s *WordsService) removeHintTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Word string `json:"word"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	removed := s.words.RemoveHint(ctx, args.Word, strings.TrimSpace(args.Text))
	if removed.IsError() {
		return mo.Err[any](removed.Error())
	}
	if !removed.MustGet() {
		return mo.Err[any](fmt.Errorf("the Word with id %s has no Hint %q", args.Word, args.Text))
	}
	return mo.TupleToResult[any](s.wordPage(ctx, args.Word).Get())
}

func (s *WordsService) updateWordLinkTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var sentFields map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &sentFields); err != nil {
		return mo.Err[any](err)
	}
	var args struct {
		From       string   `json:"from"`
		To         string   `json:"to"`
		Kind       string   `json:"kind"`
		Note       string   `json:"note"`
		NuanceTags []string `json:"nuanceTags"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if err := checkWordLinkEnds(args.From, args.To); err != nil {
		return mo.Err[any](err)
	}
	var changes model.WordLinkChanges
	if isSent(sentFields, "kind") {
		if err := checkKind(args.Kind); err != nil {
			return mo.Err[any](err)
		}
		changes.Kind = mo.Some(args.Kind)
	}
	if isSent(sentFields, "note") {
		note := checkNotes(args.Note)
		if note.IsError() {
			return mo.Err[any](note.Error())
		}
		changes.Note = mo.Some(note.MustGet())
	}
	if isSent(sentFields, "nuanceTags") {
		tags := checkTags(args.NuanceTags, "Nuance Tag")
		if tags.IsError() {
			return mo.Err[any](tags.Error())
		}
		changes.NuanceTags = mo.Some(tags.MustGet())
	}
	if changes.Kind.IsAbsent() && changes.Note.IsAbsent() && changes.NuanceTags.IsAbsent() {
		return mo.Err[any](errors.New("give at least one of kind, note and nuanceTags to change"))
	}
	updated := s.words.UpdateWordLinkSide(ctx, args.From, args.To, changes)
	if updated.IsError() {
		if errors.Is(updated.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](errors.New("from has no Word Link to to: add one with japanese_add_word_link"))
		}
		return mo.Err[any](updated.Error())
	}
	return mo.TupleToResult[any](s.wordPage(ctx, args.From).Get())
}

func (s *WordsService) removeWordLinkTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if err := checkWordLinkEnds(args.From, args.To); err != nil {
		return mo.Err[any](err)
	}
	fromSide := s.words.RemoveWordLinkSide(ctx, args.From, args.To)
	if fromSide.IsError() {
		return mo.Err[any](fromSide.Error())
	}
	backSide := s.words.RemoveWordLinkSide(ctx, args.To, args.From)
	if backSide.IsError() {
		return mo.Err[any](backSide.Error())
	}
	removed := model.WordLinkRemovedJSON{FromSideRemoved: fromSide.MustGet(), BackSideRemoved: backSide.MustGet()}
	if !removed.FromSideRemoved && !removed.BackSideRemoved {
		return mo.Err[any](errors.New("there's no Word Link between them"))
	}
	return mo.Ok[any](removed)
}

var wordLinkKinds = []string{"synonym", "antonym", "related"}

func checkKind(kind string) error {
	if !slices.Contains(wordLinkKinds, kind) {
		return fmt.Errorf("kind must be one of %s", strings.Join(wordLinkKinds, ", "))
	}
	return nil
}

func checkWordLinkEnds(from, to string) error {
	switch {
	case from == "" || to == "":
		return errors.New("from and to are required")
	case from == to:
		return errors.New("a Word has no Word Link to itself")
	}
	return nil
}

// isSent is whether a Tool was sent field, even empty.
func isSent(sentFields map[string]json.RawMessage, field string) bool {
	_, ok := sentFields[field]
	return ok
}

// oppositeNuanceTags swap on a Word Link's way back.
var oppositeNuanceTags = map[string]string{
	"formal": "casual", "casual": "formal",
	"spoken": "written", "written": "spoken",
	"expression": "part", "part": "expression",
}

func (s *WordsService) addWordLinkTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		From       string            `json:"from"`
		To         string            `json:"to"`
		Kind       string            `json:"kind"`
		Note       string            `json:"note"`
		NuanceTags []string          `json:"nuanceTags"`
		NoteBack   mo.Option[string] `json:"noteBack"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if err := checkWordLinkEnds(args.From, args.To); err != nil {
		return mo.Err[any](err)
	}
	if err := checkKind(args.Kind); err != nil {
		return mo.Err[any](err)
	}
	noteRes := checkNotes(args.Note)
	if noteRes.IsError() {
		return mo.Err[any](noteRes.Error())
	}
	note, noteBack := noteRes.MustGet(), noteRes.MustGet()
	if sent, ok := args.NoteBack.Get(); ok {
		back := checkNotes(sent)
		if back.IsError() {
			return mo.Err[any](back.Error())
		}
		noteBack = back.MustGet()
	}
	nuanceTagsRes := checkTags(args.NuanceTags, "Nuance Tag")
	if nuanceTagsRes.IsError() {
		return mo.Err[any](nuanceTagsRes.Error())
	}
	nuanceTags := nuanceTagsRes.MustGet()
	stored := s.words.GetManyByIDs(ctx, []string{args.From, args.To})
	if stored.IsError() {
		return mo.Err[any](stored.Error())
	}
	if len(stored.MustGet()) != 2 {
		return mo.Err[any](errors.New("from and to must both be stored Words' ids"))
	}
	backTags := make([]string, len(nuanceTags))
	for i, tag := range nuanceTags {
		backTags[i] = tag
		if opposite, ok := oppositeNuanceTags[tag]; ok {
			backTags[i] = opposite
		}
	}
	fromSide := s.words.AddWordLinkSide(ctx, args.From,
		model.WordLink{WordID: args.To, Kind: args.Kind, Note: note, NuanceTags: nuanceTags})
	if fromSide.IsError() {
		return mo.Err[any](fromSide.Error())
	}
	backSide := s.words.AddWordLinkSide(ctx, args.To,
		model.WordLink{WordID: args.From, Kind: args.Kind, Note: noteBack, NuanceTags: backTags})
	if backSide.IsError() {
		return mo.Err[any](backSide.Error())
	}
	return mo.Ok[any](model.WordLinkWrittenJSON{FromSideWritten: fromSide.MustGet(), BackSideWritten: backSide.MustGet()})
}

func (s *WordsService) addWordTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var fields model.WordBody
	if err := json.Unmarshal(arguments, &fields); err != nil {
		return mo.Err[any](err)
	}
	wordRes := s.checkNewWord(ctx, fields)
	if wordRes.IsError() {
		return mo.Err[any](wordRes.Error())
	}
	word := wordRes.MustGet()
	id := s.words.Insert(ctx, word)
	if id.IsError() {
		if errors.Is(id.Error(), model.ErrWordExists) {
			return mo.Err[any](fmt.Errorf("%s (%s) is already stored: look at it with japanese_get_word and improve it instead", word.Word, word.Hiragana))
		}
		return mo.Err[any](id.Error())
	}
	return mo.Ok[any](coremodel.CreatedJSON{ID: id.MustGet()})
}

const (
	maxSpellingLength = 100
	maxSpanishLength  = 500
	maxNotesLength    = 2000
	maxTags           = 30
	maxTagLength      = 40
	maxSentences      = 10
	maxSentenceLength = 500
)

var wordTypes = []string{"noun", "suru", "no_adj", "na_adj", "i_adj", "adv", "verb", "adj_noun", "adv_noun", "counter"}

// registerSchema is the register property of the Tools that take one.
const registerSchema = `"register":{"type":"object","description":"The Word's Register (ADR 0021): ` +
	`where it sits from spoken to written, and from casual to formal, for the sense in its Spanish meaning.",` +
	`"properties":{"medium":{"type":"integer","minimum":-2,"maximum":2,"description":"-2 very spoken, -1 spoken, 0 neutral, 1 written, 2 very written."},` +
	`"formality":{"type":"integer","minimum":-2,"maximum":2,"description":"-2 very casual, -1 casual, 0 neutral, 1 formal, 2 very formal."}},` +
	`"required":["medium","formality"]}`

var snakeCase = regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`)

func (s *WordsService) checkNewWord(ctx context.Context, fields model.WordBody) mo.Result[model.Word] {
	spelling := checkSpelling(fields.Word)
	if spelling.IsError() {
		return mo.Err[model.Word](spelling.Error())
	}
	sentReading := checkReading(fields.Hiragana)
	if sentReading.IsError() {
		return mo.Err[model.Word](sentReading.Error())
	}
	reading := readingOf(spelling.MustGet(), sentReading.MustGet())
	if reading.IsError() {
		return mo.Err[model.Word](reading.Error())
	}
	spanish := checkSpanish(fields.Spanish)
	if spanish.IsError() {
		return mo.Err[model.Word](spanish.Error())
	}
	partsOfSpeech := checkType(fields.Type)
	if partsOfSpeech.IsError() {
		return mo.Err[model.Word](partsOfSpeech.Error())
	}
	tags := checkWordTags(fields.Tags)
	if tags.IsError() {
		return mo.Err[model.Word](tags.Error())
	}
	word := model.Word{
		Word: spelling.MustGet(), Hiragana: reading.MustGet(), Spanish: spanish.MustGet(),
		Type: partsOfSpeech.MustGet(), Tags: tags.MustGet(), Group: fields.Group,
	}
	if sent, ok := fields.Register.Get(); ok {
		register := checkRegister(sent)
		if register.IsError() {
			return mo.Err[model.Word](register.Error())
		}
		word.Register = mo.Some(register.MustGet())
	}
	notes := checkNotes(fields.Notes)
	if notes.IsError() {
		return mo.Err[model.Word](notes.Error())
	}
	sentences := checkSentences(fields.Sentences)
	if sentences.IsError() {
		return mo.Err[model.Word](sentences.Error())
	}
	word.Notes, word.Sentences = notes.MustGet(), sentences.MustGet()
	if err := s.checkGroup(ctx, word.Group); err != nil {
		return mo.Err[model.Word](err)
	}
	return mo.Ok(word)
}

func (s *WordsService) checkGroup(ctx context.Context, key string) error {
	group := s.groups.GetOneByKey(ctx, key)
	if errors.Is(group.Error(), coreutils.ErrNotFound) {
		return fmt.Errorf("%q isn't a stored Group", key)
	}
	return group.Error()
}

// The checks below each check one field as sent, and return it as stored.

func checkSpelling(spelling string) mo.Result[string] {
	spelling = strings.TrimSpace(spelling)
	if spelling == "" || utf8.RuneCountInString(spelling) > maxSpellingLength {
		return mo.Err[string](fmt.Errorf("word is required, at most %d characters", maxSpellingLength))
	}
	return mo.Ok(spelling)
}

func checkReading(reading string) mo.Result[string] {
	reading = strings.TrimSpace(reading)
	if utf8.RuneCountInString(reading) > maxSpellingLength {
		return mo.Err[string](fmt.Errorf("hiragana must be at most %d characters", maxSpellingLength))
	}
	return mo.Ok(reading)
}

func checkSpanish(spanish string) mo.Result[string] {
	spanish = strings.TrimSpace(spanish)
	if spanish == "" || utf8.RuneCountInString(spanish) > maxSpanishLength {
		return mo.Err[string](fmt.Errorf("spanish is required, at most %d characters", maxSpanishLength))
	}
	return mo.Ok(spanish)
}

func checkNotes(notes string) mo.Result[string] {
	notes = strings.TrimSpace(notes)
	if utf8.RuneCountInString(notes) > maxNotesLength {
		return mo.Err[string](fmt.Errorf("notes must be at most %d characters", maxNotesLength))
	}
	return mo.Ok(notes)
}

func checkType(partsOfSpeech map[string]int) mo.Result[map[string]int] {
	if len(partsOfSpeech) == 0 {
		return mo.Err[map[string]int](fmt.Errorf("type needs at least one of %s", strings.Join(wordTypes, ", ")))
	}
	for kind, form := range partsOfSpeech {
		if !slices.Contains(wordTypes, kind) {
			return mo.Err[map[string]int](fmt.Errorf("type %q isn't one of %s", kind, strings.Join(wordTypes, ", ")))
		}
		if form < 1 || form > 8 {
			return mo.Err[map[string]int](fmt.Errorf("type %s is %d; the form must be 1 to 8", kind, form))
		}
	}
	return mo.Ok(partsOfSpeech)
}

// registerTags are the Word Tags a Word's Register replaced (ADR 0021). They stay Nuance Tags.
var registerTags = []string{"written", "spoken", "casual", "formal"}

func checkWordTags(tags []string) mo.Result[[]string] {
	checked := checkTags(tags, "Word Tag")
	if checked.IsError() {
		return checked
	}
	for _, tag := range checked.MustGet() {
		if slices.Contains(registerTags, tag) {
			return mo.Err[[]string](fmt.Errorf("%s isn't a Word Tag any more: rate how spoken or written, and how casual or formal, "+
				"the Word is with its register (medium and formality, each from -2 to 2)", tag))
		}
	}
	return checked
}

// checkTags checks Word Tags or Nuance Tags, as kind names them.
func checkTags(tags []string, kind string) mo.Result[[]string] {
	tags = utils.OrEmptyList(tags)
	if len(tags) > maxTags {
		return mo.Err[[]string](fmt.Errorf("at most %d %ss", maxTags, kind))
	}
	for _, tag := range tags {
		if !snakeCase.MatchString(tag) || len(tag) > maxTagLength {
			return mo.Err[[]string](fmt.Errorf("%s %q must be snake_case, such as written or usually_kana", kind, tag))
		}
	}
	return mo.Ok(tags)
}

func checkRegister(sent model.RegisterJSON) mo.Result[model.Register] {
	medium, hasMedium := sent.Medium.Get()
	formality, hasFormality := sent.Formality.Get()
	if !hasMedium || !hasFormality {
		return mo.Err[model.Register](errors.New("register needs both medium and formality, each from -2 to 2"))
	}
	for _, rating := range []struct {
		name string
		step int
	}{{"medium", medium}, {"formality", formality}} {
		if rating.step < -2 || rating.step > 2 {
			return mo.Err[model.Register](fmt.Errorf("register's %s is %d; each rating is a step from -2 to 2", rating.name, rating.step))
		}
	}
	return mo.Ok(model.Register{Medium: medium, Formality: formality})
}

// readingOf counts a kana Word's reading equal to its spelling as none, so that one Word per spelling and reading
// holds however the reading was sent.
func readingOf(spelling, reading string) mo.Result[string] {
	if !strings.ContainsFunc(spelling, isKanji) {
		if reading == spelling {
			return mo.Ok("")
		}
		return mo.Ok(reading)
	}
	if reading == "" || strings.ContainsFunc(reading, isKanji) {
		return mo.Err[string](fmt.Errorf("%s is spelled with Kanji, so it needs its reading in kana, in hiragana", spelling))
	}
	return mo.Ok(reading)
}

func checkSentences(sent []model.SentenceJSON) mo.Result[[]model.Sentence] {
	if len(sent) > maxSentences {
		return mo.Err[[]model.Sentence](fmt.Errorf("at most %d sentences", maxSentences))
	}
	sentences := []model.Sentence{}
	for _, s := range sent {
		s.Sentence, s.Translation = strings.TrimSpace(s.Sentence), strings.TrimSpace(s.Translation)
		if s.Sentence == "" || s.Translation == "" ||
			utf8.RuneCountInString(s.Sentence) > maxSentenceLength || utf8.RuneCountInString(s.Translation) > maxSentenceLength {
			return mo.Err[[]model.Sentence](fmt.Errorf("each sentence needs its translation, each at most %d characters", maxSentenceLength))
		}
		sentences = append(sentences, model.Sentence(s))
	}
	return mo.Ok(sentences)
}

var updatableFields = []string{"word", "hiragana", "spanish", "type", "tags", "register", "notes", "sentences"}

func (s *WordsService) updateWordTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var sentFields map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &sentFields); err != nil {
		return mo.Err[any](err)
	}
	var id string
	if err := json.Unmarshal(sentFields["id"], &id); err != nil || id == "" {
		return mo.Err[any](errors.New("id is required"))
	}
	delete(sentFields, "id")
	if isSent(sentFields, "group") {
		return mo.Err[any](errors.New("a Word's Group is changed with japanese_change_group"))
	}
	for field := range sentFields {
		if !slices.Contains(updatableFields, field) {
			return mo.Err[any](fmt.Errorf("%q isn't a field japanese_update_word changes: only %s; Word Links and Hints have their own Tools",
				field, strings.Join(updatableFields, ", ")))
		}
	}
	if len(sentFields) == 0 {
		return mo.Err[any](fmt.Errorf("give at least one of %s to change", strings.Join(updatableFields, ", ")))
	}
	var body model.WordBody
	if err := json.Unmarshal(arguments, &body); err != nil {
		return mo.Err[any](err)
	}
	stored := s.storedWord(ctx, id)
	if stored.IsError() {
		return mo.Err[any](stored.Error())
	}
	changes := checkChanges(sentFields, body, stored.MustGet())
	if changes.IsError() {
		return mo.Err[any](changes.Error())
	}
	updated := s.words.Update(ctx, id, changes.MustGet())
	if updated.IsError() {
		if errors.Is(updated.Error(), model.ErrWordExists) {
			return mo.Err[any](errors.New("another Word already has that spelling and reading: merge the two with japanese_merge_words, " +
				"then update the kept Word"))
		}
		return mo.Err[any](noWord(id, updated.Error()))
	}
	return mo.TupleToResult[any](s.wordPage(ctx, id).Get())
}

// checkChanges checks only the fields sent. A new spelling or reading is checked with the other as it will be stored.
func checkChanges(sentFields map[string]json.RawMessage, body model.WordBody, stored model.Word) mo.Result[model.WordChanges] {
	var changes model.WordChanges
	checkString := func(field string, value string, checkValue func(string) mo.Result[string], into *mo.Option[string]) error {
		if !isSent(sentFields, field) {
			return nil
		}
		checked := checkValue(value)
		if checked.IsError() {
			return checked.Error()
		}
		*into = mo.Some(checked.MustGet())
		return nil
	}
	if err := checkString("word", body.Word, checkSpelling, &changes.Word); err != nil {
		return mo.Err[model.WordChanges](err)
	}
	if err := checkString("hiragana", body.Hiragana, checkReading, &changes.Hiragana); err != nil {
		return mo.Err[model.WordChanges](err)
	}
	if changes.Word.IsPresent() || changes.Hiragana.IsPresent() {
		reading := readingOf(changes.Word.OrElse(stored.Word), changes.Hiragana.OrElse(stored.Hiragana))
		if reading.IsError() {
			return mo.Err[model.WordChanges](reading.Error())
		}
		changes.Hiragana = mo.Some(reading.MustGet())
	}
	if err := checkString("spanish", body.Spanish, checkSpanish, &changes.Spanish); err != nil {
		return mo.Err[model.WordChanges](err)
	}
	if err := checkString("notes", body.Notes, checkNotes, &changes.Notes); err != nil {
		return mo.Err[model.WordChanges](err)
	}
	if isSent(sentFields, "type") {
		partsOfSpeech := checkType(body.Type)
		if partsOfSpeech.IsError() {
			return mo.Err[model.WordChanges](partsOfSpeech.Error())
		}
		changes.Type = partsOfSpeech.MustGet()
	}
	if isSent(sentFields, "tags") {
		tags := checkWordTags(body.Tags)
		if tags.IsError() {
			return mo.Err[model.WordChanges](tags.Error())
		}
		changes.Tags = mo.Some(tags.MustGet())
	}
	if isSent(sentFields, "register") {
		// null is sent but has no ratings: no Tool makes a Word Unrated again.
		sent, ok := body.Register.Get()
		if !ok {
			return mo.Err[model.WordChanges](errors.New("register needs both medium and formality; a rated Word can't be made Unrated again"))
		}
		register := checkRegister(sent)
		if register.IsError() {
			return mo.Err[model.WordChanges](register.Error())
		}
		changes.Register = mo.Some(register.MustGet())
		// Taken out where stored, so a change to the Word Tags made meanwhile isn't lost.
		changes.RemoveTags = registerTags
	}
	if isSent(sentFields, "sentences") {
		sentences := checkSentences(body.Sentences)
		if sentences.IsError() {
			return mo.Err[model.WordChanges](sentences.Error())
		}
		changes.Sentences = mo.Some(sentences.MustGet())
	}
	return mo.Ok(changes)
}

const (
	maxRatedAtOnce       = 50
	defaultUnratedListed = 25
)

func (s *WordsService) listUnratedWordsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Limit mo.Option[int] `json:"limit"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	limit := args.Limit.OrElse(defaultUnratedListed)
	if limit < 1 || limit > maxRatedAtOnce {
		return mo.Err[any](fmt.Errorf("limit is 1 to %d", maxRatedAtOnce))
	}
	words := s.words.GetManyUnrated(ctx, limit)
	if words.IsError() {
		return mo.Err[any](words.Error())
	}
	remaining := s.words.CountUnrated(ctx)
	if remaining.IsError() {
		return mo.Err[any](remaining.Error())
	}
	// The other Words of the whole batch's Word Links, read at once.
	ids := []string{}
	for _, word := range words.MustGet() {
		for _, wordLink := range word.WordLinks {
			ids = append(ids, wordLink.WordID)
		}
	}
	byID := map[string]model.Word{}
	if len(ids) > 0 {
		others := s.words.GetManyByIDs(ctx, ids)
		if others.IsError() {
			return mo.Err[any](others.Error())
		}
		for _, other := range others.MustGet() {
			byID[other.ID] = other
		}
	}
	answer := model.UnratedJSON{Words: []model.UnratedWordJSON{}, Remaining: remaining.MustGet()}
	for _, word := range words.MustGet() {
		answer.Words = append(answer.Words, unratedWordJSON(word, byID))
	}
	return mo.Ok[any](answer)
}

// unratedWordJSON has the other Word of each Word Link, found in byID, with its Register to compare.
func unratedWordJSON(word model.Word, byID map[string]model.Word) model.UnratedWordJSON {
	j := model.UnratedWordJSON{
		ID: word.ID, Word: word.Word, Hiragana: utils.OrNull(word.Hiragana), Spanish: word.Spanish, Group: word.Group,
		Tags: utils.OrEmptyList(word.Tags), Notes: utils.OrNull(word.Notes), WordLinks: []model.UnratedLinkJSON{},
	}
	if len(word.Sentences) > 0 {
		sentence := model.SentenceJSON(word.Sentences[0])
		j.Sentence = &sentence
	}
	for _, wordLink := range word.WordLinks {
		other, ok := byID[wordLink.WordID]
		if !ok {
			continue
		}
		j.WordLinks = append(j.WordLinks, model.UnratedLinkJSON{
			Kind: wordLink.Kind, Note: utils.OrNull(wordLink.Note), NuanceTags: utils.OrEmptyList(wordLink.NuanceTags),
			Word: model.RatedRowJSON{ID: other.ID, Word: other.Word, Spanish: other.Spanish, Register: model.ToRegisterJSON(other.Register)},
		})
	}
	return j
}

func (s *WordsService) rateWordsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Ratings []struct {
			ID string `json:"id"`
			model.RegisterJSON
		} `json:"ratings"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if len(args.Ratings) == 0 || len(args.Ratings) > maxRatedAtOnce {
		return mo.Err[any](fmt.Errorf("ratings needs 1 to %d of {id, medium, formality}", maxRatedAtOnce))
	}
	registers := map[string]model.Register{}
	ids := []string{}
	for _, rating := range args.Ratings {
		if rating.ID == "" {
			return mo.Err[any](errors.New("each rating needs the Word's id"))
		}
		// An id is hex, stored in lower case: in capitals it is the same Word.
		id := strings.ToLower(rating.ID)
		if _, twice := registers[id]; twice {
			return mo.Err[any](fmt.Errorf("Word %q is rated twice; rate each Word once", rating.ID))
		}
		register := checkRegister(rating.RegisterJSON)
		if register.IsError() {
			return mo.Err[any](fmt.Errorf("Word %q: %w", rating.ID, register.Error()))
		}
		registers[id] = register.MustGet()
		ids = append(ids, id)
	}
	stored := s.words.GetManyByIDs(ctx, ids)
	if stored.IsError() {
		return mo.Err[any](stored.Error())
	}
	found := map[string]bool{}
	for _, word := range stored.MustGet() {
		found[word.ID] = true
	}
	missing := []string{}
	for _, id := range ids {
		if !found[id] {
			missing = append(missing, strconv.Quote(id))
		}
	}
	if len(missing) > 0 {
		return mo.Err[any](fmt.Errorf("no Word was rated: %s aren't stored Words; check each id with japanese_get_word", strings.Join(missing, ", ")))
	}
	rated := s.words.SetRegisters(ctx, registers, registerTags)
	if rated.IsError() {
		if errors.Is(rated.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](errors.New("some ids aren't stored Words, so no Word was rated: check each id with japanese_get_word"))
		}
		return mo.Err[any](rated.Error())
	}
	remaining := s.words.CountUnrated(ctx)
	if remaining.IsError() {
		return mo.Err[any](remaining.Error())
	}
	return mo.Ok[any](model.RatedJSON{Rated: rated.MustGet(), Remaining: remaining.MustGet()})
}

func (s *WordsService) listTagsTool(ctx context.Context, _ json.RawMessage) mo.Result[any] {
	counts := s.words.CountTags(ctx)
	if counts.IsError() {
		return mo.Err[any](counts.Error())
	}
	return mo.Ok[any](model.TagsJSON{WordTags: tagCountJSONs(counts.MustGet().WordTags), NuanceTags: tagCountJSONs(counts.MustGet().NuanceTags)})
}

// tagCountJSONs is [] if there are none.
func tagCountJSONs(counts []model.TagCount) []model.TagCountJSON {
	list := make([]model.TagCountJSON, len(counts))
	for i, c := range counts {
		list[i] = model.TagCountJSON(c)
	}
	return list
}

func (s *WordsService) getWordTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID   string `json:"id"`
		Word string `json:"word"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	var found []model.Word
	switch {
	case args.ID != "" && args.Word != "", args.ID == "" && args.Word == "":
		return mo.Err[any](errors.New(`give either "id" or "word"`))
	case args.ID != "":
		word := s.words.GetOneByID(ctx, args.ID)
		if word.IsError() && !errors.Is(word.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](word.Error())
		}
		if word.IsOk() {
			found = []model.Word{word.MustGet()}
		}
	default:
		words := s.words.GetManyBySpellingOrReading(ctx, args.Word)
		if words.IsError() {
			return mo.Err[any](words.Error())
		}
		found = words.MustGet()
	}
	answer := model.WordsJSON{Words: []model.WordJSON{}}
	for _, word := range found {
		j := s.wordJSON(ctx, word)
		if j.IsError() {
			return mo.Err[any](j.Error())
		}
		answer.Words = append(answer.Words, j.MustGet())
	}
	return mo.Ok[any](answer)
}
