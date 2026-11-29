package model

import (
	"context"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
)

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
	// CountByCard counts the Card's Reviews.
	CountByCard(ctx context.Context, cardID string) (int, error)
	// DeleteByCards deletes the Reviews of the Cards with cardIDs.
	DeleteByCards(ctx context.Context, cardIDs []string) error
}
