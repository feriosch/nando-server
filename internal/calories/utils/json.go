package utils

import (
	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
)

func ToEntryJSONs(entries []model.Entry) []model.EntryJSON {
	list := make([]model.EntryJSON, len(entries))
	for i, e := range entries {
		list[i] = model.EntryJSON{
			ID:             e.ID,
			Day:            e.Day,
			MealID:         mo.EmptyableToOption(e.MealID),
			Name:           e.Name,
			KcalPerServing: e.KcalPerServing,
			Servings:       e.Servings,
			Kcal:           e.Kcal(),
			LoggedAt:       e.LoggedAt.UTC().Format("2006-01-02T15:04:05Z"),
		}
	}
	return list
}
