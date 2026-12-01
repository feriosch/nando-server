package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// deckJSON is what GET /api/japanese/decks/{deck}/next answers, and grading
// and Undo too.
type deckJSON struct {
	ReviewDay string     `json:"reviewDay"`
	Card      *cardJSON  `json:"card"`
	Due       int        `json:"due"`
	NewLeft   int        `json:"newLeft"`
	Reviewed  int        `json:"reviewed"`
	NextAt    *time.Time `json:"nextAt"`
}

type cardJSON struct {
	ID     string               `json:"id"`
	WordID string               `json:"wordId"`
	Deck   string               `json:"deck"`
	State  string               `json:"state"`
	Grades map[string]gradeJSON `json:"grades"`
	Front  cardSideJSON         `json:"front"`
	Back   cardSideJSON         `json:"back"`
	Leech  *leechJSON           `json:"leech"`
	// WordRequest is the open improve Word Request naming this Card's Deck.
	WordRequest *string `json:"wordRequest"`
}

// leechJSON is a Leech's flag on a Card: the open improve Word Request for
// it, if one was asked for.
type leechJSON struct {
	WordRequest *string `json:"wordRequest"`
}

type gradeJSON struct {
	Due   time.Time `json:"due"`
	Label string    `json:"label"`
}

type cardSideJSON struct {
	Word        *string       `json:"word"`
	Reading     *string       `json:"reading"`
	Definition  *string       `json:"definition"`
	Type        *string       `json:"type"`
	Flags       []string      `json:"flags"`
	Usage       []string      `json:"usage"`
	Sentence    *string       `json:"sentence"`
	Translation *string       `json:"translation"`
	Notes       *string       `json:"notes"`
	Related     []relatedJSON `json:"related"`
	// Level is the Word's JLPT level, on the backs only.
	Level *string `json:"level"`
	// Register is null on the Recognition front and for an Unrated Word.
	Register *registerJSON `json:"register"`
}

type relatedJSON struct {
	Kind       string   `json:"kind"`
	Word       string   `json:"word"`
	Level      *string  `json:"level"`
	NuanceTags []string `json:"nuanceTags"`
	Note       *string  `json:"note"`
}

// tokyo is the Owner Time Zone in these tests.
var tokyo = mustLocation("Asia/Tokyo")

func mustLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// reviewing is Nando with the Owner signed in, the Owner Time Zone set to
// Tokyo and the clock at 20:00 there on 2026-11-29.
func reviewing(t *testing.T) (*nando, *browser) {
	t.Helper()
	n, phone := signedInBrowser(t)
	phone.saveTimeZone("Asia/Tokyo")
	n.clock.Set(time.Date(2026, 11, 29, 20, 0, 0, 0, tokyo))
	return n, phone
}

// next is the Deck's next Card, as GET …/next answers it.
func next(d *browser, deck string) deckJSON {
	d.nando.t.Helper()
	return get[deckJSON](d, "/api/japanese/decks/"+deck+"/next")
}

// grade grades the Card, which must answer 201, and answers its Deck.
func grade(d *browser, card *cardJSON, g string) deckJSON {
	t := d.nando.t
	t.Helper()
	if card == nil {
		t.Fatalf("grade %s: no Card to grade", g)
	}
	rec := d.must(http.MethodPost, "/api/japanese/cards/"+card.ID+"/reviews", map[string]string{"grade": g}, http.StatusCreated)
	var deck deckJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &deck); err != nil {
		t.Fatalf("grade %s: %v in %q", g, err, rec.Body)
	}
	return deck
}

// oldWord is a Word stored long before the clock's time, so it is never one
// of the recent Words that come first.
func oldWord(spelling, hiragana, spanish, group string) bson.M {
	doc := word(spelling, hiragana, spanish, group)
	doc["_id"] = bson.NewObjectIDFromTimestamp(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))
	return doc
}

func str(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

func TestOnlyWordsStudiedForTheJLPTHaveCards(t *testing.T) {
	n, phone := reviewing(t)
	footprint := oldWord("足跡", "あしあと", "huella", "jlpt_n2")
	n.store("words", footprint, oldWord("もっと", "", "más", "basic"), oldWord("回復", "かいふく", "recuperación", "gaming"))

	deck := next(phone, "recognition")

	if deck.Card == nil {
		t.Fatalf("card = nil, want 足跡's")
	}
	if deck.Card.WordID != id(footprint) || deck.Card.Deck != "recognition" || deck.Card.State != "new" {
		t.Errorf("card = %+v, want 足跡's new Recognition Card", deck.Card)
	}
	if got := str(deck.Card.Front.Word); got != "足跡" {
		t.Errorf("front word = %q, want 足跡", got)
	}
	// One new Card: the only Word studied for the JLPT.
	if deck.ReviewDay != "2026-11-29" || deck.Due != 0 || deck.NewLeft != 1 || deck.Reviewed != 0 {
		t.Errorf("deck = %+v, want Review Day 2026-11-29, 0 due, 1 new left, 0 reviewed", deck)
	}
	deck = grade(phone, deck.Card, "easy")
	if deck.Card != nil || deck.NewLeft != 0 || deck.Reviewed != 1 {
		t.Errorf("after Easy: deck = %+v, want no Card, 0 new left, 1 reviewed", deck)
	}
}

// undo undoes the Deck's last grade, which must answer status, and answers
// the Deck when it is 200.
func undo(d *browser, deck string, status int) deckJSON {
	t := d.nando.t
	t.Helper()
	rec := d.must(http.MethodPost, "/api/japanese/decks/"+deck+"/undo", nil, status)
	var body deckJSON
	if status == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("undo: %v in %q", err, rec.Body)
		}
	}
	return body
}

// wordAddedAt is a Word whose id was created at t, as if Claude added it then.
func wordAddedAt(t time.Time, spelling, hiragana, spanish, group string) bson.M {
	doc := word(spelling, hiragana, spanish, group)
	doc["_id"] = bson.NewObjectIDFromTimestamp(t)
	return doc
}

// oldWords are count Words in JLPT N2, all stored long ago.
func oldWords(count int) []any {
	var docs []any
	for i := range count {
		docs = append(docs, oldWord(fmt.Sprintf("語%d", i), fmt.Sprintf("ご%d", i), fmt.Sprintf("palabra %d", i), "jlpt_n2"))
	}
	return docs
}

func TestAWordClaudeAddsLaterGetsCards(t *testing.T) {
	n, phone := reviewing(t)
	if deck := next(phone, "recognition"); deck.Card != nil {
		t.Fatalf("card = %+v, want none before any Word", deck.Card)
	}
	added := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	n.store("words", added)

	deck := next(phone, "recognition")

	if deck.Card == nil || deck.Card.WordID != id(added) {
		t.Errorf("card = %+v, want 一層's", deck.Card)
	}
}

func TestAWordTaggedJLPTN1InAnotherGroupHasCards(t *testing.T) {
	n, phone := reviewing(t)
	whisper := oldWord("囁く", "ささやく", "susurrar", "literature")
	whisper["tags"] = bson.A{"jlpt_n1"}
	n.store("words", whisper)

	if deck := next(phone, "recognition"); deck.Card == nil || deck.Card.WordID != id(whisper) {
		t.Errorf("card = %+v, want 囁く's", deck.Card)
	}
}

func TestAReviewDayStartsAt4InTheOwnerTimeZone(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(12)...)
	n.clock.Set(time.Date(2026, 11, 30, 3, 59, 0, 0, tokyo))

	deck := next(phone, "recognition")
	if deck.ReviewDay != "2026-11-29" {
		t.Errorf("at 03:59 the Review Day = %s, want 2026-11-29", deck.ReviewDay)
	}
	if deck = grade(phone, deck.Card, "easy"); deck.NewLeft != 9 || deck.Reviewed != 1 {
		t.Errorf("after a new Card at 03:59: newLeft %d, reviewed %d; want 9, 1", deck.NewLeft, deck.Reviewed)
	}

	n.clock.Set(time.Date(2026, 11, 30, 4, 0, 0, 0, tokyo))
	deck = next(phone, "recognition")
	if deck.ReviewDay != "2026-11-30" || deck.NewLeft != 10 || deck.Reviewed != 0 {
		t.Errorf("at 04:00: deck = %+v, want Review Day 2026-11-30, 10 new left, 0 reviewed", deck)
	}
}

func TestEachDeckShowsAtMost10NewCardsPerReviewDay(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(12)...)

	deck := next(phone, "recognition")
	for i := range 10 {
		if deck.Card == nil || deck.Card.State != "new" {
			t.Fatalf("new Card %d: card = %+v, want a new one", i+1, deck.Card)
		}
		deck = grade(phone, deck.Card, "easy")
	}

	if deck.Card != nil || deck.NewLeft != 0 {
		t.Errorf("after 10 new Cards: deck = %+v, want no Card and 0 new left", deck)
	}
	if deck := next(phone, "production"); deck.NewLeft != 10 {
		t.Errorf("production newLeft = %d, want its own 10", deck.NewLeft)
	}
}

func TestNewCardsOfWordsAddedInTheLast7DaysComeFirstOldestFirst(t *testing.T) {
	n, phone := reviewing(t)
	now := n.clock.Now()
	yesterday := wordAddedAt(now.Add(-24*time.Hour), "昨日", "きのう", "ayer", "jlpt_n3")
	sixDays := wordAddedAt(now.Add(-6*24*time.Hour), "六日", "むいか", "seis días", "jlpt_n3")
	eightDays := wordAddedAt(now.Add(-8*24*time.Hour), "八日", "ようか", "ocho días", "jlpt_n3")
	n.store("words", append(oldWords(5), yesterday, eightDays, sixDays)...)

	deck := next(phone, "recognition")
	var got []string
	for range 2 {
		got = append(got, deck.Card.WordID)
		deck = grade(phone, deck.Card, "easy")
	}

	if want := []string{id(sixDays), id(yesterday)}; got[0] != want[0] || got[1] != want[1] {
		t.Errorf("first new Cards = %v, want 六日's then 昨日's %v", got, want)
	}
}

func TestTheOtherNewCardsComeInARandomOrderFixedForTheReviewDay(t *testing.T) {
	n, phone := reviewing(t)
	words := oldWords(30)
	n.store("words", words...)

	first := next(phone, "recognition").Card
	if again := next(phone, "recognition").Card; again.ID != first.ID {
		t.Errorf("reloading showed %s, want the same Card %s", again.WordID, first.WordID)
	}
	added := map[string]int{}
	for i, w := range words {
		added[id(w.(bson.M))] = i
	}
	var order []int
	deck := next(phone, "recognition")
	for range 10 {
		order = append(order, added[deck.Card.WordID])
		deck = grade(phone, deck.Card, "easy")
	}
	// A shuffle seldom puts Words added close together next to each other:
	// 6 or more of 9 such pairs happen by chance about once in 6,700 days,
	// but most days when the order follows how the Cards were inserted.
	closePairs := 0
	for i := 1; i < len(order); i++ {
		if d := order[i] - order[i-1]; d >= -2 && d <= 2 {
			closePairs++
		}
	}
	if closePairs >= 6 {
		t.Errorf("new Cards keep Words added together together: %v", order)
	}
}

func TestTheRandomOrderOfNewCardsChangesEachReviewDay(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(20)...)
	first := next(phone, "recognition").Card

	// Ids are random, so any one day may start with the same Card by chance
	// (1 in 20); three days running would be 1 in 8,000.
	var later []string
	for day := 30; day <= 32; day++ {
		n.clock.Set(time.Date(2026, 11, day, 20, 0, 0, 0, tokyo))
		card := next(phone, "recognition").Card
		later = append(later, card.WordID)
		if card.WordID != first.WordID {
			return
		}
	}
	t.Errorf("the next 3 Review Days started with %v, all %s like the first: the order doesn't change", later, first.WordID)
}

func TestAProductionCardIsNewOnlyOnceItsRecognitionCardWasReviewed(t *testing.T) {
	n, phone := reviewing(t)
	footprint := oldWord("足跡", "あしあと", "huella", "jlpt_n2")
	n.store("words", footprint)

	if deck := next(phone, "production"); deck.Card != nil {
		t.Fatalf("production card = %+v, want none before its Recognition Card", deck.Card)
	}
	grade(phone, next(phone, "recognition").Card, "good")

	deck := next(phone, "production")
	if deck.Card == nil || deck.Card.WordID != id(footprint) || deck.Card.Deck != "production" || deck.Card.State != "new" {
		t.Errorf("production card = %+v, want 足跡's new Production Card", deck.Card)
	}
}

func TestGradesFollowFSRSWithAnkisLearningSteps(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(1)...)
	now := n.clock.Now()

	card := next(phone, "recognition").Card

	wantLabels := map[string]string{"again": "1m", "hard": "6m", "good": "10m", "easy": "8d"}
	for g, want := range wantLabels {
		if got := card.Grades[g].Label; got != want {
			t.Errorf("%s label = %q, want %q", g, got, want)
		}
	}
	if due := card.Grades["good"].Due; !due.Equal(now.Add(10 * time.Minute)) {
		t.Errorf("good due = %s, want 10 minutes from now", due)
	}
	deck := grade(phone, card, "again")
	if deck.Card == nil || deck.Card.ID != card.ID || deck.Card.State != "learning" {
		t.Fatalf("after Again: card = %+v, want it back, learning, ahead of time", deck.Card)
	}
	if deck.Due != 1 {
		t.Errorf("after Again: due = %d, want 1", deck.Due)
	}
	n.clock.Set(now.Add(time.Minute))
	deck = grade(phone, next(phone, "recognition").Card, "good")
	n.clock.Set(now.Add(11 * time.Minute))
	deck = grade(phone, next(phone, "recognition").Card, "good")
	if deck.Card != nil || deck.Due != 0 {
		t.Errorf("after two Goods: deck = %+v, want it graduated and nothing due today", deck)
	}
}

func TestLongIntervalsAreLabelledInMonthsAndYears(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(1)...)
	card := next(phone, "recognition").Card
	var labels []string
	for range 6 {
		easy := card.Grades["easy"]
		labels = append(labels, easy.Label)
		grade(phone, card, "easy")
		// Sessions last 90 days from their last use, so get there in steps.
		for n.clock.Now().Before(easy.Due) {
			step := n.clock.Now().Add(60 * 24 * time.Hour)
			if step.After(easy.Due) {
				step = easy.Due
			}
			n.clock.Set(step)
			card = next(phone, "recognition").Card
		}
		if card == nil {
			t.Fatalf("no Card at its due time, after %v", labels)
		}
	}

	var months, years bool
	for _, l := range labels {
		months = months || strings.HasSuffix(l, "mo")
		years = years || strings.HasSuffix(l, "y")
	}
	if !months || !years {
		t.Errorf("easy labels = %v, want months and then years", labels)
	}
}

func TestLearningCardsDueNowComeBeforeReviewsAndReviewsBeforeNewCards(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(3)...)
	start := n.clock.Now()

	deck := next(phone, "recognition")
	known := deck.Card
	easyDue := known.Grades["easy"].Due
	deck = grade(phone, known, "easy")
	forgotten := deck.Card
	deck = grade(phone, forgotten, "again")
	if deck.Card == nil || deck.Card.ID == forgotten.ID || deck.Card.State != "new" {
		t.Fatalf("after Again: card = %+v, want the third, new, before the forgotten one is due", deck.Card)
	}
	fresh := deck.Card

	n.clock.Set(start.Add(time.Minute))
	if deck = next(phone, "recognition"); deck.Card.ID != forgotten.ID {
		t.Errorf("a minute later: card = %s, want the learning one due now", deck.Card.WordID)
	}

	n.clock.Set(easyDue)
	if deck = next(phone, "recognition"); deck.Card.ID != forgotten.ID {
		t.Errorf("on the Easy one's due day: card = %s, want the learning one first", deck.Card.WordID)
	}
	deck = grade(phone, deck.Card, "good")
	if deck.Card == nil || deck.Card.ID != known.ID || deck.Card.State != "review" {
		t.Errorf("then: card = %+v, want the review Card due", deck.Card)
	}
	deck = grade(phone, deck.Card, "good")
	if deck.Card == nil || deck.Card.ID != fresh.ID {
		t.Errorf("then: card = %+v, want the new Card", deck.Card)
	}
	deck = grade(phone, deck.Card, "easy")
	if deck.Card == nil || deck.Card.ID != forgotten.ID {
		t.Errorf("then: card = %+v, want the learning one, 10 minutes early", deck.Card)
	}
	if deck = grade(phone, deck.Card, "good"); deck.Card != nil || deck.NextAt != nil {
		t.Errorf("finally: deck = %+v, want nothing left", deck)
	}
}

func TestUndoRestoresTheLastGradedCard(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(12)...)

	first := next(phone, "recognition").Card
	grade(phone, first, "easy")

	deck := undo(phone, "recognition", http.StatusOK)

	if deck.Card == nil || deck.Card.ID != first.ID || deck.Card.State != "new" {
		t.Errorf("after Undo: card = %+v, want the first Card back, new", deck.Card)
	}
	if deck.NewLeft != 10 || deck.Reviewed != 0 {
		t.Errorf("after Undo: newLeft %d, reviewed %d; want 10, 0", deck.NewLeft, deck.Reviewed)
	}
	if got := deck.Card.Grades["easy"]; got != first.Grades["easy"] {
		t.Errorf("after Undo: easy = %+v, want %+v as before", got, first.Grades["easy"])
	}
	undo(phone, "recognition", http.StatusConflict)

	deck = grade(phone, deck.Card, "good")
	grade(phone, deck.Card, "good")
	deck = undo(phone, "recognition", http.StatusOK)
	if deck.Reviewed != 1 {
		t.Errorf("after grading twice and undoing: reviewed = %d, want 1", deck.Reviewed)
	}
	undo(phone, "recognition", http.StatusConflict)
}

func TestUndoIsOnlyForTheCurrentReviewDayAndItsOwnDeck(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(1)...)
	undo(phone, "recognition", http.StatusConflict)

	grade(phone, next(phone, "recognition").Card, "easy")
	undo(phone, "production", http.StatusConflict)

	n.clock.Set(time.Date(2026, 11, 30, 4, 0, 0, 0, tokyo))
	undo(phone, "recognition", http.StatusConflict)
}

func TestTheReviewRoutesRefuseWhatTheyDontKnow(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(1)...)
	card := next(phone, "recognition").Card

	phone.must(http.MethodGet, "/api/japanese/decks/kanji/next", nil, http.StatusNotFound)
	phone.must(http.MethodPost, "/api/japanese/decks/kanji/undo", nil, http.StatusNotFound)
	phone.must(http.MethodPost, "/api/japanese/cards/"+card.ID+"/reviews", map[string]string{"grade": "perfect"}, http.StatusBadRequest)
	phone.must(http.MethodPost, "/api/japanese/cards/"+bson.NewObjectID().Hex()+"/reviews", map[string]string{"grade": "good"}, http.StatusNotFound)
	phone.must(http.MethodPost, "/api/japanese/cards/nonsense/reviews", map[string]string{"grade": "good"}, http.StatusNotFound)
}

func TestACardShowsItsWordAsTheBenkyoCardsDid(t *testing.T) {
	n, phone := reviewing(t)
	more := oldWord("一段と", "いちだんと", "más aún", "jlpt_n2")
	little := oldWord("少し", "すこし", "un poco", "basic")
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	w["type"] = bson.D{{Key: "adv", Value: 1}, {Key: "noun", Value: 4}}
	w["tags"] = bson.A{"transitive", "joyogai", "common", "usually_kana", "elderly_speech"}
	w["notes"] = "Más formal que もっと. rel: なおさら;"
	w["sentences"] = bson.A{
		bson.M{"sentence": "雨が一層強くなった。"},
		bson.M{"sentence": "前より一層努力する。", "translation": "Esforzarse aún más que antes."},
	}
	w["related"] = bson.A{
		bson.M{"wordId": more["_id"], "type": "synonym", "note": "más coloquial", "tags": bson.A{"casual"}},
		bson.M{"wordId": little["_id"], "type": "antonym"},
		bson.M{"word": "層", "type": "related", "note": "capa"},
	}
	n.store("words", w, more, little)

	var recognition *cardJSON
	for deck := next(phone, "recognition"); deck.Card != nil; deck = grade(phone, deck.Card, "easy") {
		if deck.Card.WordID == id(w) {
			recognition = deck.Card
		}
	}
	var production *cardJSON
	for deck := next(phone, "production"); deck.Card != nil; deck = grade(phone, deck.Card, "easy") {
		if deck.Card.WordID == id(w) {
			production = deck.Card
		}
	}
	if recognition == nil || production == nil {
		t.Fatalf("recognition %v, production %v: want both of 一層's Cards", recognition, production)
	}

	// Usually written in kana: shown in kana, with no reading.
	if f := recognition.Front; str(f.Word) != "いっそう" || f.Reading != nil || f.Definition != nil || len(f.Related) != 0 {
		t.Errorf("recognition front = %+v, want only いっそう", f)
	}
	back := recognition.Back
	if str(back.Word) != "いっそう" || back.Reading != nil || str(back.Definition) != "aún más" || str(back.Type) != "副、名と" {
		t.Errorf("back word %q reading %q definition %q type %q, want いっそう, none, aún más, 副、名と",
			str(back.Word), str(back.Reading), str(back.Definition), str(back.Type))
	}
	if !equalStrings(back.Flags, []string{"common", "transitive"}) || !equalStrings(back.Usage, []string{"joyogai", "elderly_speech"}) {
		t.Errorf("back flags %v usage %v, want [common transitive] [joyogai elderly_speech]", back.Flags, back.Usage)
	}
	if str(back.Sentence) != "雨が一層強くなった。" || str(back.Translation) != "Esforzarse aún más que antes." {
		t.Errorf("back sentence %q translation %q, want the first of each", str(back.Sentence), str(back.Translation))
	}
	if str(back.Notes) != "Más formal que もっと." {
		t.Errorf("back notes = %q, want them without the old Word Link text", str(back.Notes))
	}
	wantBack := []relatedJSON{
		{Kind: "synonym", Word: "一段と", Level: ptr("N2"), NuanceTags: []string{"casual"}, Note: ptr("más coloquial")},
		{Kind: "antonym", Word: "少し", NuanceTags: []string{}},
		{Kind: "related", Word: "層", NuanceTags: []string{}, Note: ptr("capa")},
	}
	if got := back.Related; !equalRelated(got, wantBack) {
		t.Errorf("back related = %s, want %s", related(got), related(wantBack))
	}
	if production.Back.Word == nil || !equalRelated(production.Back.Related, wantBack) {
		t.Errorf("production back = %+v, want the same back", production.Back)
	}

	front := production.Front
	if front.Word != nil || front.Reading != nil || front.Sentence != nil || str(front.Definition) != "aún más" || str(front.Type) != "副、名と" || str(front.Notes) != "Más formal que もっと." {
		t.Errorf("production front = %+v, want the meaning, Type and notes, without the Word, reading or sentence", front)
	}
	if !equalStrings(front.Flags, []string{"common", "transitive"}) || !equalStrings(front.Usage, []string{"joyogai", "elderly_speech"}) {
		t.Errorf("production front flags %v usage %v", front.Flags, front.Usage)
	}
	// The Kanji the Related entries share with いっそう, as the Word is shown:
	// none, so the masking goes by the kana spelling shown.
	wantFront := []relatedJSON{
		{Kind: "synonym", Word: "一段と", Level: ptr("N2"), NuanceTags: []string{"casual"}},
		{Kind: "antonym", Word: "少し", NuanceTags: []string{}},
		{Kind: "related", Word: "層", NuanceTags: []string{}},
	}
	if got := front.Related; !equalRelated(got, wantFront) {
		t.Errorf("production front related = %s, want %s", related(got), related(wantFront))
	}
}

func TestTheProductionFrontMasksTheKanjiARelatedWordShares(t *testing.T) {
	n, phone := reviewing(t)
	more := oldWord("一段と", "いちだんと", "más aún", "jlpt_n2")
	w := oldWord("一層", "いっそう", "aún más", "jlpt_n3")
	w["related"] = bson.A{bson.M{"wordId": more["_id"], "type": "related", "note": "en mayor grado"}}
	n.store("words", w)
	n.store("words", more)

	var production *cardJSON
	for _, deck := range []string{"recognition", "production"} {
		for d := next(phone, deck); d.Card != nil; d = grade(phone, d.Card, "easy") {
			if deck == "production" && d.Card.WordID == id(w) {
				production = d.Card
			}
		}
	}
	if production == nil {
		t.Fatal("no Production Card for 一層")
	}

	want := []relatedJSON{{Kind: "related", Word: "■段と", Level: ptr("N2"), NuanceTags: []string{}}}
	if got := production.Front.Related; !equalRelated(got, want) {
		t.Errorf("front related = %s, want %s", related(got), related(want))
	}
}

func equalStrings(a, b []string) bool {
	return fmt.Sprint(a) == fmt.Sprint(b) && len(a) == len(b)
}

func equalRelated(a, b []relatedJSON) bool { return related(a) == related(b) }

// related writes entries out, to compare and to print.
func related(entries []relatedJSON) string {
	var s strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&s, "{%s %s %s %v %s}", e.Kind, e.Word, str(e.Level), e.NuanceTags, str(e.Note))
	}
	return s.String()
}

func TestNewLeftCountsOnlyTheNewCardsADeckCanShow(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(3)...)

	// Production has no new Card until a Recognition Card is reviewed.
	if deck := next(phone, "production"); deck.NewLeft != 0 || deck.Card != nil {
		t.Errorf("production before any Recognition: deck = %+v, want 0 new left and no Card", deck)
	}
	grade(phone, next(phone, "recognition").Card, "easy")

	if deck := next(phone, "recognition"); deck.NewLeft != 2 {
		t.Errorf("recognition with 2 new Cards left of 3: newLeft = %d, want 2, not the limit's 9", deck.NewLeft)
	}
	if deck := next(phone, "production"); deck.NewLeft != 1 {
		t.Errorf("production with one Word seen in Recognition: newLeft = %d, want 1", deck.NewLeft)
	}
	card := get[homeCardJSON](phone, "/api/japanese/home-card")
	if card.Decks["recognition"].NewLeft != 2 || card.Decks["production"].NewLeft != 1 {
		t.Errorf("home card = %+v, want 2 and 1 new left", card.Decks)
	}
}
