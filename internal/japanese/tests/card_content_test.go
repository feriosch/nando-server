package tests

import (
	"fmt"
	"net/http"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// The rules for what a Card shows, which the Cards took from the JLPT deck
// file the Owner's Anki once imported (ADR 0018).

// ichisouAs is 一層 as benkyo stored it, under a new ObjectId, in JLPT N2,
// with its reading numbered i so that many can be stored at once.
func ichisouAs(i int) bson.M {
	w := word("一層", fmt.Sprintf("いっそう%d", i), "aún más, mucho más (formal)", "jlpt_n2")
	w["type"] = bson.D{{Key: "adv", Value: 1}}
	w["tags"] = bson.A{"common"}
	w["notes"] = "Más formal que もっと."
	return w
}

// allCards reviews every Card of the Deck and answers each, by its Word's id,
// as it was shown. Production Cards come once Recognition is reviewed, so it
// reviews Recognition first.
func allCards(d *browser, deck string) map[string]*cardJSON {
	d.nando.t.Helper()
	saveSettings(d, 50, 50, 0.9, http.StatusNoContent)
	if deck == "production" {
		allCards(d, "recognition")
	}
	cards := map[string]*cardJSON{}
	for next := next(d, deck); next.Card != nil; next = grade(d, next.Card, "easy") {
		cards[next.Card.WordID] = next.Card
	}
	return cards
}

func TestACardsTypeListsThePartsOfSpeechInTheOrderTheyAreStored(t *testing.T) {
	n, phone := reviewing(t)
	cases := map[string]bson.D{
		"名、する": {{Key: "noun", Value: 1}, {Key: "suru", Value: 1}},
		"する、名": {{Key: "suru", Value: 1}, {Key: "noun", Value: 1}},
		"副と":   {{Key: "adv", Value: 4}},
		"な形的":  {{Key: "na_adj", Value: 5}},
		"動":    {{Key: "noun", Value: 0}, {Key: "unknown", Value: 1}, {Key: "verb", Value: 1}},
		"名形、回": {{Key: "adj_noun", Value: int64(1)}, {Key: "counter", Value: 1.0}},
		// benkyo compared with Python's ==: true is 1, and 1.5 is no form at all.
		"名": {{Key: "noun", Value: true}, {Key: "verb", Value: 1.5}, {Key: "adv", Value: false}},
		"":  {},
	}
	ids := map[string]string{}
	for want, partsOfSpeech := range cases {
		w := ichisouAs(len(ids))
		w["type"] = partsOfSpeech
		n.store("words", w)
		ids[want] = id(w)
	}
	untyped := ichisouAs(len(ids))
	delete(untyped, "type")
	n.store("words", untyped)

	cards := allCards(phone, "recognition")

	for want, wordID := range ids {
		if got := cards[wordID].Back.Type; str(got) != want && !(want == "" && got == nil) {
			t.Errorf("type = %q, want %q", str(got), want)
		}
	}
	if got := cards[id(untyped)].Back.Type; got != nil {
		t.Errorf("type of a Word with none = %q, want null", *got)
	}
}

func TestACardsFlagsAndUsageSplitItsWordTags(t *testing.T) {
	n, phone := reviewing(t)
	flagged := ichisouAs(0)
	flagged["tags"] = bson.A{"intransitive", "common", "jlpt_n1", "expression", "onomatopoeic", "transitive"}
	usage := ichisouAs(1)
	usage["tags"] = bson.A{"common", "jlpt_n1", "usually_kana", "transitive", "joyogai", "elderly_speech", "rare"}
	untagged := ichisouAs(2)
	untagged["tags"] = bson.A{}
	noTags := ichisouAs(3)
	delete(noTags, "tags")
	n.store("words", flagged, usage, untagged, noTags)

	cards := allCards(phone, "recognition")

	// Flags in their own order, whatever the stored one.
	if got := cards[id(flagged)].Back.Flags; !equalStrings(got, []string{"common", "jlpt_n1", "expression", "onomatopoeic", "transitive", "intransitive"}) {
		t.Errorf("flags = %v, want all six in order", got)
	}
	if got := cards[id(usage)].Back.Usage; !equalStrings(got, []string{"joyogai", "elderly_speech", "rare"}) {
		t.Errorf("usage = %v, want the other Word Tags but usually_kana, in stored order", got)
	}
	for _, w := range []bson.M{untagged, noTags} {
		if b := cards[id(w)].Back; len(b.Flags) != 0 || len(b.Usage) != 0 || b.Flags == nil || b.Usage == nil {
			t.Errorf("without Word Tags: flags %v, usage %v; want [] and []", b.Flags, b.Usage)
		}
	}
}

func TestACardsNotesLeaveOutLegacyWordLinkText(t *testing.T) {
	n, phone := reviewing(t)
	cases := map[string]string{
		"rel: なおさら; Más formal que もっと": "Más formal que もっと",
		"Uso escrito; sinonimo: 更に":     "Uso escrito",
		"ANTONIMO: 少し":                  "",
		"rel: もっと":                      "",
		"sinonimo: a rel: b; c":         "",
		"Más formal que もっと.":           "Más formal que もっと.",
		"línea 1\nlínea 2":              "línea 1\nlínea 2",
		"":                              "",
	}
	ids := map[string]string{}
	for notes := range cases {
		w := ichisouAs(len(ids))
		w["notes"] = notes
		n.store("words", w)
		ids[notes] = id(w)
	}
	withoutNotes := ichisouAs(len(ids))
	delete(withoutNotes, "notes")
	n.store("words", withoutNotes)

	cards := allCards(phone, "recognition")

	for stored, want := range cases {
		if got := cards[ids[stored]].Back.Notes; str(got) != want && !(want == "" && got == nil) {
			t.Errorf("notes for %q = %q, want %q", stored, str(got), want)
		}
	}
	if got := cards[id(withoutNotes)].Back.Notes; got != nil {
		t.Errorf("notes of a Word without any = %q, want null", *got)
	}
}

func TestAUsuallyKanaWordWithoutAReadingIsShownAsSpelled(t *testing.T) {
	n, phone := reviewing(t)
	catalogue := word("カタログ", "", "catálogo", "jlpt_n2")
	catalogue["tags"] = bson.A{"usually_kana"}
	n.store("words", catalogue)

	back := allCards(phone, "recognition")[id(catalogue)].Back

	if str(back.Word) != "カタログ" || back.Reading != nil {
		t.Errorf("word, reading = %q, %q; want カタログ and none", str(back.Word), str(back.Reading))
	}
}

func TestTheFirstSentenceAndTheFirstTranslationAreTakenApart(t *testing.T) {
	n, phone := reviewing(t)
	w := ichisouAs(0)
	// benkyo took the first stored sentence and, separately, the first stored translation.
	w["sentences"] = bson.A{
		bson.M{"translation": "Solo la traducción."},
		bson.M{"sentence": "雨が一層強くなった。", "translation": "La lluvia se hizo aún más fuerte."},
	}
	n.store("words", w)

	back := allCards(phone, "recognition")[id(w)].Back

	if str(back.Sentence) != "雨が一層強くなった。" || str(back.Translation) != "Solo la traducción." {
		t.Errorf("sentence, translation = %q, %q; want 雨が一層強くなった。 and Solo la traducción.", str(back.Sentence), str(back.Translation))
	}
}

func TestACardsRelatedEntriesKeepTheirOrderLevelsAndSpellings(t *testing.T) {
	n, phone := reviewing(t)
	n1Group := word("甚だ", "はなはだ", "sumamente", "jlpt_n1")
	n1Tag := word("囁く", "ささやく", "susurrar", "literature")
	n1Tag["tags"] = bson.A{"jlpt_n1"}
	n3 := word("更に", "さらに", "además", "jlpt_n3")
	kanaOnly := word("", "もっと", "más", "basic")
	nameless := bson.M{"_id": bson.NewObjectID(), "spanish": "?", "group": "basic"}
	w := ichisouAs(0)
	w["related"] = bson.A{
		bson.M{"wordId": n1Group["_id"], "type": "related"},
		bson.M{"word": "層", "type": "related"},
		bson.M{"wordId": n1Tag["_id"], "type": "synonym"},
		bson.M{"wordId": bson.NewObjectID(), "type": "related"}, // no longer stored: left out
		bson.M{"wordId": n3["_id"]},                             // no kind: related
		bson.M{"wordId": kanaOnly["_id"], "type": ""},           // an empty kind is kept
		bson.M{"wordId": nameless["_id"], "type": "antonym"},
	}
	n.store("words", w, n1Group, n1Tag, n3, kanaOnly, nameless)

	back := allCards(phone, "recognition")[id(w)].Back

	want := []relatedJSON{
		{Kind: "related", Word: "甚だ", Level: ptr("N1"), NuanceTags: []string{}},
		{Kind: "related", Word: "層", NuanceTags: []string{}},
		{Kind: "synonym", Word: "囁く", Level: ptr("N1"), NuanceTags: []string{}},
		{Kind: "related", Word: "更に", Level: ptr("N3"), NuanceTags: []string{}},
		{Kind: "", Word: "もっと", NuanceTags: []string{}},
		{Kind: "antonym", Word: "?", NuanceTags: []string{}},
	}
	if got := back.Related; !equalRelated(got, want) {
		t.Errorf("related = %s,\nwant %s", related(got), related(want))
	}
}

func TestAHintIsMaskedOnTheProductionFrontButHasNoLevel(t *testing.T) {
	n, phone := reviewing(t)
	weather := word("天気", "てんき", "tiempo", "jlpt_n3")
	weather["related"] = bson.A{bson.M{"word": "天候", "type": "synonym", "note": "formal"}}
	n.store("words", weather)

	card := allCards(phone, "production")[id(weather)]

	if got, want := card.Front.Related, []relatedJSON{{Kind: "synonym", Word: "■候", NuanceTags: []string{}}}; !equalRelated(got, want) {
		t.Errorf("front related = %s, want %s", related(got), related(want))
	}
	if got, want := card.Back.Related, []relatedJSON{{Kind: "synonym", Word: "天候", NuanceTags: []string{}, Note: ptr("formal")}}; !equalRelated(got, want) {
		t.Errorf("back related = %s, want %s", related(got), related(want))
	}
}

func TestAUsuallyKanaWordsProductionFrontMasksNothing(t *testing.T) {
	n, phone := reviewing(t)
	hardly := word("殆ど", "ほとんど", "casi", "jlpt_n2")
	hardly["tags"] = bson.A{"usually_kana"}
	almost := word("殆", "ほとほと", "totalmente", "jlpt_n1")
	hardly["related"] = bson.A{bson.M{"wordId": almost["_id"], "type": "related"}}
	n.store("words", hardly, almost)

	front := allCards(phone, "production")[id(hardly)].Front

	// The Word is shown in kana, so the other Word's Kanji give nothing away.
	if got, want := front.Related, []relatedJSON{{Kind: "related", Word: "殆", Level: ptr("N1"), NuanceTags: []string{}}}; !equalRelated(got, want) {
		t.Errorf("front related = %s, want %s", related(got), related(want))
	}
}

func TestACardsAnswerShowsTheWordsJLPTLevel(t *testing.T) {
	n, phone := reviewing(t)
	n3 := word("天気", "てんき", "tiempo", "jlpt_n3")
	n2 := word("一層", "いっそう", "aún más", "jlpt_n2")
	n1 := word("甚だ", "はなはだ", "sumamente", "jlpt_n1")
	// An N1 Word found while doing something else stays in the Group it was
	// found in, with the jlpt_n1 Word Tag.
	n1Tag := word("囁く", "ささやく", "susurrar", "literature")
	n1Tag["tags"] = bson.A{"jlpt_n1"}
	n.store("words", n3, n2, n1, n1Tag)
	want := map[string]string{id(n3): "N3", id(n2): "N2", id(n1): "N1", id(n1Tag): "N1"}

	recognition := allCards(phone, "recognition")
	production := allCards(phone, "production")

	for wordID, level := range want {
		for deck, cards := range map[string]map[string]*cardJSON{"recognition": recognition, "production": production} {
			card := cards[wordID]
			if card == nil {
				t.Fatalf("%s: no %s Card for %s", deck, deck, wordID)
			}
			if str(card.Back.Level) != level {
				t.Errorf("%s back of %s: level = %q, want %q", deck, str(card.Back.Word), str(card.Back.Level), level)
			}
			// The front never gives it away.
			if card.Front.Level != nil {
				t.Errorf("%s front of %s: level = %q, want null", deck, str(card.Back.Word), *card.Front.Level)
			}
		}
	}
}

func TestTheJLPTDeckFileIsGone(t *testing.T) {
	_, phone := reviewing(t)

	// The Owner reviews in Nando now: there is no deck file for Anki (ADR 0018).
	phone.must(http.MethodGet, "/api/japanese/anki/jlpt.csv", nil, http.StatusNotFound)
}
