package model

import (
	"context"
	"time"
)

// Settings are Travel's settings: one document. They hold the Owner's own
// data, such as the Companion, which the repo never names (ADR 0013).
type Settings struct {
	// Home is the airport or city codes the Owner's Trips leave from unless a
	// Trip says otherwise.
	Home []string `bson:"home"`
	// Companion is who travels with the Owner in a Party with the Companion.
	Companion Companion `bson:"companion"`
	// SerpAPIMonthlyLimit is how many Price Verdicts Nando may fetch from
	// SerpApi in a calendar month.
	SerpAPIMonthlyLimit int `bson:"serpApiMonthlyLimit"`
	// DailyFareCheck is when Nando asks the Travel Assistant for the Daily
	// Fare Check, and WeeklyFareCheck for the Weekly one (ADR 0013).
	DailyFareCheck  FareCheckTime       `bson:"dailyFareCheck"`
	WeeklyFareCheck WeeklyFareCheckTime `bson:"weeklyFareCheck"`
}

// FareCheckTime is whether, and when each Day, a Fare Check is asked for.
type FareCheckTime struct {
	Enabled bool `bson:"enabled"`
	// Time is the clock time in the Owner Time Zone, "HH:MM" on the hour or
	// half hour.
	Time string `bson:"time"`
}

// WeeklyFareCheckTime is whether, and when each week, the Weekly Fare Check
// is asked for.
type WeeklyFareCheckTime struct {
	Enabled bool         `bson:"enabled"`
	Weekday time.Weekday `bson:"weekday"`
	// Time is the clock time in the Owner Time Zone, "HH:MM" on the hour or
	// half hour.
	Time string `bson:"time"`
}

// Companion is who travels with the Owner, and what the Travel Assistant
// needs to work out their Leave Needed from their calendars.
type Companion struct {
	// Name is how the Owner calls them; empty while there is no Companion.
	Name string `bson:"name"`
	// Calendars are the Google Calendar IDs that are theirs, read only.
	Calendars []string `bson:"calendars"`
	// WorkWeekdays are the weekdays they work.
	WorkWeekdays []time.Weekday `bson:"workWeekdays"`
	// HolidayCalendar is the Google Calendar ID of the public holidays they
	// have off.
	HolidayCalendar string `bson:"holidayCalendar"`
	// UsualLeaveDays is how many days off one trip may usually take.
	UsualLeaveDays int `bson:"usualLeaveDays"`
	// RemoteDaysAbroad is how many workdays, at most 2, they may work
	// remotely from the destination.
	RemoteDaysAbroad int `bson:"remoteDaysAbroad"`
	// Email is their Google account's address, which a sharing Trip's folder
	// is shared with (ADR 0017); empty until set.
	Email string `bson:"email"`
	// SharedCalendar is the Google Calendar ID of the calendar the Owner and
	// they share, where the Weekly Review goes.
	SharedCalendar string `bson:"sharedCalendar"`
	// DocsLanguage is the BCP 47 tag of the language the Docs give first,
	// before English; empty means English only.
	DocsLanguage string `bson:"docsLanguage"`
	// WeeklyReview is when the Weekly Review starts, on the Weekly Fare
	// Check's weekday, and how long it lasts.
	WeeklyReview WeeklyReview `bson:"weeklyReview"`
}

// WeeklyReview is when the Weekly Review event starts, "HH:MM" on the hour
// or half hour in the Owner Time Zone, and how many minutes it lasts.
type WeeklyReview struct {
	Time    string `bson:"time"`
	Minutes int    `bson:"minutes"`
}

// DefaultWeeklyReview is the Weekly Review until the Owner moves it: an hour
// in the evening.
var DefaultWeeklyReview = WeeklyReview{Time: "20:00", Minutes: 60}

// MaxRemoteDaysAbroad is the most workdays the Companion may work remotely
// from the destination (ADR 0013).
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

// SettingsRepository reads and writes the settings collection.
type SettingsRepository interface {
	// Find returns the settings, or Core's utils.ErrNotFound if none were
	// ever saved.
	Find(ctx context.Context) (Settings, error)
	Save(ctx context.Context, settings Settings) error
}

// The JSON shapes below are what the Tools answer with and are sent.

// SettingsJSON is the settings as the Tools read and write them. A field left
// out of a save is nil, and keeps its saved value.
type SettingsJSON struct {
	Home                *[]string                `json:"home"`
	Companion           *CompanionJSON           `json:"companion"`
	SerpAPIMonthlyLimit *int                     `json:"serpApiMonthlyLimit"`
	DailyFareCheck      *FareCheckTimeJSON       `json:"dailyFareCheck"`
	WeeklyFareCheck     *WeeklyFareCheckTimeJSON `json:"weeklyFareCheck"`
}

// FareCheckTimeJSON is when the Daily Fare Check is asked for. A field left
// out of a save is nil, and keeps its saved value.
type FareCheckTimeJSON struct {
	Enabled *bool   `json:"enabled"`
	Time    *string `json:"time"`
}

// WeeklyFareCheckTimeJSON is when the Weekly Fare Check is asked for; its
// weekday is its API name, such as "sunday". A field left out of a save is
// nil, and keeps its saved value.
type WeeklyFareCheckTimeJSON struct {
	Enabled *bool   `json:"enabled"`
	Weekday *string `json:"weekday"`
	Time    *string `json:"time"`
}

// CompanionJSON is the Companion as the Tools read and write them. Weekdays
// are their API names, such as "monday". A field left out of a save is nil,
// and keeps its saved value.
type CompanionJSON struct {
	Name             *string           `json:"name"`
	Calendars        *[]string         `json:"calendars"`
	WorkWeekdays     *[]string         `json:"workWeekdays"`
	HolidayCalendar  *string           `json:"holidayCalendar"`
	UsualLeaveDays   *int              `json:"usualLeaveDays"`
	RemoteDaysAbroad *int              `json:"remoteDaysAbroad"`
	Email            *string           `json:"email"`
	SharedCalendar   *string           `json:"sharedCalendar"`
	DocsLanguage     *string           `json:"docsLanguage"`
	WeeklyReview     *WeeklyReviewJSON `json:"weeklyReview"`
}

// WeeklyReviewJSON is when the Weekly Review starts and how long it lasts. A
// field left out of a save is nil, and keeps its saved value.
type WeeklyReviewJSON struct {
	Time    *string `json:"time"`
	Minutes *int    `json:"minutes"`
}
