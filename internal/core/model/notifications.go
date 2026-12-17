package model

import (
	"context"
	"time"
)

// Notification is a message Nando sends the Owner first (ADR 0008).
type Notification struct {
	ID    string // sent at most once; see NotificationID
	Title string
	Body  string
	Asks  bool // asks the area's Assistant for work
}

// NotificationID is such as "calories:evening-summary:2026-10-20". Weekly ones use the Monday.
func NotificationID(area, kind string, day Day) string {
	return area + ":" + kind + ":" + string(day)
}

// NotificationProvider is asked for its Notifications at every tick.
type NotificationProvider interface {
	// DueNotifications may repeat one. slot is the half hour, in the Owner Time Zone.
	DueNotifications(ctx context.Context, slot time.Time) ([]Notification, error)
}
