package model

import (
	"context"

	"github.com/samber/mo"
)

// Settings are how the Owner reviews their Cards (ADR 0018).
type Settings struct {
	NewCards NewCards `bson:"newCards"`
	// DesiredRetention is FSRS's target: the chance of recalling a Card when it is due.
	DesiredRetention float64 `bson:"desiredRetention"`
}

// NewCards is how many new Cards each Deck shows per Review Day, 0 to 50.
type NewCards struct {
	Recognition int `bson:"recognition"`
	Production  int `bson:"production"`
}

func (n NewCards) Of(deck Deck) int {
	if deck == Production {
		return n.Production
	}
	return n.Recognition
}

// DefaultSettings are the settings until the Owner first saves theirs.
var DefaultSettings = Settings{NewCards: NewCards{Recognition: 10, Production: 10}, DesiredRetention: 0.9}

type SettingsRepository interface {
	Find(ctx context.Context) mo.Result[Settings]
	Save(ctx context.Context, settings Settings) mo.Result[bool]
}

// SettingsJSON is None for what wasn't sent, so it can be refused.
type SettingsJSON struct {
	NewCards         mo.Option[NewCardsJSON] `json:"newCards"`
	DesiredRetention mo.Option[float64]      `json:"desiredRetention"`
}

// NewCardsJSON is read as numbers, so that one that isn't whole can be refused by name.
type NewCardsJSON struct {
	Recognition mo.Option[float64] `json:"recognition"`
	Production  mo.Option[float64] `json:"production"`
}
