package utils

import coremodel "github.com/feriosch/nando-server/internal/core/model"

// EditableDays is how many Days before today can still be changed.
const EditableDays = 7

func InEditableWindow(day, today coremodel.Day) bool {
	return day <= today && day >= today.AddDays(-EditableDays)
}
