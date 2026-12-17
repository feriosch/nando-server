package utils

import (
	"regexp"
	"time"
)

var halfHour = regexp.MustCompile(`^([01][0-9]|2[0-3]):(00|30)$`)

// IsHalfHour reports whether s is "HH:MM" on the hour or half hour, the times a Notification can be sent at.
func IsHalfHour(s string) bool {
	return halfHour.MatchString(s)
}

// IsAt compares clockTime, "HH:MM", with t in its own location.
func IsAt(t time.Time, clockTime string) bool {
	return t.Format("15:04") == clockTime
}
