package model

import (
	"context"
	"time"
)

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
