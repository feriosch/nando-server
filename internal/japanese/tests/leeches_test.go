package tests

import (
	"net/http"
	"testing"
	"time"
)

// learnedCard is the Owner's only Recognition Card, learned with Easy, and
// when it is next due.
func learnedCard(t *testing.T, n *nando, phone *browser) (*cardJSON, time.Time) {
	t.Helper()
	return learnedCardIn(t, phone, "recognition")
}

// learnedCardIn is the Owner's only Card in deck, learned with Easy, and when
// it is next due.
func learnedCardIn(t *testing.T, phone *browser, deck string) (*cardJSON, time.Time) {
	t.Helper()
	card := next(phone, deck).Card
	due := card.Grades["easy"].Due
	grade(phone, card, "easy")
	return card, due
}

// forget makes the Owner forget the only Recognition Card, due at due, times
// times: Again when it's due, then Good after its relearning step. It returns
// when the Card is next due, and the Deck as the last Again answered it.
func forget(t *testing.T, n *nando, phone *browser, due time.Time, times int) (time.Time, deckJSON) {
	t.Helper()
	return forgetIn(t, n, phone, "recognition", due, times)
}

// forgetIn is forget for the Owner's only Card in deck.
func forgetIn(t *testing.T, n *nando, phone *browser, deck string, due time.Time, times int) (time.Time, deckJSON) {
	t.Helper()
	var afterAgain deckJSON
	for range times {
		n.clock.Set(due)
		card := next(phone, deck).Card
		if card == nil || card.State != "review" {
			t.Fatalf("at its due time: card = %+v, want it in review", card)
		}
		afterAgain = grade(phone, card, "again")
		relearning := afterAgain.Card
		if relearning == nil || relearning.State != "relearning" {
			t.Fatalf("after Again: card = %+v, want it relearning", relearning)
		}
		due = relearning.Grades["good"].Due
		n.clock.Set(relearning.Grades["again"].Due)
		grade(phone, next(phone, deck).Card, "good")
	}
	return due, afterAgain
}

// askToImprove asks Claude to improve the Word for its Leech in deck, and
// answers the Word Request with the status the server answered.
func askToImprove(d *browser, wordID, deck string, status int) wordRequestJSON {
	d.nando.t.Helper()
	return askFor(d, map[string]any{"kind": "improve", "wordId": wordID, "leech": deck}, status)
}

func TestTheEighthLapseMakesACardALeech(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)

	due, deck := forget(t, n, phone, due, 7)
	if deck.Card.Leech != nil {
		t.Errorf("after 7 lapses: leech = %+v, want none", deck.Card.Leech)
	}
	if c := cardsOf(t, phone, id(w))["recognition"]; c.Leech || c.Lapses != 7 {
		t.Errorf("after 7 lapses: card = %+v, want 7 lapses and no Leech", c)
	}

	_, deck = forget(t, n, phone, due, 1)

	if deck.Card.Leech == nil || deck.Card.Leech.WordRequest != nil {
		t.Errorf("after 8 lapses: leech = %+v, want a Leech with nothing asked yet", deck.Card.Leech)
	}
	if c := cardsOf(t, phone, id(w))["recognition"]; !c.Leech || c.Lapses != 8 {
		t.Errorf("after 8 lapses: card = %+v, want a Leech with 8 lapses", c)
	}
}

func TestUndoingTheLapseThatMadeALeechUnflagsIt(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	due, _ = forget(t, n, phone, due, 7)
	n.clock.Set(due)
	if deck := grade(phone, next(phone, "recognition").Card, "again"); deck.Card.Leech == nil {
		t.Fatalf("the 8th Again: leech = nil, want a Leech")
	}

	deck := undo(phone, "recognition", http.StatusOK)

	if deck.Card == nil || deck.Card.State != "review" || deck.Card.Leech != nil {
		t.Errorf("after Undo: card = %+v, want it back in review and no Leech", deck.Card)
	}
}

func TestAskingClaudeToImproveALeechLinksTheWordRequest(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	due, _ = forget(t, n, phone, due, 8)

	asked := askToImprove(phone, id(w), "recognition", http.StatusCreated)
	if !equalStrings(asked.Leeches, []string{"recognition"}) || asked.Kind != "improve" {
		t.Errorf("word request = %+v, want an improve naming the recognition Leech", asked)
	}
	n.clock.Set(due)
	card := next(phone, "recognition").Card
	if card.Leech == nil || card.Leech.WordRequest == nil || *card.Leech.WordRequest != asked.ID {
		t.Errorf("leech = %+v, want it to name Word Request %s", card.Leech, asked.ID)
	}
	if again := askToImprove(phone, id(w), "recognition", http.StatusOK); again.ID != asked.ID {
		t.Errorf("asking again = %s, want the open %s", again.ID, asked.ID)
	}

	phone.must(http.MethodPost, "/api/japanese/word-requests", map[string]any{"kind": "improve", "wordId": id(w), "leech": "kanji"}, http.StatusBadRequest)
	// The Production Card was never forgotten.
	phone.must(http.MethodPost, "/api/japanese/word-requests", map[string]any{"kind": "improve", "wordId": id(w), "leech": "production"}, http.StatusBadRequest)
}

func TestAnOpenImproveTakesOnALeechAskedLater(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	forget(t, n, phone, due, 8)
	first := askFor(phone, map[string]any{"kind": "improve", "wordId": id(w)}, http.StatusCreated)

	asked := askToImprove(phone, id(w), "recognition", http.StatusOK)

	if asked.ID != first.ID || !equalStrings(asked.Leeches, []string{"recognition"}) {
		t.Errorf("word request = %+v, want the open %s now naming the Leech", asked, first.ID)
	}
}

func TestAWordRequestDoneClearsTheLeechAndTheNextComesFourLapsesLater(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	due, _ = forget(t, n, phone, due, 8)
	asked := askToImprove(phone, id(w), "recognition", http.StatusCreated)
	session := phone.connect()

	claimed := callTool[claimedJSON](t, session, "japanese_list_word_requests", map[string]any{})
	if len(claimed.WordRequests) != 1 || !equalStrings(claimed.WordRequests[0].Leeches, []string{"recognition"}) {
		t.Fatalf("claimed = %+v, want the Word Request naming the recognition Leech", claimed.WordRequests)
	}
	callTool[wordRequestJSON](t, session, "japanese_resolve_word_request", map[string]any{
		"id": asked.ID, "outcome": "done", "summary": "Added a note on the reading.", "wordId": id(w),
	})

	if c := cardsOf(t, phone, id(w))["recognition"]; c.Leech || c.Lapses != 8 {
		t.Errorf("after done: card = %+v, want 8 lapses kept and no Leech", c)
	}
	due, deck := forget(t, n, phone, due, 3)
	if deck.Card.Leech != nil {
		t.Errorf("after 11 lapses: leech = %+v, want none", deck.Card.Leech)
	}
	_, deck = forget(t, n, phone, due, 1)
	if deck.Card.Leech == nil {
		t.Errorf("after 12 lapses: leech = nil, want a Leech again")
	}
}

func TestUndoingAGradeDoesNotBringBackALeechClearedSince(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	due, _ = forget(t, n, phone, due, 8)
	asked := askToImprove(phone, id(w), "recognition", http.StatusCreated)
	n.clock.Set(due)
	grade(phone, next(phone, "recognition").Card, "good")
	session := phone.connect()
	callTool[claimedJSON](t, session, "japanese_list_word_requests", map[string]any{})
	callTool[wordRequestJSON](t, session, "japanese_resolve_word_request", map[string]any{
		"id": asked.ID, "outcome": "done", "summary": "Added a note on the reading.", "wordId": id(w),
	})

	deck := undo(phone, "recognition", http.StatusOK)

	if deck.Card == nil || deck.Card.Leech != nil {
		t.Errorf("after Undo: card = %+v, want no Leech", deck.Card)
	}
	if c := cardsOf(t, phone, id(w))["recognition"]; c.Leech {
		t.Errorf("after Undo: card = %+v, want no Leech", c)
	}
}

func TestALeechIsOnlyForAnImprove(t *testing.T) {
	_, phone := reviewing(t)

	phone.must(http.MethodPost, "/api/japanese/word-requests",
		map[string]any{"kind": "add", "text": "食べた", "group": "gaming", "leech": "recognition"}, http.StatusBadRequest)
}

func TestAWordRequestThatFailsLeavesTheLeech(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	forget(t, n, phone, due, 8)
	asked := askToImprove(phone, id(w), "recognition", http.StatusCreated)
	session := phone.connect()
	callTool[claimedJSON](t, session, "japanese_list_word_requests", map[string]any{})

	callTool[wordRequestJSON](t, session, "japanese_resolve_word_request", map[string]any{"id": asked.ID, "outcome": "failed", "summary": "Couldn't."})
	phone.must(http.MethodPost, "/api/japanese/word-requests/"+asked.ID+"/dismiss", nil, http.StatusOK)

	if c := cardsOf(t, phone, id(w))["recognition"]; !c.Leech {
		t.Errorf("after a failed Word Request: card = %+v, want still a Leech", c)
	}
	// Asked again, from scratch.
	if again := askToImprove(phone, id(w), "recognition", http.StatusCreated); again.ID == asked.ID {
		t.Errorf("asking again made no new Word Request")
	}
}

func TestOneImproveCoversBothLeechesOfAWord(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, recognitionDue := learnedCardIn(t, phone, "recognition")
	_, productionDue := learnedCardIn(t, phone, "production")
	recognitionDue, _ = forgetIn(t, n, phone, "recognition", recognitionDue, 8)
	if productionDue.Before(n.clock.Now()) {
		productionDue = n.clock.Now()
	}
	forgetIn(t, n, phone, "production", productionDue, 8)

	first := askToImprove(phone, id(w), "recognition", http.StatusCreated)
	both := askToImprove(phone, id(w), "production", http.StatusOK)

	if both.ID != first.ID || !equalStrings(both.Leeches, []string{"recognition", "production"}) {
		t.Errorf("word request = %+v, want the one Word Request naming both Leeches", both)
	}
	session := phone.connect()
	callTool[claimedJSON](t, session, "japanese_list_word_requests", map[string]any{})
	callTool[wordRequestJSON](t, session, "japanese_resolve_word_request", map[string]any{
		"id": first.ID, "outcome": "done", "summary": "Clarified both directions.", "wordId": id(w),
	})
	for deck, c := range cardsOf(t, phone, id(w)) {
		if c.Leech {
			t.Errorf("%s after done: card = %+v, want no Leech", deck, c)
		}
	}
}

func TestALeechAddedAfterClaudeTookTheWordRequestStaysFlagged(t *testing.T) {
	n, phone := reviewing(t)
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", w)
	_, due := learnedCard(t, n, phone)
	forget(t, n, phone, due, 8)
	plain := askFor(phone, map[string]any{"kind": "improve", "wordId": id(w)}, http.StatusCreated)
	session := phone.connect()
	callTool[claimedJSON](t, session, "japanese_list_word_requests", map[string]any{})

	// Claude already has it, without the Leech.
	if late := askToImprove(phone, id(w), "recognition", http.StatusOK); !equalStrings(late.Leeches, []string{"recognition"}) {
		t.Errorf("late ask = %+v, want it to name the Leech", late)
	}
	callTool[wordRequestJSON](t, session, "japanese_resolve_word_request", map[string]any{
		"id": plain.ID, "outcome": "done", "summary": "Added an example sentence.", "wordId": id(w),
	})

	if c := cardsOf(t, phone, id(w))["recognition"]; !c.Leech {
		t.Errorf("after done: card = %+v, want still a Leech: Claude never saw it", c)
	}
	askToImprove(phone, id(w), "recognition", http.StatusCreated)
}
