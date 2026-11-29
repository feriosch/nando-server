package utils

import "time"

// reviewDayStart is the hour, in the Owner Time Zone, a Review Day starts at.
const reviewDayStart = 4

// ReviewDay is the Review Day at now in loc, "YYYY-MM-DD", and when it ends:
// a Review Day runs from 04:00 to the next 04:00, so before 04:00 it is
// still the day before's (ADR 0018).
func ReviewDay(now time.Time, loc *time.Location) (day string, end time.Time) {
	local := now.In(loc)
	date := time.Date(local.Year(), local.Month(), local.Day(), reviewDayStart, 0, 0, 0, loc)
	if local.Before(date) {
		date = date.AddDate(0, 0, -1)
	}
	return date.Format(time.DateOnly), date.AddDate(0, 0, 1)
}
