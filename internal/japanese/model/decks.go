package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// DecksRepository keeps, for each Deck, the Review the Owner can undo.
type DecksRepository interface {
	// GetUndoable is "" when there's nothing to undo: no grade yet, or the last was undone.
	GetUndoable(ctx context.Context, deck Deck) mo.Result[string]
	SetUndoable(ctx context.Context, deck Deck, reviewID string) mo.Result[bool]
}

// DeckJSON is a Deck as the Review screen reads it.
type DeckJSON struct {
	ReviewDay string              `json:"reviewDay"`
	Card      mo.Option[CardJSON] `json:"card"`
	// Due counts the Cards due by the end of the Review Day, learning ones included.
	Due      int `json:"due"`
	NewLeft  int `json:"newLeft"`
	Reviewed int `json:"reviewed"`
	// NextAt is when the next learning Card is due, if none is now but one is later this Review Day.
	NextAt mo.Option[time.Time] `json:"nextAt"`
}
