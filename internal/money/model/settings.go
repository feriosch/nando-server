package model

import (
	"context"

	"github.com/samber/mo"
)

// Settings is one document.
type Settings struct {
	// AskAbove is, per currency, the amount above which a Transaction Claude can't tell is asked about (ADR 0014).
	AskAbove     Amounts         `bson:"askAbove"`
	Reminders    []ReminderGroup `bson:"reminders"`
	ReminderTime string          `bson:"reminderTime"` // "HH:MM" in the Owner Time Zone, on the hour or half hour
	// EssentialByCategory is whether what has no Subcategory counts as Essential; a Category it doesn't name is
	// unmarked.
	EssentialByCategory map[string]bool `bson:"essentialByCategory"`
}

// ReminderGroup is one app the Owner opens for Statements.
type ReminderGroup struct {
	Name       string   `bson:"name"`
	AccountIDs []string `bson:"accountIds"`
	Day        int      `bson:"day"` // 1 to 28, so that every month has it
}

type Amounts struct {
	JPY int `bson:"jpy"`
	MXN int `bson:"mxn"`
}

// DefaultSettings are the settings until the Owner first saves theirs.
func DefaultSettings() Settings {
	return Settings{AskAbove: Amounts{JPY: 3000, MXN: 300}, Reminders: []ReminderGroup{}, ReminderTime: "09:00"}
}

type SettingsRepository interface {
	Find(ctx context.Context) mo.Result[Settings]
	Save(ctx context.Context, settings Settings) mo.Result[bool]
}

// SettingsJSON is what the Tools read and save: a field left out of a save keeps its value, and so does a currency
// left out of askAbove. Its texts stay pointers (info.md).
type SettingsJSON struct {
	AskAbove     map[string]int       `json:"askAbove,omitempty"`
	Reminders    *[]ReminderGroupJSON `json:"reminders,omitempty"`
	ReminderTime *string              `json:"reminderTime,omitempty"`
	// EssentialByCategory: in a save, a Category sent as null loses its mark, and one left out keeps it.
	EssentialByCategory map[string]mo.Option[bool] `json:"essentialByCategory,omitempty"`
}

type ReminderGroupJSON struct {
	Name     string   `json:"name"`
	Accounts []string `json:"accounts"`
	Day      int      `json:"day"`
}

// SettingsPageJSON is what the web app's Settings Section reads.
type SettingsPageJSON struct {
	EssentialByCategory map[string]bool         `json:"essentialByCategory"`
	AskAbove            map[string]int          `json:"askAbove"`
	ReminderTime        string                  `json:"reminderTime"`
	Reminders           []ReminderGroupPageJSON `json:"reminders"`
}

type ReminderGroupPageJSON struct {
	Name     string   `json:"name"`
	Day      int      `json:"day"`
	Accounts []string `json:"accounts"`
}
