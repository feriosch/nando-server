package model

import (
	"context"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// HealthSync is one Day's numbers from Apple Health on the Owner's iPhone (ADR 0015).
type HealthSync struct {
	Day        coremodel.Day `bson:"_id"`
	Steps      int           `bson:"steps"`
	ActiveKcal int           `bson:"activeKcal"`
	SyncedAt   time.Time     `bson:"syncedAt"`
	Corrected  bool          `bson:"corrected,omitempty"` // by the Calories Assistant, not sent by the iPhone
}

// TreadmillWalk is logged through the Calories Assistant, as the iPhone never counts it.
type TreadmillWalk struct {
	ID            string         `bson:"_id,omitempty"`
	Day           coremodel.Day  `bson:"day"`
	Km            float64        `bson:"km"`
	Steps         mo.Option[int] `bson:"steps"` // None if the Owner's height wasn't set when it was logged
	Kcal          int            `bson:"kcal"`
	KcalEstimated bool           `bson:"kcalEstimated"` // not read off the treadmill's screen
	LoggedAt      time.Time      `bson:"loggedAt"`
}

// DayActivity is what a Day's Steps and Burned Calories come from.
type DayActivity struct {
	HealthSync mo.Option[HealthSync]
	Walks      []TreadmillWalk
}

// Steps is None if nothing was synced or logged, which isn't 0 steps.
func (a DayActivity) Steps() mo.Option[int] {
	steps := mo.None[int]()
	if sync, ok := a.HealthSync.Get(); ok {
		steps = mo.Some(sync.Steps)
	}
	for _, walk := range a.Walks {
		if walkSteps, ok := walk.Steps.Get(); ok {
			steps = mo.Some(steps.OrEmpty() + walkSteps)
		}
	}
	return steps
}

// BurnedCalories is always an estimate, and None if nothing was synced or logged.
func (a DayActivity) BurnedCalories() mo.Option[int] {
	if a.HealthSync.IsAbsent() && len(a.Walks) == 0 {
		return mo.None[int]()
	}
	burned := a.HealthSync.OrEmpty().ActiveKcal
	for _, walk := range a.Walks {
		burned += walk.Kcal
	}
	return mo.Some(burned)
}

type HealthSyncsRepository interface {
	// Save replaces any for the same Day.
	Save(ctx context.Context, sync HealthSync) mo.Result[bool]
	// ListBetween includes both Days.
	ListBetween(ctx context.Context, from, to coremodel.Day) mo.Result[[]HealthSync]
	// LastSyncedAt leaves corrections out. It returns ErrNotFound if the iPhone never sent one.
	LastSyncedAt(ctx context.Context) mo.Result[time.Time]
}

type TreadmillWalksRepository interface {
	// Insert returns the walk's new ID.
	Insert(ctx context.Context, walk TreadmillWalk) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[TreadmillWalk]
	// Update leaves the walk's Day and LoggedAt as they are.
	Update(ctx context.Context, walk TreadmillWalk) mo.Result[bool]
	Delete(ctx context.Context, id string) mo.Result[bool]
	// ListBetween includes both Days, in the order the walks were logged.
	ListBetween(ctx context.Context, from, to coremodel.Day) mo.Result[[]TreadmillWalk]
}

type ActivityTotalsJSON struct {
	Steps          mo.Option[int] `json:"steps"`
	BurnedCalories mo.Option[int] `json:"burnedCalories"`
}

type HealthSyncJSON struct {
	Steps      int    `json:"steps"`
	ActiveKcal int    `json:"activeKcal"`
	SyncedAt   string `json:"syncedAt"`
	Corrected  bool   `json:"corrected"`
}

type TreadmillWalkJSON struct {
	ID            string         `json:"id"`
	Day           coremodel.Day  `json:"day"`
	Km            float64        `json:"km"`
	Steps         mo.Option[int] `json:"steps"`
	Kcal          int            `json:"kcal"`
	KcalEstimated bool           `json:"kcalEstimated"`
	LoggedAt      string         `json:"loggedAt"`
}

type ActivityJSON struct {
	HealthSync mo.Option[HealthSyncJSON] `json:"healthSync"`
	Walks      []TreadmillWalkJSON       `json:"walks"`
}

// HealthSyncDayJSON has None for a number that wasn't sent, so it can be rejected.
type HealthSyncDayJSON struct {
	Day        string         `json:"day"`
	Steps      mo.Option[int] `json:"steps"`
	ActiveKcal mo.Option[int] `json:"activeKcal"`
}

// HealthSyncRequestJSON is what the Health Sync Shortcut sends.
type HealthSyncRequestJSON struct {
	Days []HealthSyncDayJSON `json:"days"`
}
