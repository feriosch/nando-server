package tests

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// settingsJSON is the Japanese settings, as GET /api/japanese/settings answers them.
type settingsJSON struct {
	NewCards struct {
		Recognition int `json:"recognition"`
		Production  int `json:"production"`
	} `json:"newCards"`
	DesiredRetention float64 `json:"desiredRetention"`
}

// homeCardJSON is the Japanese Home Card.
type homeCardJSON struct {
	ReviewDay string                      `json:"reviewDay"`
	Decks     map[string]homeCardDeckJSON `json:"decks"`
}

type homeCardDeckJSON struct {
	Due      int `json:"due"`
	NewLeft  int `json:"newLeft"`
	Reviewed int `json:"reviewed"`
}

// saveSettings PUTs the Japanese settings, which must answer status.
func saveSettings(d *browser, recognition, production any, retention any, status int) string {
	d.nando.t.Helper()
	rec := d.must(http.MethodPut, "/api/japanese/settings", map[string]any{
		"newCards":         map[string]any{"recognition": recognition, "production": production},
		"desiredRetention": retention,
	}, status)
	return rec.Body.String()
}

func TestTheReviewSettingsStartAt10NewCardsAnd90PercentRetention(t *testing.T) {
	_, phone := reviewing(t)

	got := get[settingsJSON](phone, "/api/japanese/settings")

	if got.NewCards.Recognition != 10 || got.NewCards.Production != 10 || got.DesiredRetention != 0.9 {
		t.Errorf("settings = %+v, want 10, 10 and 0.9", got)
	}
}

func TestTheOwnerSavesTheReviewSettings(t *testing.T) {
	_, phone := reviewing(t)

	saveSettings(phone, 20, 5, 0.85, http.StatusNoContent)

	got := get[settingsJSON](phone, "/api/japanese/settings")
	if got.NewCards.Recognition != 20 || got.NewCards.Production != 5 || got.DesiredRetention != 0.85 {
		t.Errorf("settings = %+v, want 20, 5 and 0.85", got)
	}
}

func TestBadReviewSettingsAreRefusedSayingWhich(t *testing.T) {
	_, phone := reviewing(t)
	for _, c := range []struct {
		name                    string
		recognition, production any
		retention               any
		message                 string
	}{
		{"recognition below 0", -1, 10, 0.9, "newCards.recognition"},
		{"production above 50", 10, 51, 0.9, "newCards.production"},
		{"not a whole number", 2.5, 10, 0.9, "newCards.recognition"},
		{"retention below 0.70", 10, 10, 0.69, "desiredRetention"},
		{"retention above 0.97", 10, 10, 0.98, "desiredRetention"},
		{"no retention", 10, 10, nil, "desiredRetention"},
	} {
		t.Run(c.name, func(t *testing.T) {
			body := saveSettings(phone, c.recognition, c.production, c.retention, http.StatusBadRequest)
			if !strings.Contains(body, c.message) {
				t.Errorf("message = %q, want it to name %s", body, c.message)
			}
		})
	}
	phone.must(http.MethodPut, "/api/japanese/settings", "not settings", http.StatusBadRequest)

	if got := get[settingsJSON](phone, "/api/japanese/settings"); got.NewCards.Recognition != 10 || got.DesiredRetention != 0.9 {
		t.Errorf("after refusals: settings = %+v, want the defaults", got)
	}
}

func TestANewCardLimitAppliesToTheCurrentReviewDay(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(6)...)
	deck := next(phone, "recognition")
	for range 3 {
		deck = grade(phone, deck.Card, "easy")
	}

	saveSettings(phone, 5, 2, 0.9, http.StatusNoContent)
	if deck = next(phone, "recognition"); deck.NewLeft != 2 {
		t.Errorf("limit 5 after 3 new Cards: newLeft = %d, want 2", deck.NewLeft)
	}
	// 3 Words seen in Recognition, so 3 Production Cards could be new; its own limit is 2.
	if production := next(phone, "production"); production.NewLeft != 2 {
		t.Errorf("Production's own limit of 2: newLeft = %d, want 2", production.NewLeft)
	}

	saveSettings(phone, 2, 10, 0.9, http.StatusNoContent)
	if deck = next(phone, "recognition"); deck.NewLeft != 0 || deck.Card != nil {
		t.Errorf("limit 2 after 3 new Cards: deck = %+v, want 0 new left and no Card", deck)
	}

	saveSettings(phone, 0, 0, 0.9, http.StatusNoContent)
	n.clock.Set(time.Date(2026, 11, 30, 20, 0, 0, 0, tokyo))
	if deck = next(phone, "recognition"); deck.NewLeft != 0 || deck.Card != nil {
		t.Errorf("limit 0 the next day: deck = %+v, want no new Cards", deck)
	}
}

func TestADesiredRetentionChangesWhenCardsComeBack(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(1)...)
	before := next(phone, "recognition").Card.Grades["easy"]

	saveSettings(phone, 10, 10, 0.97, http.StatusNoContent)
	after := next(phone, "recognition").Card.Grades["easy"]

	// Remembering more of what's due takes more Reviews: the same Card comes back sooner.
	if !after.Due.Before(before.Due) {
		t.Errorf("easy at 97%% = %s (%s), want sooner than at 90%%: %s (%s)", after.Due, after.Label, before.Due, before.Label)
	}
}

func TestTheJapaneseHomeCardCountsBothDecks(t *testing.T) {
	n, phone := reviewing(t)
	n.store("words", oldWords(12)...)

	card := get[homeCardJSON](phone, "/api/japanese/home-card")
	want := homeCardJSON{ReviewDay: "2026-11-29", Decks: map[string]homeCardDeckJSON{
		"recognition": {Due: 0, NewLeft: 10, Reviewed: 0},
		// No Word seen in Recognition yet: no new Production Card.
		"production": {Due: 0, NewLeft: 0, Reviewed: 0},
	}}
	if !equalHomeCards(card, want) {
		t.Errorf("home card = %+v, want %+v", card, want)
	}

	deck := grade(phone, next(phone, "recognition").Card, "good")
	grade(phone, deck.Card, "easy")
	card = get[homeCardJSON](phone, "/api/japanese/home-card")
	want.Decks["recognition"] = homeCardDeckJSON{Due: 1, NewLeft: 8, Reviewed: 2}
	want.Decks["production"] = homeCardDeckJSON{Due: 0, NewLeft: 2, Reviewed: 0}
	if !equalHomeCards(card, want) {
		t.Errorf("after two grades: home card = %+v, want %+v", card, want)
	}
	for _, name := range []string{"recognition", "production"} {
		d := next(phone, name)
		if got := card.Decks[name]; got != (homeCardDeckJSON{Due: d.Due, NewLeft: d.NewLeft, Reviewed: d.Reviewed}) {
			t.Errorf("%s: home card %+v, the Deck %+v", name, got, d)
		}
	}

	n.clock.Set(time.Date(2026, 11, 30, 4, 0, 0, 0, tokyo))
	card = get[homeCardJSON](phone, "/api/japanese/home-card")
	if card.ReviewDay != "2026-11-30" || card.Decks["recognition"].NewLeft != 10 || card.Decks["recognition"].Reviewed != 0 {
		t.Errorf("at 04:00: home card = %+v, want a fresh Review Day", card)
	}
}

func equalHomeCards(a, b homeCardJSON) bool {
	if a.ReviewDay != b.ReviewDay || len(a.Decks) != len(b.Decks) {
		return false
	}
	for name, deck := range b.Decks {
		if a.Decks[name] != deck {
			return false
		}
	}
	return true
}
