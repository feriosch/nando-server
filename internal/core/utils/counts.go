package utils

import "fmt"

// Counted is n of thing, such as "1 Notification" or "2 Notifications".
func Counted(n int, thing string) string {
	if n == 1 {
		return "1 " + thing
	}
	return fmt.Sprintf("%d %ss", n, thing)
}
