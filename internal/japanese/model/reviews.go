package model

import (
	"context"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
	"github.com/samber/mo"
)

// Review is one grade the Owner gave a Card.
type Review struct {
	ID        string
	CardID    string
	Deck      Deck
	Grade     fsrs.Rating
	At        time.Time
	ReviewDay string
	// Before is the Card as it was, to undo the Review.
	Before Card
}

type ReviewsRepository interface {
	Insert(ctx context.Context, review Review) mo.Result[string]
	GetOneByID(ctx context.Context, id string) mo.Result[Review]
	Delete(ctx context.Context, id string) mo.Result[bool]
	CountByDay(ctx context.Context, deck Deck, day string) mo.Result[int]
	CountByCard(ctx context.Context, cardID string) mo.Result[int]
	DeleteByCards(ctx context.Context, cardIDs []string) mo.Result[bool]
}
