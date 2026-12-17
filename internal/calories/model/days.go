package model

import (
	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// Days have no collection: each is derived from its Entries, the Daily Limits and its activity.

type CaloriesJSON struct {
	Day              coremodel.Day   `json:"day"`
	ConsumedCalories mo.Option[int]  `json:"consumedCalories"`
	DailyLimit       mo.Option[int]  `json:"dailyLimit"`
	Remaining        mo.Option[int]  `json:"remaining"`
	OverLimit        mo.Option[bool] `json:"overLimit"`
}

// DayTotalsJSON is a Day in the history and on the Home Card.
type DayTotalsJSON struct {
	CaloriesJSON
	ActivityTotalsJSON
}

// DayJSON is the Day view.
type DayJSON struct {
	CaloriesJSON
	ActivityTotalsJSON
	Entries  []EntryJSON  `json:"entries"`
	Activity ActivityJSON `json:"activity"`
}
