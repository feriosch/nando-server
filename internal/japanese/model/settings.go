package model

import "context"

// Settings are how the Owner reviews their Cards (ADR 0018): one document.
type Settings struct {
	// NewCards is how many new Cards each Deck shows per Review Day.
	NewCards NewCards `bson:"newCards"`
	// DesiredRetention is FSRS's target: the chance of recalling a Card
	// when it is due.
	DesiredRetention float64 `bson:"desiredRetention"`
}

// NewCards is how many new Cards each Deck shows per Review Day, 0 to 50.
type NewCards struct {
	Recognition int `bson:"recognition"`
	Production  int `bson:"production"`
}

// Of is the limit for deck.
func (n NewCards) Of(deck Deck) int {
	if deck == Production {
		return n.Production
	}
	return n.Recognition
}

// DefaultSettings are the settings until the Owner first saves theirs.
var DefaultSettings = Settings{NewCards: NewCards{Recognition: 10, Production: 10}, DesiredRetention: 0.9}

// SettingsRepository reads and writes the settings collection.
type SettingsRepository interface {
	// Find returns the settings, or Core's utils.ErrNotFound if none were
	// ever saved.
	Find(ctx context.Context) (Settings, error)
	Save(ctx context.Context, settings Settings) error
}

// SettingsJSON is the settings as the API reads and writes them. A value
// that wasn't sent is nil, so it can be refused.
type SettingsJSON struct {
	NewCards         *NewCardsJSON `json:"newCards"`
	DesiredRetention *float64      `json:"desiredRetention"`
}

// NewCardsJSON is each Deck's new-card limit. They are read as numbers, so
// that one that isn't whole can be refused by name.
type NewCardsJSON struct {
	Recognition *float64 `json:"recognition"`
	Production  *float64 `json:"production"`
}
