package tests

import (
	"net/http"
	"reflect"
	"testing"
)

func TestAnImproveCanNameTheDirectionOfAnyCard(t *testing.T) {
	_, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	phone.nando.store("words", w)
	card := next(phone, "recognition").Card
	if card.WordRequest != nil {
		t.Fatalf("before asking: wordRequest = %q, want null", *card.WordRequest)
	}

	asked := askFor(phone, map[string]any{"kind": "improve", "wordId": id(w), "deck": "recognition"}, http.StatusCreated)

	if !equalStrings(asked.Decks, []string{"recognition"}) {
		t.Errorf("decks = %v, want [recognition]", asked.Decks)
	}
	if got := next(phone, "recognition").Card; got.WordRequest == nil || *got.WordRequest != asked.ID || got.Leech != nil {
		t.Errorf("card = %+v, want it linked to %s, and still no Leech", got, asked.ID)
	}
	// The other direction isn't the one asked about.
	grade(phone, card, "good")
	if got := next(phone, "production").Card; got == nil || got.WordRequest != nil {
		t.Errorf("production card = %+v, want no Word Request named for it", got)
	}
}

func TestLeechIsStillAcceptedAsTheOlderNameForTheDirection(t *testing.T) {
	_, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	phone.nando.store("words", w)
	next(phone, "recognition")

	asked := askFor(phone, map[string]any{"kind": "improve", "wordId": id(w), "leech": "recognition"}, http.StatusCreated)

	if !equalStrings(asked.Decks, []string{"recognition"}) {
		t.Errorf("decks = %v, want [recognition] for a Card that isn't a Leech", asked.Decks)
	}
}

func TestADirectionIsOnlyForAnImproveAndOnlyADeck(t *testing.T) {
	_, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	phone.nando.store("words", w)

	phone.must(http.MethodPost, "/api/japanese/word-requests", map[string]any{"kind": "improve", "wordId": id(w), "deck": "kanji"}, http.StatusBadRequest)
	phone.must(http.MethodPost, "/api/japanese/word-requests", map[string]any{"kind": "add", "text": "食べた", "group": "gaming", "deck": "recognition"}, http.StatusBadRequest)
	next(phone, "recognition")
	phone.must(http.MethodPost, "/api/japanese/word-requests", map[string]any{"kind": "improve", "wordId": id(w), "deck": "recognition", "leech": "production"}, http.StatusBadRequest)
}

func TestADirectionMustBeOneTheOwnerReviewsTheWordIn(t *testing.T) {
	n, phone := reviewing(t)
	notStudied := oldWord("食べる", "たべる", "comer", "gaming")
	n.store("words", notStudied)
	next(phone, "recognition")

	// A Word not studied for the JLPT has no Cards to find hard.
	phone.must(http.MethodPost, "/api/japanese/word-requests", map[string]any{"kind": "improve", "wordId": id(notStudied), "deck": "recognition"}, http.StatusBadRequest)
	if asked := askFor(phone, map[string]any{"kind": "improve", "wordId": id(notStudied)}, http.StatusCreated); len(asked.Decks) != 0 {
		t.Errorf("decks = %v, want [] for an improve naming no direction", asked.Decks)
	}
}

func TestDoneClearsOnlyTheLeechesAmongTheDirectionsShown(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	forget(t, n, phone, due, 8)
	grade(phone, next(phone, "production").Card, "good")
	askFor(phone, map[string]any{"kind": "improve", "wordId": id(w), "deck": "production"}, http.StatusCreated)
	asked := askFor(phone, map[string]any{"kind": "improve", "wordId": id(w), "deck": "recognition"}, http.StatusOK)
	session := phone.connect()
	before := cardsOf(t, phone, id(w))
	if !before["recognition"].Leech || before["production"].Leech {
		t.Fatalf("before done: %+v, want only Recognition a Leech", before)
	}

	claimed := callTool[claimedJSON](t, session, "japanese_list_word_requests", map[string]any{})
	if len(claimed.WordRequests) != 1 || !equalStrings(claimed.WordRequests[0].Decks, []string{"production", "recognition"}) {
		t.Fatalf("claimed = %+v, want both directions", claimed.WordRequests)
	}
	callTool[wordRequestJSON](t, session, "japanese_resolve_word_request", map[string]any{
		"id": asked.ID, "outcome": "done", "summary": "Clearer in both directions.", "wordId": id(w),
	})

	cards := cardsOf(t, phone, id(w))
	if c := cards["recognition"]; c.Leech {
		t.Errorf("recognition after done: %+v, want its Leech cleared", c)
	}
	if c := cards["production"]; !reflect.DeepEqual(c, before["production"]) {
		t.Errorf("production after done: %+v, want it as it was: %+v", c, before["production"])
	}
}
