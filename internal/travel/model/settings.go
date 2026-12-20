package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// Settings is one document, with the Owner's own data, such as the Companion, which the repo never names (ADR 0013).
type Settings struct {
	Home                []string            `bson:"home"` // codes the Trips leave from unless one says otherwise
	Companion           Companion           `bson:"companion"`
	SerpAPIMonthlyLimit int                 `bson:"serpApiMonthlyLimit"` // Price Verdicts per calendar month
	DailyFareCheck      FareCheckTime       `bson:"dailyFareCheck"`      // ADR 0013
	WeeklyFareCheck     WeeklyFareCheckTime `bson:"weeklyFareCheck"`
}

// FareCheckTime's Time is "HH:MM" in the Owner Time Zone, on the hour or half hour.
type FareCheckTime struct {
	Enabled bool   `bson:"enabled"`
	Time    string `bson:"time"`
}

type WeeklyFareCheckTime struct {
	Enabled bool         `bson:"enabled"`
	Weekday time.Weekday `bson:"weekday"`
	Time    string       `bson:"time"`
}

// Companion is who travels with the Owner, and what the Travel Assistant needs to work out their Leave Needed.
type Companion struct {
	Name             string         `bson:"name"`      // empty while there is no Companion
	Calendars        []string       `bson:"calendars"` // Google Calendar IDs, read only
	WorkWeekdays     []time.Weekday `bson:"workWeekdays"`
	HolidayCalendar  string         `bson:"holidayCalendar"`  // the public holidays they have off
	UsualLeaveDays   int            `bson:"usualLeaveDays"`   // for one trip
	RemoteDaysAbroad int            `bson:"remoteDaysAbroad"` // workdays from the destination, at most 2
	Email            string         `bson:"email"`            // a sharing Trip's folder is shared with it (ADR 0017)
	SharedCalendar   string         `bson:"sharedCalendar"`   // the Owner's and theirs, where the Weekly Review goes
	DocsLanguage     string         `bson:"docsLanguage"`     // BCP 47, given before English; empty is English only
	WeeklyReview     WeeklyReview   `bson:"weeklyReview"`     // on the Weekly Fare Check's weekday
}

// WeeklyReview starts at Time, "HH:MM" on the hour or half hour in the Owner Time Zone.
type WeeklyReview struct {
	Time    string `bson:"time"`
	Minutes int    `bson:"minutes"`
}

// DefaultWeeklyReview is an hour in the evening.
var DefaultWeeklyReview = WeeklyReview{Time: "20:00", Minutes: 60}

// MaxRemoteDaysAbroad is ADR 0013's.
const MaxRemoteDaysAbroad = 2

// DefaultSettings are the settings until the Owner first saves theirs.
func DefaultSettings() Settings {
	return Settings{
		Home: []string{},
		Companion: Companion{
			Calendars:        []string{},
			WorkWeekdays:     []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
			UsualLeaveDays:   7,
			RemoteDaysAbroad: MaxRemoteDaysAbroad,
			WeeklyReview:     DefaultWeeklyReview,
		},
		SerpAPIMonthlyLimit: 250,
		DailyFareCheck:      FareCheckTime{Enabled: false, Time: "08:30"},
		WeeklyFareCheck:     WeeklyFareCheckTime{Enabled: false, Weekday: time.Sunday, Time: "10:00"},
	}
}

type SettingsRepository interface {
	Find(ctx context.Context) mo.Result[Settings]
	Save(ctx context.Context, settings Settings) mo.Result[bool]
}

// SettingsJSON is what the Tools read and save: a field left out of a save keeps its value. The Companion stays a
// pointer, as Core writes a Tool's answer without escaping & (info.md).
type SettingsJSON struct {
	Home                mo.Option[[]string]                `json:"home"`
	Companion           *CompanionJSON                     `json:"companion"`
	SerpAPIMonthlyLimit mo.Option[int]                     `json:"serpApiMonthlyLimit"`
	DailyFareCheck      mo.Option[FareCheckTimeJSON]       `json:"dailyFareCheck"`
	WeeklyFareCheck     mo.Option[WeeklyFareCheckTimeJSON] `json:"weeklyFareCheck"`
}

type FareCheckTimeJSON struct {
	Enabled mo.Option[bool]   `json:"enabled"`
	Time    mo.Option[string] `json:"time"`
}

// WeeklyFareCheckTimeJSON's Weekday is its API name, such as "sunday".
type WeeklyFareCheckTimeJSON struct {
	Enabled mo.Option[bool]   `json:"enabled"`
	Weekday mo.Option[string] `json:"weekday"`
	Time    mo.Option[string] `json:"time"`
}

// CompanionJSON's weekdays are API names, such as "monday". Its texts stay pointers.
type CompanionJSON struct {
	Name             *string                     `json:"name"`
	Calendars        *[]string                   `json:"calendars"`
	WorkWeekdays     mo.Option[[]string]         `json:"workWeekdays"`
	HolidayCalendar  *string                     `json:"holidayCalendar"`
	UsualLeaveDays   mo.Option[int]              `json:"usualLeaveDays"`
	RemoteDaysAbroad mo.Option[int]              `json:"remoteDaysAbroad"`
	Email            *string                     `json:"email"`
	SharedCalendar   *string                     `json:"sharedCalendar"`
	DocsLanguage     mo.Option[string]           `json:"docsLanguage"`
	WeeklyReview     mo.Option[WeeklyReviewJSON] `json:"weeklyReview"`
}

type WeeklyReviewJSON struct {
	Time    mo.Option[string] `json:"time"`
	Minutes mo.Option[int]    `json:"minutes"`
}
