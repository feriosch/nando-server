package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// Settings is one document (ADR 0022).
type Settings struct {
	LearningLimit int          `bson:"learningLimit"` // Songs at Learning that hold back a Song Hunt
	MixTargets    MixTargets   `bson:"mixTargets"`
	TasteProfile  TasteProfile `bson:"tasteProfile"`
	SongHunt      SongHuntTime `bson:"songHunt"`
}

// SongHuntTime is when Nando asks for a Song Hunt.
type SongHuntTime struct {
	Enabled bool         `bson:"enabled"`
	Cadence Cadence      `bson:"cadence"`
	Weekday time.Weekday `bson:"weekday"`
	Time    string       `bson:"time"` // "HH:MM" in the Owner Time Zone, on the hour or half hour
}

type Cadence string

const (
	Weekly Cadence = "weekly"
	// Fortnightly skips the week after a finished Song Hunt.
	Fortnightly Cadence = "fortnightly"
)

// MixTargets are shares of all the kept Songs, never of one Song Hunt.
type MixTargets struct {
	Languages    Languages `bson:"languages"`    // whole percentages adding up to 100
	ClassicShare int       `bson:"classicShare"` // Trending is the rest
}

type Languages struct {
	English  int `bson:"en"`
	Japanese int `bson:"ja"`
	Spanish  int `bson:"es"`
}

type TasteProfile struct {
	Text      string               `bson:"text"`
	UpdatedAt mo.Option[time.Time] `bson:"updatedAt"` // None until the text first changes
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

type SettingsRepository interface {
	Find(ctx context.Context) mo.Result[Settings]
	Save(ctx context.Context, settings Settings) mo.Result[bool]
}

// SettingsJSON is what the Tools read and save: a field left out of a save keeps its value.
type SettingsJSON struct {
	LearningLimit mo.Option[int]            `json:"learningLimit"`
	MixTargets    mo.Option[MixTargetsJSON] `json:"mixTargets"`
	TasteProfile  *TasteProfileJSON         `json:"tasteProfile"`
	SongHunt      mo.Option[SongHuntJSON]   `json:"songHunt"`
}

// SettingsAnswerJSON is what the Tools and the web app answer.
type SettingsAnswerJSON struct {
	SettingsJSON
	Spotify SpotifyJSON `json:"spotify"`
}

// MixTargetsJSON's Languages are by code (en, ja, es), and a save replaces all three.
type MixTargetsJSON struct {
	Languages    mo.Option[map[string]int] `json:"languages"`
	ClassicShare mo.Option[int]            `json:"classicShare"`
}

// TasteProfileJSON's UpdatedAt is set by Nando, never sent.
type TasteProfileJSON struct {
	Text      *string              `json:"text"`
	UpdatedAt mo.Option[time.Time] `json:"updatedAt"`
}

// SongHuntJSON's Weekday is a lowercase name, such as "thursday".
type SongHuntJSON struct {
	Enabled mo.Option[bool]    `json:"enabled"`
	Cadence mo.Option[Cadence] `json:"cadence"`
	Weekday mo.Option[string]  `json:"weekday"`
	Time    mo.Option[string]  `json:"time"`
}
