package model

import (
	"context"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/core/utils"
)

// Settings are when the Calories Notifications are sent.
type Settings struct {
	NoEntriesReminder NotificationSetting `bson:"noEntriesReminder"`
	EveningSummary    NotificationSetting `bson:"eveningSummary"`
	WeighInReminder   WeighInReminder     `bson:"weighInReminder"` // ADR 0012
}

// WeighInReminder is sent once a week.
type WeighInReminder struct {
	Enabled bool         `bson:"enabled"`
	Weekday time.Weekday `bson:"weekday"`
	Time    string       `bson:"time"` // "HH:MM", on the hour or half hour
}

// DueAt takes slot, the half hour of a tick, in the Owner Time Zone.
func (r WeighInReminder) DueAt(slot time.Time) bool {
	return r.Enabled && slot.Weekday() == r.Weekday && utils.IsAt(slot, r.Time)
}

// NotificationSetting is for a Notification sent once a Day.
type NotificationSetting struct {
	Enabled bool   `bson:"enabled"`
	Time    string `bson:"time"` // "HH:MM", on the hour or half hour
}

// DueAt takes slot, the half hour of a tick, in the Owner Time Zone.
func (s NotificationSetting) DueAt(slot time.Time) bool {
	return s.Enabled && utils.IsAt(slot, s.Time)
}

// DefaultSettings apply until the Owner first saves theirs.
var DefaultSettings = Settings{
	NoEntriesReminder: NotificationSetting{Enabled: false, Time: "14:00"},
	EveningSummary:    NotificationSetting{Enabled: false, Time: "21:00"},
	WeighInReminder:   WeighInReminder{Enabled: false, Weekday: time.Monday, Time: "08:00"},
}

type SettingsRepository interface {
	// Find returns ErrNotFound if none were ever saved.
	Find(ctx context.Context) mo.Result[Settings]
	Save(ctx context.Context, settings Settings) mo.Result[bool]
}

// SettingsJSON has None for what wasn't sent: a save changes only what was.
type SettingsJSON struct {
	NoEntriesReminder mo.Option[NotificationSettingJSON] `json:"noEntriesReminder"`
	EveningSummary    mo.Option[NotificationSettingJSON] `json:"eveningSummary"`
	WeighInReminder   mo.Option[WeighInReminderJSON]     `json:"weighInReminder"`
}

type NotificationSettingJSON struct {
	Enabled mo.Option[bool] `json:"enabled"`
	Time    string          `json:"time"`
}

type WeighInReminderJSON struct {
	Enabled mo.Option[bool] `json:"enabled"`
	Weekday string          `json:"weekday"` // such as "monday"
	Time    string          `json:"time"`
}
