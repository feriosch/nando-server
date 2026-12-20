package model

import (
	"context"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
	"github.com/samber/mo"
)

// Deck is one of the two directions the Owner reviews a Word's Cards in (ADR 0018).
type Deck string

const (
	// Recognition shows the Word; the Owner recalls its meaning.
	Recognition Deck = "recognition"
	// Production shows the meaning; the Owner recalls the Word.
	Production Deck = "production"
)

var Decks = []Deck{Recognition, Production}

// Card is one direction of a Word studied for the JLPT, with its own schedule.
type Card struct {
	ID       string
	WordID   string
	Deck     Deck
	Schedule fsrs.Card
	// FirstReviewDay is "" while the Card is new. A Deck's new-card limit counts by it.
	FirstReviewDay string
	// Leech stays set until Claude has improved its Word for it.
	Leech bool
}

const (
	leechFirst = 8
	leechEvery = 4
)

// BecomesLeech is whether a grade that took a Card from lapsesBefore to lapsesAfter makes it a Leech: at 8 lapses,
// then at 12, 16 and so on.
func BecomesLeech(lapsesBefore, lapsesAfter uint64) bool {
	return lapsesAfter > lapsesBefore && lapsesAfter >= leechFirst && (lapsesAfter-leechFirst)%leechEvery == 0
}

type CardsRepository interface {
	GetAll(ctx context.Context) mo.Result[[]Card]
	GetOneByID(ctx context.Context, id string) mo.Result[Card]
	// InsertMany skips a Card whose Word already has one in that Deck, by a unique index.
	InsertMany(ctx context.Context, cards []Card) mo.Result[bool]
	// Save replaces the Card's Schedule, FirstReviewDay and Leech.
	Save(ctx context.Context, card Card) mo.Result[bool]
	ClearLeech(ctx context.Context, wordID string, deck Deck) mo.Result[bool]
	// GetManyByWord returns Recognition first.
	GetManyByWord(ctx context.Context, wordID string) mo.Result[[]Card]
	DeleteByWord(ctx context.Context, wordID string) mo.Result[bool]
}

type CardJSON struct {
	ID     string `json:"id"`
	WordID string `json:"wordId"`
	Deck   Deck   `json:"deck"`
	// State is "new", "learning", "review" or "relearning".
	State string `json:"state"`
	// Grades are when each of "again", "hard", "good" and "easy" would make the Card due.
	Grades map[string]GradeJSON `json:"grades"`
	Front  CardSideJSON         `json:"front"`
	Back   CardSideJSON         `json:"back"`
	Leech  mo.Option[LeechJSON] `json:"leech"`
	// WordRequest is the open improve Word Request naming this Card's Deck.
	WordRequest mo.Option[string] `json:"wordRequest"`
}

type LeechJSON struct {
	// WordRequest is None while none was asked for.
	WordRequest mo.Option[string] `json:"wordRequest"`
}

type GradeJSON struct {
	Due time.Time `json:"due"`
	// Label is as Anki writes it: "1m", "10m", "1h", "4d", "3.2mo", "1.1y".
	Label string `json:"label"`
}

// CardSideJSON is one side of a Card. A field it doesn't show is null, or [] for a list.
type CardSideJSON struct {
	// Word is its reading for a Word usually written in kana.
	Word mo.Option[string] `json:"word"`
	// Reading is null when Word is already kana.
	Reading    mo.Option[string] `json:"reading"`
	Definition mo.Option[string] `json:"definition"`
	// Type is as the Benkyo cards wrote it, such as "名、する".
	Type mo.Option[string] `json:"type"`
	// Flags are, in this order, which of common, jlpt_n1, expression, onomatopoeic, transitive and intransitive it has.
	Flags []string `json:"flags"`
	// Usage is its other Word Tags, in stored order, but usually_kana.
	Usage       []string          `json:"usage"`
	Sentence    mo.Option[string] `json:"sentence"`
	Translation mo.Option[string] `json:"translation"`
	Notes       mo.Option[string] `json:"notes"`
	Related     []RelatedJSON     `json:"related"`
	// Level is "N3", "N2" or "N1", on the backs only.
	Level mo.Option[string] `json:"level"`
	// Register is on both backs and the Production front, once the Word is rated.
	Register mo.Option[RegisterJSON] `json:"register"`
}

// WordCardJSON is a Card as the Word page and japanese_get_word show it.
type WordCardJSON struct {
	Deck  Deck   `json:"deck"`
	State string `json:"state"`
	// Due is null for a new Card.
	Due     mo.Option[time.Time] `json:"due"`
	Lapses  uint64               `json:"lapses"`
	Leech   bool                 `json:"leech"`
	Reviews int                  `json:"reviews"`
	// Paused is true while its Word isn't studied for the JLPT.
	Paused bool `json:"paused"`
}

type RelatedJSON struct {
	Kind string `json:"kind"`
	// Word is the other Word's spelling, or the Hint's text, masked on the Production front.
	Word       string            `json:"word"`
	Level      mo.Option[string] `json:"level"`
	NuanceTags []string          `json:"nuanceTags"`
	// Note is null on the Production front.
	Note mo.Option[string] `json:"note"`
}
