package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

const notificationTitle = "Calories"

// NotificationsService is the Module's Notification provider, asked at every tick.
type NotificationsService struct {
	settings *SettingsService
	days     *DaysService
	activity *ActivityService
}

func NewNotifications(settings *SettingsService, days *DaysService, activity *ActivityService) *NotificationsService {
	return &NotificationsService{settings: settings, days: days, activity: activity}
}

const (
	// notSyncedAfter is how long without a Health Sync before the Owner is told.
	notSyncedAfter = 48 * time.Hour
	// notSyncedFor stays under the 30 days Core remembers what it sent, or a long gap would be told each month.
	notSyncedFor = 7 * 24 * time.Hour
)

// notSynced is named after the last Health Sync's Day, so it is sent once for each gap.
func (s *NotificationsService) notSynced(ctx context.Context, slot time.Time) mo.Result[mo.Option[coremodel.Notification]] {
	lastRes := s.activity.healthSyncs.LastSyncedAt(ctx)
	if lastRes.IsError() {
		if errors.Is(lastRes.Error(), coreutils.ErrNotFound) {
			return mo.Ok(mo.None[coremodel.Notification]())
		}
		return mo.Err[mo.Option[coremodel.Notification]](lastRes.Error())
	}
	last := lastRes.MustGet()
	if gap := slot.Sub(last); gap < notSyncedAfter || gap >= notSyncedAfter+notSyncedFor {
		return mo.Ok(mo.None[coremodel.Notification]())
	}
	last = last.In(slot.Location())
	return mo.Ok(mo.Some(notification("steps-not-synced", coremodel.DayOf(last, slot.Location()),
		"Steps haven't synced since "+last.Format("Mon, Jan 2"))))
}

// DueNotifications takes slot in the Owner Time Zone.
func (s *NotificationsService) DueNotifications(ctx context.Context, slot time.Time) ([]coremodel.Notification, error) {
	settingsRes := s.settings.savedOrDefault(ctx)
	if settingsRes.IsError() {
		return nil, settingsRes.Error()
	}
	settings := settingsRes.MustGet()
	day := coremodel.DayOf(slot, slot.Location())
	var due []coremodel.Notification
	if settings.WeighInReminder.DueAt(slot) {
		due = append(due, notification("weigh-in-reminder", day.Week(), "Time to log this week's weight"))
	}
	notSyncedRes := s.notSynced(ctx, slot)
	if notSyncedRes.IsError() {
		return nil, notSyncedRes.Error()
	}
	if notSynced, ok := notSyncedRes.MustGet().Get(); ok {
		due = append(due, notSynced)
	}
	reminderDue := settings.NoEntriesReminder.DueAt(slot)
	summaryDue := settings.EveningSummary.DueAt(slot)
	if !reminderDue && !summaryDue {
		return due, nil
	}
	eaten := s.days.dayCalories(ctx, day)
	if eaten.IsError() {
		return nil, eaten.Error()
	}
	calories := eaten.MustGet().calories
	// The evening summary of an Unlogged Day already says nothing was logged.
	if reminderDue && !summaryDue && calories.ConsumedCalories.IsAbsent() {
		due = append(due, notification("no-entries-reminder", day, "Nothing logged yet today"))
	}
	if summaryDue {
		activity := s.activity.dayActivity(ctx, day)
		if activity.IsError() {
			return nil, activity.Error()
		}
		due = append(due, notification("evening-summary", day, eveningSummaryBody(calories)+activityLine(activity.MustGet())))
	}
	return due, nil
}

// notification takes the week's Monday as day if it is weekly.
func notification(kind string, day coremodel.Day, body string) coremodel.Notification {
	return coremodel.Notification{
		ID:    coremodel.NotificationID("calories", kind, day),
		Title: notificationTitle,
		Body:  body,
	}
}

func eveningSummaryBody(d model.DayCalories) string {
	consumed, logged := d.ConsumedCalories.Get()
	if !logged {
		return "Nothing logged today"
	}
	limit, limited := d.DailyLimit.Get()
	if !limited {
		return fmt.Sprintf("Today: %d kcal", consumed)
	}
	return fmt.Sprintf("Today: %d / %d kcal", consumed, limit)
}

// activityLine starts with its line break, and is "" for a Day with nothing synced or logged.
func activityLine(a model.DayActivity) string {
	var parts []string
	if steps, ok := a.Steps().Get(); ok {
		parts = append(parts, fmt.Sprintf("%d steps", steps))
	}
	if burned, ok := a.BurnedCalories().Get(); ok {
		parts = append(parts, fmt.Sprintf("%d kcal burned (est.)", burned))
	}
	if len(parts) == 0 {
		return ""
	}
	return "\n" + strings.Join(parts, " · ")
}
