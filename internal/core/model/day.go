package model

import "time"

// Day is a date in the Owner Time Zone, as "YYYY-MM-DD". Days sort as strings.
type Day string

func DayOf(t time.Time, loc *time.Location) Day {
	return Day(t.In(loc).Format(time.DateOnly))
}

func ParseDay(s string) (Day, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return "", err
	}
	return Day(t.Format(time.DateOnly)), nil
}

// date is d's midnight in UTC, or the zero time if d isn't a valid date.
func (d Day) date() time.Time {
	t, _ := time.Parse(time.DateOnly, string(d))
	return t
}

func (d Day) AddDays(n int) Day {
	return Day(d.date().AddDate(0, 0, n).Format(time.DateOnly))
}

// Week returns the Monday that starts d's week.
func (d Day) Week() Day {
	sinceMonday := (int(d.date().Weekday()) + 6) % 7
	return d.AddDays(-sinceMonday)
}
