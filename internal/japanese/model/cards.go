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
	// Save replaces the Card's Schedule and FirstReviewDay.
	Save(ctx context.Context, card Card) error
}

// Review is one grade the Owner gave a Card.
type Review struct {
	ID     string
	CardID string
	Deck   Deck
	Grade  fsrs.Rating
	At     time.Time
	// ReviewDay is the Review Day it was given on, "YYYY-MM-DD".
	ReviewDay string
	// Before is the Card as it was before this Review, to undo it.
	Before Card
}

// ReviewsRepository reads and writes the reviews collection.
type ReviewsRepository interface {
	// Insert stores review and returns its ID.
	Insert(ctx context.Context, review Review) (string, error)
	// GetOneByID returns the Review with id, or Core's utils.ErrNotFound.
	GetOneByID(ctx context.Context, id string) (Review, error)
	// Delete removes the Review with id.
	Delete(ctx context.Context, id string) error
	// CountByDay counts the Deck's Reviews given on the Review Day day.
	CountByDay(ctx context.Context, deck Deck, day string) (int, error)
}

// DecksRepository keeps what Nando knows of each Deck beside its Cards: the
// Review the Owner can undo.
type DecksRepository interface {
	// GetUndoable returns the ID of the Deck's Review the Owner can undo, or
	// "" when there is none: no grade yet, or the last was undone.
	GetUndoable(ctx context.Context, deck Deck) (string, error)
	// SetUndoable sets it; "" leaves nothing to undo.
	SetUndoable(ctx context.Context, deck Deck, reviewID string) error
}

// DeckJSON is a Deck as the Review screen reads it: its next Card and how
// the Review Day stands.
type DeckJSON struct {
	ReviewDay string    `json:"reviewDay"`
	Card      *CardJSON `json:"card"`
	// Due counts the Cards due by the end of the Review Day, learning ones
	// included.
	Due int `json:"due"`
	// NewLeft is how many more new Cards the Deck shows this Review Day.
	NewLeft int `json:"newLeft"`
	// Reviewed counts the Deck's Reviews this Review Day.
	Reviewed int `json:"reviewed"`
	// NextAt is when the next learning Card is due, when Card is nil but
	// one is due later this Review Day.
	NextAt *time.Time `json:"nextAt"`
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
	// Type is its parts of speech, as the deck file writes them: "名、する".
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
