package model

import (
	"context"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// Entry keeps the name and kcal it was logged with, so changing its Meal never alters it.
type Entry struct {
	ID             string        `bson:"_id"`
	Day            coremodel.Day `bson:"day"`
	MealID         string        `bson:"mealId"` // "" for a one-off
	Name           string        `bson:"name"`
	KcalPerServing int           `bson:"kcalPerServing"`
	Servings       int           `bson:"servings"`
	LoggedAt       time.Time     `bson:"loggedAt"`
}

func (e Entry) Kcal() int {
	return e.KcalPerServing * e.Servings
}

// ConsumedCalories is None without entries: an Unlogged Day isn't 0 kcal.
func ConsumedCalories(entries []Entry) mo.Option[int] {
	if len(entries) == 0 {
		return mo.None[int]()
	}
	kcal := 0
	for _, e := range entries {
		kcal += e.Kcal()
	}
	return mo.Some(kcal)
}

type EntriesRepository interface {
	// Insert returns the Entry's new ID.
	Insert(ctx context.Context, entry Entry) mo.Result[string]
	// ListOnDay is in the order they were logged.
	ListOnDay(ctx context.Context, day coremodel.Day) mo.Result[[]Entry]
	Find(ctx context.Context, id string) mo.Result[Entry]
	// Update changes only the name, kcal per serving and Servings.
	Update(ctx context.Context, entry Entry) mo.Result[bool]
	Delete(ctx context.Context, id string) mo.Result[bool]
	// CountByMeal counts each Meal's Entries by its ID, leaving one-offs out. It includes both Days.
	CountByMeal(ctx context.Context, first, last coremodel.Day) mo.Result[map[string]int]
	// ConsumedByDay leaves Unlogged Days out. It includes both Days.
	ConsumedByDay(ctx context.Context, first, last coremodel.Day) mo.Result[map[coremodel.Day]int]
}

type EntryJSON struct {
	ID             string            `json:"id"`
	Day            coremodel.Day     `json:"day"`
	MealID         mo.Option[string] `json:"mealId"`
	Name           string            `json:"name"`
	KcalPerServing int               `json:"kcalPerServing"`
	Servings       int               `json:"servings"`
	Kcal           int               `json:"kcal"`
	LoggedAt       string            `json:"loggedAt"`
}

// EntryValues are what the Owner sets of an Entry.
type EntryValues struct {
	Name           string         `json:"name"`
	KcalPerServing mo.Option[int] `json:"kcalPerServing"`
	Servings       int            `json:"servings"`
}
