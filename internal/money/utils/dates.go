package utils

import "time"

// A month is "2026-01", a Day "2026-01-31".
const (
	MonthLayout = "2006-01"
	DayLayout   = "2006-01-02"
)

func IsMonth(s string) bool {
	_, err := time.Parse(MonthLayout, s)
	return err == nil
}

func IsDay(s string) bool {
	_, err := time.Parse(DayLayout, s)
	return err == nil
}

func MonthOf(day string) string {
	return day[:len(MonthLayout)]
}

func LastDay(month string) string {
	first, _ := time.Parse(MonthLayout, month)
	return first.AddDate(0, 1, -1).Format(DayLayout)
}

// AddDays takes a negative n for before.
func AddDays(day string, n int) string {
	d, _ := time.Parse(DayLayout, day)
	return d.AddDate(0, 0, n).Format(DayLayout)
}

func AddMonths(month string, n int) string {
	m, _ := time.Parse(MonthLayout, month)
	return m.AddDate(0, n, 0).Format(MonthLayout)
}
