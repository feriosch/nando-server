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
	// SongHunt is whether, and when, Nando asks for a Song Hunt.
	SongHunt SongHuntTime `bson:"songHunt"`
}

// SongHuntTime is whether, and when, Nando asks the Music Assistant for a
// Song Hunt: on Weekday at Time, every week or every other one.
type SongHuntTime struct {
	Enabled bool         `bson:"enabled"`
	Cadence Cadence      `bson:"cadence"`
	Weekday time.Weekday `bson:"weekday"`
	// Time is the clock time in the Owner Time Zone, "HH:MM" on the hour or
	// half hour.
	Time string `bson:"time"`
}

// Cadence is how often a Song Hunt is asked for.
type Cadence string

const (
	Weekly Cadence = "weekly"
	// Fortnightly skips the week after a finished Song Hunt.
	Fortnightly Cadence = "fortnightly"
)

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
		SongHunt: SongHuntTime{Enabled: false, Cadence: Weekly, Weekday: time.Thursday, Time: "20:00"},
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
	SongHunt      *SongHuntJSON     `json:"songHunt"`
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

// SongHuntJSON is when Nando asks for a Song Hunt; weekday is a lowercase
// name, such as "thursday". A field left out of a save is nil, and keeps its
// saved value.
type SongHuntJSON struct {
	Enabled *bool    `json:"enabled"`
	Cadence *Cadence `json:"cadence"`
	Weekday *string  `json:"weekday"`
	Time    *string  `json:"time"`
}
