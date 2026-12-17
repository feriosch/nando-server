package model

import (
	"context"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// DailyLimit is in force from the Day it was set until the next change.
type DailyLimit struct {
	EffectiveFrom coremodel.Day `bson:"_id"`
	Kcal          int           `bson:"kcal"`
}

// DailyLimits are every Daily Limit the Owner has set, oldest first.
type DailyLimits []DailyLimit

// On returns the kcal of the Daily Limit day had. The very first one also covers the Days before it.
func (limits DailyLimits) On(day coremodel.Day) mo.Option[int] {
	if len(limits) == 0 {
		return mo.None[int]()
	}
	kcal := limits[0].Kcal
	for _, limit := range limits[1:] {
		if limit.EffectiveFrom > day {
			break
		}
		kcal = limit.Kcal
	}
	return mo.Some(kcal)
}

// Latest is the Daily Limit in force now.
func (limits DailyLimits) Latest() mo.Option[DailyLimit] {
	if len(limits) == 0 {
		return mo.None[DailyLimit]()
	}
	return mo.Some(limits[len(limits)-1])
}

func (limits DailyLimits) Calories(day coremodel.Day, consumed mo.Option[int]) DayCalories {
	return DayCalories{Day: day, ConsumedCalories: consumed, DailyLimit: limits.On(day)}
}

// DayCalories is a Day's Consumed Calories against the Daily Limit it had.
type DayCalories struct {
	Day              coremodel.Day
	ConsumedCalories mo.Option[int] // None for an Unlogged Day, which isn't 0 kcal
	DailyLimit       mo.Option[int] // None if none was ever set
}

// Remaining is negative once over the Daily Limit.
func (d DayCalories) Remaining() mo.Option[int] {
	consumed, logged := d.ConsumedCalories.Get()
	limit, limited := d.DailyLimit.Get()
	if !logged || !limited {
		return mo.None[int]()
	}
	return mo.Some(limit - consumed)
}

// OverLimit is None for an Unlogged Day, which is never over or under. Reaching the Daily Limit isn't over.
func (d DayCalories) OverLimit() mo.Option[bool] {
	consumed, logged := d.ConsumedCalories.Get()
	if !logged {
		return mo.None[bool]()
	}
	limit, limited := d.DailyLimit.Get()
	return mo.Some(limited && consumed > limit)
}

type DailyLimitsRepository interface {
	// Save replaces any set the same Day.
	Save(ctx context.Context, limit DailyLimit) mo.Result[bool]
	// List is oldest first.
	List(ctx context.Context) mo.Result[DailyLimits]
}

type DailyLimitJSON struct {
	Kcal          int           `json:"kcal"`
	EffectiveFrom coremodel.Day `json:"effectiveFrom"`
}
