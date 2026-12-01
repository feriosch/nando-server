package tests

import (
	"reflect"
	"strings"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The Tools the backfill rates every Word's Register with (ADR 0021): one
// lists Unrated Words with what rating them needs, one rates many at once.

// unratedJSON is what japanese_list_unrated_words answers.
type unratedJSON struct {
	Words     []unratedWordJSON `json:"words"`
	Remaining int               `json:"remaining"`
}

// unratedWordJSON is an Unrated Word with what rating it needs.
type unratedWordJSON struct {
	ID        string            `json:"id"`
	Word      string            `json:"word"`
	Hiragana  *string           `json:"hiragana"`
	Spanish   string            `json:"spanish"`
	Group     string            `json:"group"`
	Tags      []string          `json:"tags"`
	Notes     *string           `json:"notes"`
	Sentence  *sentenceJSON     `json:"sentence"`
	WordLinks []unratedLinkJSON `json:"wordLinks"`
}

// unratedLinkJSON is one side of an Unrated Word's Word Links, with the
// other Word's Register.
type unratedLinkJSON struct {
	Kind       string       `json:"kind"`
	Note       *string      `json:"note"`
	NuanceTags []string     `json:"nuanceTags"`
	Word       ratedRowJSON `json:"word"`
}

// ratedRowJSON is the other Word of a Word Link, as the listing shows it.
type ratedRowJSON struct {
	ID       string        `json:"id"`
	Word     string        `json:"word"`
	Spanish  string        `json:"spanish"`
	Register *registerJSON `json:"register"`
}

// ratedJSON is what japanese_rate_words answers.
type ratedJSON struct {
	Rated     int `json:"rated"`
	Remaining int `json:"remaining"`
}

func spellingsOfUnrated(listed unratedJSON) []string {
	got := []string{}
	for _, w := range listed.Words {
		got = append(got, w.Word)
	}
	return got
}

func TestTheUnratedWordsAreListedWordsWithCardsFirst(t *testing.T) {
	n, phone := signedInBrowser(t)
	// Stored oldest first: an Unrated Word without Cards, a rated one, then
	// Unrated Words with Cards, by Group and by the jlpt_n1 Word Tag.
	found := word("見つける", "みつける", "encontrar", "literature")
	rated := word("甚だ", "はなはだ", "sumamente", "jlpt_n1")
	rated["register"] = bson.M{"medium": 2, "formality": 2}
	n2 := word("一層", "いっそう", "aún más", "jlpt_n2")
	tagged := word("囁く", "ささやく", "susurrar", "anime")
	tagged["tags"] = bson.A{"jlpt_n1"}
	basic := word("天気", "てんき", "tiempo", "basic")
	n.store("words", found, rated, n2, tagged, basic)
	session := phone.connect()

	got := callTool[unratedJSON](t, session, "japanese_list_unrated_words", map[string]any{})

	if want := []string{"一層", "囁く", "見つける", "天気"}; !reflect.DeepEqual(spellingsOfUnrated(got), want) {
		t.Errorf("listed = %v, want %v", spellingsOfUnrated(got), want)
	}
	if got.Remaining != 4 {
		t.Errorf("remaining = %d, want 4", got.Remaining)
	}

	limited := callTool[unratedJSON](t, session, "japanese_list_unrated_words", map[string]any{"limit": 1})

	if !reflect.DeepEqual(spellingsOfUnrated(limited), []string{"一層"}) || limited.Remaining != 4 {
		t.Errorf("with limit 1: %v, remaining %d; want [一層], 4", spellingsOfUnrated(limited), limited.Remaining)
	}
	toolFails(t, session, "japanese_list_unrated_words", map[string]any{"limit": 51})
	toolFails(t, session, "japanese_list_unrated_words", map[string]any{"limit": 0})
}

func TestAnUnratedWordIsListedWithWhatRatingItNeeds(t *testing.T) {
	n, phone := signedInBrowser(t)
	// 言う is stored first, so it is the oldest Unrated Word.
	say := word("言う", "いう", "decir", "jlpt_n2")
	formalOne := word("申す", "もうす", "decir (humilde)", "jlpt_n2")
	formalOne["register"] = bson.M{"medium": 0, "formality": 2}
	unratedOne := word("喋る", "しゃべる", "charlar", "jlpt_n2")
	say["tags"] = bson.A{"common", "written"}
	say["notes"] = "El verbo neutro."
	say["sentences"] = bson.A{
		bson.M{"sentence": "何も言わなかった。", "translation": "No dijo nada."},
		bson.M{"sentence": "そう言った。", "translation": "Lo dijo así."},
	}
	say["related"] = bson.A{
		bson.M{"wordId": formalOne["_id"], "type": "synonym", "note": "humilde", "tags": bson.A{"formal", "humble"}},
		bson.M{"wordId": unratedOne["_id"], "type": "synonym", "note": "", "tags": bson.A{"casual", "spoken"}},
		bson.M{"word": "話す", "type": "related", "note": "", "tags": bson.A{}},
	}
	n.store("words", say, formalOne, unratedOne)
	session := phone.connect()

	got := callTool[unratedJSON](t, session, "japanese_list_unrated_words", map[string]any{"limit": 1})

	want := unratedWordJSON{
		ID: id(say), Word: "言う", Hiragana: ptr("いう"), Spanish: "decir", Group: "jlpt_n2",
		Tags: []string{"common", "written"}, Notes: ptr("El verbo neutro."),
		Sentence: &sentenceJSON{Sentence: "何も言わなかった。", Translation: "No dijo nada."},
		// Hints have no other Word, and aren't evidence.
		WordLinks: []unratedLinkJSON{
			{Kind: "synonym", Note: ptr("humilde"), NuanceTags: []string{"formal", "humble"},
				Word: ratedRowJSON{ID: id(formalOne), Word: "申す", Spanish: "decir (humilde)", Register: &registerJSON{Medium: 0, Formality: 2}}},
			{Kind: "synonym", Note: nil, NuanceTags: []string{"casual", "spoken"},
				Word: ratedRowJSON{ID: id(unratedOne), Word: "喋る", Spanish: "charlar"}},
		},
	}
	if len(got.Words) != 1 || !reflect.DeepEqual(got.Words[0], want) {
		t.Errorf("listed = %+v,\nwant %+v", got.Words, want)
	}
}

func TestAConnectorRatesManyWordsAtOnce(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	extremely := word("甚だ", "はなはだ", "sumamente", "jlpt_n2")
	extremely["tags"] = bson.A{"common", "written", "literary"}
	chat := word("喋る", "しゃべる", "charlar", "jlpt_n2")
	chat["tags"] = bson.A{"spoken", "casual"}
	// Stored by benkyo with no Word Tags at all.
	weather := word("天気", "てんき", "tiempo", "jlpt_n2")
	delete(weather, "tags")
	later := word("一層", "いっそう", "aún más", "jlpt_n2")
	n.store("words", extremely, chat, weather, later)
	session := phone.connect()

	got := callTool[ratedJSON](t, session, "japanese_rate_words", map[string]any{"ratings": []map[string]any{
		{"id": id(extremely), "medium": 2, "formality": 2},
		{"id": id(chat), "medium": -2, "formality": -1},
		{"id": id(weather), "medium": 0, "formality": 0},
	}})

	if got != (ratedJSON{Rated: 3, Remaining: 1}) {
		t.Errorf("answered %+v, want 3 rated, 1 remaining", got)
	}
	for w, want := range map[string]struct {
		register registerJSON
		tags     []string
	}{
		id(extremely): {registerJSON{2, 2}, []string{"common", "literary"}},
		id(chat):      {registerJSON{-2, -1}, []string{}},
		id(weather):   {registerJSON{0, 0}, []string{}},
	} {
		page := get[wordJSON](phone, "/api/japanese/words/"+w)
		if page.Register == nil || *page.Register != want.register || !equalStrings(page.Tags, want.tags) {
			t.Errorf("%s: register %+v, tags %v; want %+v, %v", page.Word, page.Register, page.Tags, want.register, want.tags)
		}
	}
	if left := callTool[unratedJSON](t, session, "japanese_list_unrated_words", map[string]any{}); !reflect.DeepEqual(spellingsOfUnrated(left), []string{"一層"}) {
		t.Errorf("still Unrated: %v, want [一層]", spellingsOfUnrated(left))
	}
}

func TestABatchWithOneBadRatingRatesNone(t *testing.T) {
	n, phone := signedInBrowser(t)
	n.store("groups", group("jlpt_n2", "JLPT N2", n2Picture))
	extremely, chat := word("甚だ", "はなはだ", "sumamente", "jlpt_n2"), word("喋る", "しゃべる", "charlar", "jlpt_n2")
	n.store("words", extremely, chat)
	session := phone.connect()
	good := map[string]any{"id": id(extremely), "medium": 2, "formality": 2}
	tooMany := []map[string]any{}
	for range 51 {
		tooMany = append(tooMany, good)
	}

	for name, ratings := range map[string]any{
		"an out-of-range rating": []map[string]any{good, {"id": id(chat), "medium": -3, "formality": 0}},
		"a missing formality":    []map[string]any{good, {"id": id(chat), "medium": -1}},
		"an id not stored":       []map[string]any{good, {"id": bson.NewObjectID().Hex(), "medium": 0, "formality": 0}},
		"an id that isn't one":   []map[string]any{good, {"id": "nope", "medium": 0, "formality": 0}},
		"a Word rated twice":     []map[string]any{good, good},
		"no ratings":             []map[string]any{},
		"more than 50":           tooMany,
	} {
		t.Run(name, func(t *testing.T) {
			toolFails(t, session, "japanese_rate_words", map[string]any{"ratings": ratings})
		})
	}
	if left := callTool[unratedJSON](t, session, "japanese_list_unrated_words", map[string]any{}); left.Remaining != 2 {
		t.Errorf("Unrated after only refused batches: %d, want 2", left.Remaining)
	}
}

func TestARefusedBatchSaysWhichIdsArentStored(t *testing.T) {
	n, phone := signedInBrowser(t)
	extremely := word("甚だ", "はなはだ", "sumamente", "jlpt_n2")
	n.store("words", extremely)
	session := phone.connect()
	unknown := bson.NewObjectID().Hex()

	said := toolError(t, session, "japanese_rate_words", map[string]any{"ratings": []map[string]any{
		{"id": id(extremely), "medium": 2, "formality": 2},
		{"id": unknown, "medium": 0, "formality": 0},
	}})

	if !strings.Contains(said, unknown) || strings.Contains(said, id(extremely)) {
		t.Errorf("refused with %q; want it to name %s alone", said, unknown)
	}
	// An id in capitals is the same Word.
	toolFails(t, session, "japanese_rate_words", map[string]any{"ratings": []map[string]any{
		{"id": id(extremely), "medium": 2, "formality": 2},
		{"id": strings.ToUpper(id(extremely)), "medium": 0, "formality": 0},
	}})
	rated := callTool[ratedJSON](t, session, "japanese_rate_words", map[string]any{"ratings": []map[string]any{
		{"id": strings.ToUpper(id(extremely)), "medium": 1, "formality": 1},
	}})
	if rated != (ratedJSON{Rated: 1, Remaining: 0}) {
		t.Errorf("rating by an id in capitals answered %+v, want 1 rated, 0 remaining", rated)
	}
}
