package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// SettingsService is about when the Module's Notifications are sent.
type SettingsService struct {
	settings model.SettingsRepository
}

func NewSettings(settings model.SettingsRepository) *SettingsService {
	return &SettingsService{settings: settings}
}

func (s *SettingsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calories/settings", s.getSettings)
}

func (s *SettingsService) savedOrDefault(ctx context.Context) mo.Result[model.Settings] {
	settingsRes := s.settings.Find(ctx)
	if settingsRes.IsError() {
		if errors.Is(settingsRes.Error(), coreutils.ErrNotFound) {
			return mo.Ok(model.DefaultSettings)
		}
		return settingsRes
	}
	settings := settingsRes.MustGet()
	if settings.WeighInReminder.Time == "" {
		// Saved before the Weigh-in reminder moved here: it is off, at its default time.
		settings.WeighInReminder = model.DefaultSettings.WeighInReminder
	}
	return mo.Ok(settings)
}

func (s *SettingsService) getSettings(w http.ResponseWriter, r *http.Request) {
	settings := s.savedOrDefault(r.Context())
	if settings.IsError() {
		coreutils.ServerError(w, settings.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, toSettingsJSON(settings.MustGet()))
}

func toSettingsJSON(settings model.Settings) model.SettingsJSON {
	return model.SettingsJSON{
		NoEntriesReminder: mo.Some(toNotificationSettingJSON(settings.NoEntriesReminder)),
		EveningSummary:    mo.Some(toNotificationSettingJSON(settings.EveningSummary)),
		WeighInReminder: mo.Some(model.WeighInReminderJSON{
			Enabled: mo.Some(settings.WeighInReminder.Enabled),
			Weekday: strings.ToLower(settings.WeighInReminder.Weekday.String()),
			Time:    settings.WeighInReminder.Time,
		}),
	}
}

func toNotificationSettingJSON(setting model.NotificationSetting) model.NotificationSettingJSON {
	return model.NotificationSettingJSON{Enabled: mo.Some(setting.Enabled), Time: setting.Time}
}

func (s *SettingsService) Tools() []coremodel.Tool {
	setting := `{"type":"object","properties":{` +
		`"enabled":{"type":"boolean","description":"Whether it is sent."},` +
		`"time":{"type":"string","description":"When, HH:MM on the hour or half hour, in the Owner Time Zone."}}}`
	weekly := `{"type":"object","properties":{` +
		`"enabled":{"type":"boolean","description":"Whether it is sent."},` +
		`"weekday":{"type":"string","enum":["monday","tuesday","wednesday","thursday","friday","saturday","sunday"],` +
		`"description":"Which day of the week."},` +
		`"time":{"type":"string","description":"When, HH:MM on the hour or half hour, in the Owner Time Zone."}}}`
	return []coremodel.Tool{{
		Name: "calories_get_settings",
		Description: "When the Calories Notifications are sent: the no-Entries reminder (nothing logged yet today) and " +
			"the evening summary (how the Day went), each with enabled and time, and the weekly Weigh-in reminder, " +
			"with enabled, weekday and time.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return s.getSettingsTool(ctx).Get()
		},
	}, {
		Name: "calories_save_settings",
		Description: "Changes when the Calories Notifications are sent. Only the Notifications given change, and within " +
			"one, only the fields given: such as noEntriesReminder {time: \"13:30\"} alone. Answers the settings.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"noEntriesReminder":` + setting +
			`,"eveningSummary":` + setting + `,"weighInReminder":` + weekly + `}}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveSettingsTool(ctx, arguments).Get()
		},
	}}
}

func (s *SettingsService) getSettingsTool(ctx context.Context) mo.Result[any] {
	settings := s.savedOrDefault(ctx)
	if settings.IsError() {
		return mo.Err[any](settings.Error())
	}
	return mo.Ok[any](toSettingsJSON(settings.MustGet()))
}

func (s *SettingsService) saveSettingsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args model.SettingsJSON
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("noEntriesReminder and eveningSummary must each be {enabled, time}, and weighInReminder {enabled, weekday, time}"))
	}
	if args.NoEntriesReminder.IsAbsent() && args.EveningSummary.IsAbsent() && args.WeighInReminder.IsAbsent() {
		return mo.Err[any](errors.New("give noEntriesReminder, eveningSummary, weighInReminder or several"))
	}
	settingsRes := s.savedOrDefault(ctx)
	if settingsRes.IsError() {
		return mo.Err[any](settingsRes.Error())
	}
	settings := settingsRes.MustGet()
	noEntriesReminder := changed("noEntriesReminder", settings.NoEntriesReminder, args.NoEntriesReminder)
	if noEntriesReminder.IsError() {
		return mo.Err[any](noEntriesReminder.Error())
	}
	eveningSummary := changed("eveningSummary", settings.EveningSummary, args.EveningSummary)
	if eveningSummary.IsError() {
		return mo.Err[any](eveningSummary.Error())
	}
	weighInReminder := changedWeekly(settings.WeighInReminder, args.WeighInReminder)
	if weighInReminder.IsError() {
		return mo.Err[any](weighInReminder.Error())
	}
	settings.NoEntriesReminder = noEntriesReminder.MustGet()
	settings.EveningSummary = eveningSummary.MustGet()
	settings.WeighInReminder = weighInReminder.MustGet()
	saveRes := s.settings.Save(ctx, settings)
	if saveRes.IsError() {
		return mo.Err[any](saveRes.Error())
	}
	return mo.Ok[any](toSettingsJSON(settings))
}

// weekdays are by their API names, such as "monday".
var weekdays = func() map[string]time.Weekday {
	m := map[string]time.Weekday{}
	for d := time.Sunday; d <= time.Saturday; d++ {
		m[strings.ToLower(d.String())] = d
	}
	return m
}()

// changedWeekly is reminder with the fields that were sent.
func changedWeekly(reminder model.WeighInReminder, sent mo.Option[model.WeighInReminderJSON]) mo.Result[model.WeighInReminder] {
	j, ok := sent.Get()
	if !ok {
		return mo.Ok(reminder)
	}
	if j.Enabled.IsAbsent() && j.Weekday == "" && j.Time == "" {
		return mo.Errf[model.WeighInReminder]("weighInReminder must give enabled, weekday, time or several")
	}
	reminder.Enabled = j.Enabled.OrElse(reminder.Enabled)
	if j.Weekday != "" {
		weekday, ok := weekdays[j.Weekday]
		if !ok {
			return mo.Errf[model.WeighInReminder]("weighInReminder.weekday must be a weekday such as monday")
		}
		reminder.Weekday = weekday
	}
	if j.Time != "" {
		if !coreutils.IsHalfHour(j.Time) {
			return mo.Errf[model.WeighInReminder]("weighInReminder.time must be HH:MM on the hour or half hour")
		}
		reminder.Time = j.Time
	}
	return mo.Ok(reminder)
}

// changed is setting with the fields that were sent.
func changed(field string, setting model.NotificationSetting, sent mo.Option[model.NotificationSettingJSON]) mo.Result[model.NotificationSetting] {
	j, ok := sent.Get()
	if !ok {
		return mo.Ok(setting)
	}
	if j.Enabled.IsAbsent() && j.Time == "" {
		return mo.Errf[model.NotificationSetting]("%s must give enabled, time or both", field)
	}
	setting.Enabled = j.Enabled.OrElse(setting.Enabled)
	if j.Time != "" {
		if !coreutils.IsHalfHour(j.Time) {
			return mo.Errf[model.NotificationSetting]("%s.time must be HH:MM on the hour or half hour", field)
		}
		setting.Time = j.Time
	}
	return mo.Ok(setting)
}
