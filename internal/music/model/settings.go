package model

import (
	"context"
	"time"
)

// Settings are Music's settings: one document (ADR 0022).
type Settings struct {
	// LearningLimit is how many Songs at Learning hold back a Song Hunt.
	LearningLimit int `bson:"learningLimit"`
	// MixTargets are the shares Song Hunts aim for across the Songs the
	// Owner kept.
	MixTargets MixTargets `bson:"mixTargets"`
	// TasteProfile is Claude's summary of what the Owner likes and doesn't.
	TasteProfile TasteProfile `bson:"tasteProfile"`
}

// MixTargets are running totals, never per Song Hunt: whole percentages by
// language, which add up to 100, and the Classic share, Trending being the
// rest.
type MixTargets struct {
	Languages    Languages `bson:"languages"`
	ClassicShare int       `bson:"classicShare"`
}

// Languages are a whole percentage for each language a Song may be in.
type Languages struct {
	English  int `bson:"en"`
	Japanese int `bson:"ja"`
	Spanish  int `bson:"es"`
}

// TasteProfile is Claude's summary of the Owner's taste in music, and when
// its text last changed: nil until it first does.
type TasteProfile struct {
	Text      string     `bson:"text"`
	UpdatedAt *time.Time `bson:"updatedAt"`
}

// DefaultSettings are the settings until the Owner first saves theirs.
func DefaultSettings() Settings {
	return Settings{
		LearningLimit: 15,
		MixTargets: MixTargets{
			Languages:    Languages{English: 40, Japanese: 40, Spanish: 20},
			ClassicShare: 70,
		},
	}
}

// SettingsRepository reads and writes the settings collection.
type SettingsRepository interface {
	// Find returns the settings, or Core's utils.ErrNotFound if none were
	// ever saved.
	Find(ctx context.Context) (Settings, error)
	Save(ctx context.Context, settings Settings) error
}

// The JSON shapes below are what the Tools and the web app's route answer
// with and are sent.

// SettingsJSON is the settings as the Tools read and write them. A field left
// out of a save is nil, and keeps its saved value.
type SettingsJSON struct {
	LearningLimit *int              `json:"learningLimit"`
	MixTargets    *MixTargetsJSON   `json:"mixTargets"`
	TasteProfile  *TasteProfileJSON `json:"tasteProfile"`
}

// SettingsAnswerJSON is the settings as the Tools and the web app answer
// with them: SettingsJSON, and how Nando stands with the Owner's Spotify,
// which only connecting and disconnecting change.
type SettingsAnswerJSON struct {
	SettingsJSON
	Spotify SpotifyJSON `json:"spotify"`
}

// MixTargetsJSON is the Mix Targets. Languages are by their codes, en, ja
// and es; a save that sends them replaces all three. A field left out of a
// save is nil, and keeps its saved value.
type MixTargetsJSON struct {
	Languages    *map[string]int `json:"languages"`
	ClassicShare *int            `json:"classicShare"`
}

// TasteProfileJSON is the Taste Profile. A save sends only its text; Nando
// sets updatedAt when the text changes.
type TasteProfileJSON struct {
	Text      *string    `json:"text"`
	UpdatedAt *time.Time `json:"updatedAt"`
}
