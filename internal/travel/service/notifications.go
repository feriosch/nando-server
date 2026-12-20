package service

import (
	"context"
	"time"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// notificationArea is the Travel Assistant's chat.
const notificationArea = "travel"

// NotificationsService asks for the Daily and the Weekly Fare Check (ADR 0013).
type NotificationsService struct {
	settings *SettingsService
	trips    model.TripsRepository
}

func NewNotifications(settings *SettingsService, trips model.TripsRepository) *NotificationsService {
	return &NotificationsService{settings: settings, trips: trips}
}

// DueNotifications asks for no daily check on the weekly one's weekday, as the weekly covers its work.
func (s *NotificationsService) DueNotifications(ctx context.Context, slot time.Time) ([]coremodel.Notification, error) {
	settings := s.settings.savedOrDefault(ctx)
	if settings.IsError() {
		return nil, settings.Error()
	}
	daily, weekly := settings.MustGet().DailyFareCheck, settings.MustGet().WeeklyFareCheck
	weeklyDay := weekly.Enabled && slot.Weekday() == weekly.Weekday
	var ask coremodel.Notification
	switch day := coremodel.DayOf(slot, slot.Location()); {
	case weeklyDay && coreutils.IsAt(slot, weekly.Time):
		ask = coremodel.Notification{
			// Once a week, by its Monday, even if the weekday changes midweek.
			ID:    coremodel.NotificationID(notificationArea, "weekly-fare-check", day.Week()),
			Title: "✈️ Weekly Fare Check",
			Body:  "Searching every Trip's whole window…",
			Asks:  true,
		}
	case daily.Enabled && !weeklyDay && coreutils.IsAt(slot, daily.Time):
		ask = coremodel.Notification{
			ID:    coremodel.NotificationID(notificationArea, "daily-fare-check", day),
			Title: "✈️ Daily Fare Check",
			Body:  "Checking new Price Alerts and fares…",
			Asks:  true,
		}
	default:
		return nil, nil
	}
	watching := s.trips.List(ctx, []model.Status{model.Watching})
	if watching.IsError() || len(watching.MustGet()) == 0 {
		return nil, watching.Error()
	}
	return []coremodel.Notification{ask}, nil
}
