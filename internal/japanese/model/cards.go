package model

import (
	"context"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
)

// Deck is one of the two Decks the Owner reviews a Word's Cards in, by
// direction (ADR 0018).
type Deck string

const (
	// Recognition shows the Word; the Owner recalls its meaning.
	Recognition Deck = "recognition"
	// Production shows the meaning; the Owner recalls the Word.
	Production Deck = "production"
)

// Decks are both Decks, Recognition first.
var Decks = []Deck{Recognition, Production}

// Card is one direction of a Word the Owner reviews, with its own schedule.
// Every Word studied for the JLPT has one in each Deck.
type Card struct {
	ID     string
	WordID string
	Deck   Deck
	// Schedule is its FSRS state: new, learning, review or relearning, when
	// it is due, and how often it was forgotten (Lapses).
	Schedule fsrs.Card
	// FirstReviewDay is the Review Day it was first reviewed on, "YYYY-MM-DD",
	// or "" while it is new. New Cards are counted against a Deck's limit by it.
	FirstReviewDay string
	// Leech is whether it is a Leech: flagged when its lapses reach 8, 12,
	// 16 and so on, until Claude has improved its Word for it.
	Leech bool
}

// leechFirst is how many times a Card is forgotten before it is a Leech,
// and leechEvery how many more each time after.
const (
	leechFirst = 8
	leechEvery = 4
)

// BecomesLeech reports whether a grade that took a Card from lapsesBefore to
// lapsesAfter makes it a Leech: at 8 lapses, then at 12, 16 and so on.
func BecomesLeech(lapsesBefore, lapsesAfter uint64) bool {
	return lapsesAfter > lapsesBefore && lapsesAfter >= leechFirst && (lapsesAfter-leechFirst)%leechEvery == 0
}

// CardsRepository reads and writes the cards collection.
type CardsRepository interface {
	// GetAll returns every Card, of both Decks.
	GetAll(ctx context.Context) ([]Card, error)
	// GetOneByID returns the Card with id, or Core's utils.ErrNotFound.
	GetOneByID(ctx context.Context, id string) (Card, error)
	// InsertMany stores cards, new, skipping any whose Word already has a
	// Card in that Deck, checked by a unique index so that it holds when
	// two requests insert at once.
	InsertMany(ctx context.Context, cards []Card) error
	// Save replaces the Card's Schedule, FirstReviewDay and Leech.
	Save(ctx context.Context, card Card) error
	// ClearLeech unflags the Word's Card in deck as a Leech.
	ClearLeech(ctx context.Context, wordID string, deck Deck) error
	// GetManyByWord returns the Word's Cards, Recognition first.
	GetManyByWord(ctx context.Context, wordID string) ([]Card, error)
	// DeleteByWord deletes the Word's Cards.
	DeleteByWord(ctx context.Context, wordID string) error
}

// CardJSON is a Card to review.
type CardJSON struct {
	ID     string `json:"id"`
	WordID string `json:"wordId"`
	Deck   Deck   `json:"deck"`
	// State is "new", "learning", "review" or "relearning".
	State string `json:"state"`
	// Grades are, for "again", "hard", "good" and "easy", when the Card
	// would next be due.
	Grades map[string]GradeJSON `json:"grades"`
	Front  CardSideJSON         `json:"front"`
	Back   CardSideJSON         `json:"back"`
	// Leech is null unless the Card is a Leech.
	Leech *LeechJSON `json:"leech"`
	// WordRequest is the open improve Word Request naming this Card's Deck,
	// or null.
	WordRequest *string `json:"wordRequest"`
}

// LeechJSON is a Leech's flag on a Card to review.
type LeechJSON struct {
	// WordRequest is the open improve Word Request for this Leech, or null
	// while none was asked for.
	WordRequest *string `json:"wordRequest"`
}

// GradeJSON is when a grade would make a Card due next.
type GradeJSON struct {
	Due time.Time `json:"due"`
	// Label is the interval to then, as Anki writes it: "1m", "10m", "1h",
	// "4d", "3.2mo", "1.1y".
	Label string `json:"label"`
}

// CardSideJSON is what one side of a Card shows. A field a side doesn't show
// is null, or [] for a list.
type CardSideJSON struct {
	// Word is its spelling, or its reading for a Word usually written in kana.
	Word *string `json:"word"`
	// Reading is null when Word is already kana.
	Reading    *string `json:"reading"`
	Definition *string `json:"definition"`
	// Type is its parts of speech, as the Benkyo cards wrote them: "名、する".
	Type *string `json:"type"`
	// Flags are its Word Tags that the cards show on their own, in this
	// order: common, jlpt_n1, expression, onomatopoeic, transitive and
	// intransitive.
	Flags []string `json:"flags"`
	// Usage is its other Word Tags, in stored order, but usually_kana.
	Usage       []string `json:"usage"`
	Sentence    *string  `json:"sentence"`
	Translation *string  `json:"translation"`
	Notes       *string  `json:"notes"`
	// Related are its Word Links and Hints.
	Related []RelatedJSON `json:"related"`
	// Level is the Word's JLPT level, "N3", "N2" or "N1", on the backs
	// only: null on the fronts.
	Level *string `json:"level"`
	// Register is the Word's, on both backs and the Production front: null
	// on the Recognition front, which is the Word alone, and while the Word
	// is Unrated.
	Register *RegisterJSON `json:"register"`
}

// WordCardJSON is one of a Word's Cards as the Word page and
// japanese_get_word show it: how it stands, never how to change it.
type WordCardJSON struct {
	Deck  Deck   `json:"deck"`
	State string `json:"state"`
	// Due is nil for a new Card.
	Due *time.Time `json:"due"`
	// Lapses is how often it was forgotten.
	Lapses  uint64 `json:"lapses"`
	Leech   bool   `json:"leech"`
	Reviews int    `json:"reviews"`
	// Paused is true while its Word isn't studied for the JLPT.
	Paused bool `json:"paused"`
}

// RelatedJSON is one of a Card's Word Links or Hints.
type RelatedJSON struct {
	// Kind is "synonym", "antonym" or "related" as stored.
	Kind string `json:"kind"`
	// Word is the other Word's spelling, or the Hint's text, masked on the
	// Production front.
	Word string `json:"word"`
	// Level is the other Word's JLPT level, "N3", "N2" or "N1", or null.
	Level      *string  `json:"level"`
	NuanceTags []string `json:"nuanceTags"`
	// Note is this side's note; null on the Production front.
	Note *string `json:"note"`
}
