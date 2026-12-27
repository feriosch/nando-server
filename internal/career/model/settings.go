package model

import (
	"context"

	"github.com/samber/mo"
)

type Settings struct {
	Looking         bool            `bson:"looking"`
	GmailCareerSync GmailCareerSync `bson:"gmailCareerSync"`
}

// GmailCareerSync is the daily Notification that asks for a Gmail Career Sync (ADR 0010).
type GmailCareerSync struct {
	Enabled bool   `bson:"enabled"`
	Time    string `bson:"time"` // "HH:MM" in the Owner Time Zone, on the hour or half hour
}

// DefaultSettings: 08:30 is after the Gmail Digest's default 08:00, whose run files the Recruiters' mail (ADR 0011).
var DefaultSettings = Settings{Looking: false, GmailCareerSync: GmailCareerSync{Enabled: false, Time: "08:30"}}

type SettingsRepository interface {
	// Find is Core's utils.ErrNotFound until the Owner first saves.
	Find(ctx context.Context) mo.Result[Settings]
	Save(ctx context.Context, settings Settings) mo.Result[bool]
}

type SettingsJSON struct {
	Looking mo.Option[bool] `json:"looking"` // None is rejected in a save
	// GmailCareerSync is left out of career_get_settings, and a save that leaves it out keeps the saved one.
	GmailCareerSync *GmailCareerSyncJSON `json:"gmailCareerSync,omitempty"`
}

type GmailCareerSyncJSON struct {
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"`
}
