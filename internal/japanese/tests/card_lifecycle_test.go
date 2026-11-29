package tests

import (
	"context"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// count is how many documents the japanese database's collection holds that
// match filter.
func (n *nando) count(collection string, filter bson.M) int {
	n.t.Helper()
	c, err := n.japanese.Collection(collection).CountDocuments(context.Background(), filter)
	if err != nil {
		n.t.Fatalf("count %s: %v", collection, err)
	}
	return int(c)
}

// cardsOf is the Word's Cards, by Deck, as japanese_get_word answers them.
func cardsOf(t *testing.T, d *browser, wordID string) map[string]wordCardJSON {
	t.Helper()
	found := callTool[struct {
		Words []wordJSON `json:"words"`
	}](t, d.connect(), "japanese_get_word", map[string]any{"id": wordID})
	if len(found.Words) != 1 {
		t.Fatalf("japanese_get_word %s: %d Words, want 1", wordID, len(found.Words))
	}
	cards := map[string]wordCardJSON{}
	for _, c := range found.Words[0].Cards {
		cards[c.Deck] = c
	}
	if len(cards) != len(found.Words[0].Cards) {
		t.Fatalf("cards = %+v, want one per Deck", found.Words[0].Cards)
	}
	return cards
}

func TestEditingAWordKeepsItsCardsSchedules(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	grade(phone, next(phone, "recognition").Card, "easy")
	before := cardsOf(t, phone, id(w))

	callTool[wordJSON](t, phone.connect(), "japanese_update_word", map[string]any{"id": id(w), "spanish": "aún más, mucho más"})

	cards := cardsOf(t, phone, id(w))
	if c := cards["recognition"]; c.State != "review" || c.Reviews != 1 || c.Due == nil {
		t.Errorf("recognition after an edit = %+v, want its review state and 1 Review kept", c)
	}
	for _, deck := range []string{"recognition", "production"} {
		if !sameCard(cards[deck], before[deck]) {
			t.Errorf("%s after an edit = %+v, want as before: %+v", deck, cards[deck], before[deck])
		}
	}
}

func TestAWordLeavingTheJLPTSetPausesItsCardsUntilItComesBack(t *testing.T) {
	n, phone := reviewing(t)
	n.store("groups", group("jlpt_n3", "JLPT N3", ""), group("anime", "Anime", ""))
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	card := next(phone, "recognition").Card
	grade(phone, card, "good")
	session := phone.connect()

	callTool[wordJSON](t, session, "japanese_change_group", map[string]any{"id": id(w), "group": "anime"})

	if deck := next(phone, "recognition"); deck.Card != nil || deck.Due != 0 {
		t.Errorf("paused: deck = %+v, want no Card and nothing due", deck)
	}
	phone.must("POST", "/api/japanese/cards/"+card.ID+"/reviews", map[string]string{"grade": "good"}, 404)
	if c := cardsOf(t, phone, id(w))["recognition"]; !c.Paused || c.State != "learning" || c.Reviews != 1 {
		t.Errorf("paused card = %+v, want paused, still learning, its Review kept", c)
	}

	callTool[wordJSON](t, session, "japanese_change_group", map[string]any{"id": id(w), "group": "jlpt_n3"})

	deck := next(phone, "recognition")
	if deck.Card == nil || deck.Card.ID != card.ID || deck.Card.State != "learning" {
		t.Errorf("back in the set: card = %+v, want the same Card, still learning", deck.Card)
	}
	if c := cardsOf(t, phone, id(w))["recognition"]; c.Paused {
		t.Errorf("back in the set: card = %+v, want not paused", c)
	}
}

func TestRemovingTheJLPTN1TagPausesTheCardsOfAWordInAnotherGroup(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("囁く", "ささやく", "susurrar", "literature")
	w["tags"] = bson.A{"jlpt_n1"}
	n.store("words", w)
	grade(phone, next(phone, "recognition").Card, "easy")
	session := phone.connect()

	callTool[wordJSON](t, session, "japanese_update_word", map[string]any{"id": id(w), "tags": []string{}})
	if c := cardsOf(t, phone, id(w))["recognition"]; !c.Paused {
		t.Errorf("without jlpt_n1: card = %+v, want paused", c)
	}

	callTool[wordJSON](t, session, "japanese_update_word", map[string]any{"id": id(w), "tags": []string{"jlpt_n1"}})
	if c := cardsOf(t, phone, id(w))["recognition"]; c.Paused || c.State != "review" {
		t.Errorf("with jlpt_n1 again: card = %+v, want resumed in review", c)
	}
}

func TestDeletingAWordDeletesItsCardsAndReviews(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	other := oldWord("足跡", "あしあと", "huella", "jlpt_n2")
	n.store("words", w, other)
	deck := next(phone, "recognition")
	for deck.Card != nil {
		deck = grade(phone, deck.Card, "easy")
	}

	callTool[map[string]any](t, phone.connect(), "japanese_delete_word", map[string]any{"id": id(w)})

	if got := n.count("cards", bson.M{"wordId": id(w)}); got != 0 {
		t.Errorf("cards of the deleted Word = %d, want 0", got)
	}
	if got := n.count("cards", bson.M{"wordId": id(other)}); got != 2 {
		t.Errorf("cards of the other Word = %d, want its 2", got)
	}
	if got := n.count("reviews", bson.M{}); got != 1 {
		t.Errorf("reviews = %d, want only the other Word's 1", got)
	}
}

func TestAMergeKeepsTheKeptWordsCardsAndDeletesTheRemovedOnes(t *testing.T) {
	n, phone := reviewing(t)
	keep := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	remove := oldWord("いっそう", "", "aún más", "jlpt_n3")
	n.store("words", keep, remove)
	deck := next(phone, "recognition")
	for deck.Card != nil {
		deck = grade(phone, deck.Card, "easy")
	}
	keptBefore := cardsOf(t, phone, id(keep))
	session := phone.connect()

	callTool[wordJSON](t, session, "japanese_merge_words", map[string]any{"keep": id(keep), "remove": id(remove)})

	if got := n.count("cards", bson.M{"wordId": id(remove)}); got != 0 {
		t.Errorf("cards of the removed Word = %d, want 0", got)
	}
	if got := n.count("reviews", bson.M{}); got != 1 {
		t.Errorf("reviews = %d, want only the kept Word's 1", got)
	}
	if kept := cardsOf(t, phone, id(keep)); !sameCard(kept["recognition"], keptBefore["recognition"]) {
		t.Errorf("kept Word's recognition card = %+v, want as before: %+v", kept["recognition"], keptBefore["recognition"])
	}

	// Merging again is refused, and leaves the kept Word's Cards and Reviews as they are.
	toolFails(t, session, "japanese_merge_words", map[string]any{"keep": id(keep), "remove": id(remove)})
	if got := n.count("reviews", bson.M{}); got != 1 {
		t.Errorf("reviews after merging again = %d, want the kept Word's 1", got)
	}
	if kept := cardsOf(t, phone, id(keep)); !sameCard(kept["recognition"], keptBefore["recognition"]) {
		t.Errorf("kept Word's recognition card after merging again = %+v, want as before: %+v", kept["recognition"], keptBefore["recognition"])
	}
}

func TestTheWordPageAnswersItsCards(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	never := oldWord("回復", "かいふく", "recuperación", "gaming")
	n.store("words", w, never)
	grade(phone, next(phone, "recognition").Card, "again")

	page := get[wordJSON](phone, "/api/japanese/words/"+id(w))

	cards := map[string]wordCardJSON{}
	for _, c := range page.Cards {
		cards[c.Deck] = c
	}
	if c := cards["recognition"]; c.State != "learning" || c.Due == nil || c.Reviews != 1 || c.Lapses != 0 || c.Leech || c.Paused {
		t.Errorf("recognition = %+v, want learning, due, 1 Review, not a Leech, not paused", c)
	}
	if c := cards["production"]; c.State != "new" || c.Due != nil || c.Reviews != 0 {
		t.Errorf("production = %+v, want new with no due date", c)
	}
	if got := get[wordJSON](phone, "/api/japanese/words/"+id(never)).Cards; got == nil || len(got) != 0 {
		t.Errorf("a Word never in the set: cards = %#v, want []", got)
	}
}

// sameCard reports whether a and b stand the same, comparing due times as times.
func sameCard(a, b wordCardJSON) bool {
	sameDue := (a.Due == nil) == (b.Due == nil) && (a.Due == nil || a.Due.Equal(*b.Due))
	a.Due, b.Due = nil, nil
	return sameDue && a == b
}
