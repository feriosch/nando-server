package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// SettingsService is written only by the Travel Assistant, through its Tools.
type SettingsService struct {
	settings model.SettingsRepository
}

func NewSettings(settings model.SettingsRepository) *SettingsService {
	return &SettingsService{settings: settings}
}

func (s *SettingsService) savedOrDefault(ctx context.Context) mo.Result[model.Settings] {
	found := s.settings.Find(ctx)
	if errors.Is(found.Error(), coreutils.ErrNotFound) {
		return mo.Ok(model.DefaultSettings())
	}
	if found.IsError() {
		return found
	}
	settings := found.MustGet()
	// Saved before Fare Checks were asked for: both are off, at their default times.
	if settings.DailyFareCheck.Time == "" {
		settings.DailyFareCheck = model.DefaultSettings().DailyFareCheck
		settings.WeeklyFareCheck = model.DefaultSettings().WeeklyFareCheck
	}
	// Saved before the Weekly Review (ADR 0017).
	if settings.Companion.WeeklyReview.Time == "" {
		settings.Companion.WeeklyReview = model.DefaultWeeklyReview
	}
	return mo.Ok(settings)
}

func toSettingsJSON(settings model.Settings) model.SettingsJSON {
	c := settings.Companion
	weekdays := make([]string, len(c.WorkWeekdays))
	for i, d := range c.WorkWeekdays {
		weekdays[i] = strings.ToLower(d.String())
	}
	return model.SettingsJSON{
		Home: mo.Some(settings.Home),
		Companion: &model.CompanionJSON{
			Name:             &c.Name,
			Calendars:        &c.Calendars,
			WorkWeekdays:     mo.Some(weekdays),
			HolidayCalendar:  &c.HolidayCalendar,
			UsualLeaveDays:   mo.Some(c.UsualLeaveDays),
			RemoteDaysAbroad: mo.Some(c.RemoteDaysAbroad),
			Email:            &c.Email,
			SharedCalendar:   &c.SharedCalendar,
			DocsLanguage:     mo.Some(c.DocsLanguage),
			WeeklyReview:     mo.Some(model.WeeklyReviewJSON{Time: mo.Some(c.WeeklyReview.Time), Minutes: mo.Some(c.WeeklyReview.Minutes)}),
		},
		SerpAPIMonthlyLimit: mo.Some(settings.SerpAPIMonthlyLimit),
		DailyFareCheck:      mo.Some(model.FareCheckTimeJSON{Enabled: mo.Some(settings.DailyFareCheck.Enabled), Time: mo.Some(settings.DailyFareCheck.Time)}),
		WeeklyFareCheck: mo.Some(model.WeeklyFareCheckTimeJSON{
			Enabled: mo.Some(settings.WeeklyFareCheck.Enabled),
			Weekday: mo.Some(strings.ToLower(settings.WeeklyFareCheck.Weekday.String())),
			Time:    mo.Some(settings.WeeklyFareCheck.Time),
		}),
	}
}

func (s *SettingsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "travel_get_settings",
		Description: "Travel's settings: home, the airport or city codes Trips leave from by default; companion, who " +
			"travels with the Owner (name, their Google Calendar IDs, workWeekdays, the holidayCalendar of public " +
			"holidays they have off, usualLeaveDays for one trip, remoteDaysAbroad, at most 2, and for sharing a Trip with " +
			"them: their email, the sharedCalendar the two share, the docsLanguage their Docs give first, and the " +
			"weeklyReview {time, minutes}); and " +
			"serpApiMonthlyLimit, the most Price Verdicts a month; and when Nando asks for the dailyFareCheck {enabled, time} and the weeklyFareCheck {enabled, weekday, time}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			settings := s.savedOrDefault(ctx)
			if settings.IsError() {
				return nil, settings.Error()
			}
			return toSettingsJSON(settings.MustGet()), nil
		},
	}, {
		Name: "travel_save_settings",
		Description: "Changes Travel's settings. Only the fields given change, within companion too: such as " +
			"companion {remoteDaysAbroad: 1} alone. An empty companion name means there is no Companion. Answers the settings.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"home":{"type":"array","items":{"type":"string"},"description":"Airport or city codes, such as the 3 letters of an IATA code."},` +
			`"companion":{"type":"object","properties":{` +
			`"name":{"type":"string"},` +
			`"calendars":{"type":"array","items":{"type":"string"},"description":"Their Google Calendar IDs."},` +
			`"workWeekdays":{"type":"array","items":{"type":"string","enum":["monday","tuesday","wednesday","thursday","friday","saturday","sunday"]}},` +
			`"holidayCalendar":{"type":"string","description":"The Google Calendar ID of the public holidays they have off."},` +
			`"usualLeaveDays":{"type":"integer","description":"Days off one trip may usually take, 0 to 30."},` +
			`"remoteDaysAbroad":{"type":"integer","description":"Workdays they may work from the destination, 0 to 2."},` +
			`"email":{"type":"string","description":"Their Google account's email, which a sharing Trip's folder is shared with; empty clears it."},` +
			`"sharedCalendar":{"type":"string","description":"The Google Calendar ID of the calendar the Owner and they share."},` +
			`"docsLanguage":{"type":"string","description":"A BCP 47 tag, such as ja: the language Docs give first, before English; empty for English only."},` +
			`"weeklyReview":{"type":"object","properties":{"time":{"type":"string","description":"HH:MM on the hour or half hour, in the Owner Time Zone."},` +
			`"minutes":{"type":"integer","description":"15 to 180."}}}}},` +
			`"serpApiMonthlyLimit":{"type":"integer","description":"The most Price Verdicts a month, 0 to 10000."},` +
			`"dailyFareCheck":{"type":"object","properties":{"enabled":{"type":"boolean"},"time":{"type":"string","description":"HH:MM on the hour or half hour, in the Owner Time Zone: after the Gmail Digest's."}}},` +
			`"weeklyFareCheck":{"type":"object","properties":{"enabled":{"type":"boolean"},` +
			`"weekday":{"type":"string","enum":["monday","tuesday","wednesday","thursday","friday","saturday","sunday"]},` +
			`"time":{"type":"string","description":"HH:MM on the hour or half hour, in the Owner Time Zone."}}}}}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveSettingsTool(ctx, arguments).Get()
		},
	}}
}

func (s *SettingsService) saveSettingsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args model.SettingsJSON
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("send home as a list of codes, companion as an object, serpApiMonthlyLimit as a number, " +
			"and dailyFareCheck and weeklyFareCheck as objects"))
	}
	if args.Home.IsAbsent() && args.Companion == nil && args.SerpAPIMonthlyLimit.IsAbsent() && args.DailyFareCheck.IsAbsent() && args.WeeklyFareCheck.IsAbsent() {
		return mo.Err[any](errors.New("give home, companion, serpApiMonthlyLimit, dailyFareCheck, weeklyFareCheck or several"))
	}
	saved := s.savedOrDefault(ctx)
	if saved.IsError() {
		return mo.Err[any](saved.Error())
	}
	settings := saved.MustGet()
	if home, ok := args.Home.Get(); ok {
		if err := checkCodes("home", home); err != nil {
			return mo.Err[any](err)
		}
		settings.Home = home
	}
	if args.Companion != nil {
		companion, err := changedCompanion(settings.Companion, *args.Companion)
		if err != nil {
			return mo.Err[any](err)
		}
		settings.Companion = companion
	}
	if l, ok := args.SerpAPIMonthlyLimit.Get(); ok {
		if l < 0 || l > maxSerpAPIMonthlyLimit {
			return mo.Err[any](fmt.Errorf("serpApiMonthlyLimit must be 0 to %d", maxSerpAPIMonthlyLimit))
		}
		settings.SerpAPIMonthlyLimit = l
	}
	if d, ok := args.DailyFareCheck.Get(); ok {
		if d.Enabled.IsAbsent() && d.Time.IsAbsent() {
			return mo.Err[any](errors.New("dailyFareCheck must give enabled, time or both"))
		}
		if enabled, ok := d.Enabled.Get(); ok {
			settings.DailyFareCheck.Enabled = enabled
		}
		if t, ok := d.Time.Get(); ok {
			if !coreutils.IsHalfHour(t) {
				return mo.Err[any](errors.New("dailyFareCheck.time must be HH:MM on the hour or half hour"))
			}
			settings.DailyFareCheck.Time = t
		}
	}
	if w, ok := args.WeeklyFareCheck.Get(); ok {
		if w.Enabled.IsAbsent() && w.Weekday.IsAbsent() && w.Time.IsAbsent() {
			return mo.Err[any](errors.New("weeklyFareCheck must give enabled, weekday, time or several"))
		}
		if enabled, ok := w.Enabled.Get(); ok {
			settings.WeeklyFareCheck.Enabled = enabled
		}
		if name, ok := w.Weekday.Get(); ok {
			day, ok := weekdays[name]
			if !ok {
				return mo.Err[any](errors.New("weeklyFareCheck.weekday must be a weekday such as sunday"))
			}
			settings.WeeklyFareCheck.Weekday = day
		}
		if t, ok := w.Time.Get(); ok {
			if !coreutils.IsHalfHour(t) {
				return mo.Err[any](errors.New("weeklyFareCheck.time must be HH:MM on the hour or half hour"))
			}
			settings.WeeklyFareCheck.Time = t
		}
	}
	if saved := s.settings.Save(ctx, settings); saved.IsError() {
		return mo.Err[any](saved.Error())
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

// maxSerpAPIMonthlyLimit is well above any SerpApi plan the Owner would pay for.
const maxSerpAPIMonthlyLimit = 10000

const maxUsualLeaveDays = 30

func changedCompanion(c model.Companion, j model.CompanionJSON) (model.Companion, error) {
	if j.Name == nil && j.Calendars == nil && j.WorkWeekdays.IsAbsent() && j.HolidayCalendar == nil && j.UsualLeaveDays.IsAbsent() &&
		j.RemoteDaysAbroad.IsAbsent() && j.Email == nil && j.SharedCalendar == nil && j.DocsLanguage.IsAbsent() && j.WeeklyReview.IsAbsent() {
		return c, errors.New("companion must give name, calendars, workWeekdays, holidayCalendar, usualLeaveDays, " +
			"remoteDaysAbroad, email, sharedCalendar, docsLanguage, weeklyReview or several")
	}
	if j.Name != nil {
		c.Name = strings.TrimSpace(*j.Name)
	}
	if j.Calendars != nil {
		calendars := make([]string, len(*j.Calendars))
		for i, id := range *j.Calendars {
			if calendars[i] = strings.TrimSpace(id); calendars[i] == "" {
				return c, errors.New("companion.calendars must be Google Calendar IDs, none empty")
			}
		}
		c.Calendars = calendars
	}
	if names, ok := j.WorkWeekdays.Get(); ok {
		days := make([]time.Weekday, 0, len(names))
		for _, name := range names {
			day, ok := weekdays[name]
			if !ok {
				return c, fmt.Errorf("companion.workWeekdays: %q isn't a weekday such as monday", name)
			}
			if slices.Contains(days, day) {
				return c, fmt.Errorf("companion.workWeekdays has %s twice", name)
			}
			days = append(days, day)
		}
		c.WorkWeekdays = days
	}
	if j.HolidayCalendar != nil {
		c.HolidayCalendar = strings.TrimSpace(*j.HolidayCalendar)
	}
	if days, ok := j.UsualLeaveDays.Get(); ok {
		if days < 0 || days > maxUsualLeaveDays {
			return c, fmt.Errorf("companion.usualLeaveDays must be 0 to %d", maxUsualLeaveDays)
		}
		c.UsualLeaveDays = days
	}
	if days, ok := j.RemoteDaysAbroad.Get(); ok {
		if days < 0 || days > model.MaxRemoteDaysAbroad {
			return c, fmt.Errorf("companion.remoteDaysAbroad must be 0 to %d", model.MaxRemoteDaysAbroad)
		}
		c.RemoteDaysAbroad = days
	}
	return changedSharing(c, j)
}

const (
	minReviewMinutes = 15
	maxReviewMinutes = 180
)

// languageTag is BCP 47, such as ja or pt-BR.
var languageTag = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// changedSharing sets the fields for sharing a Trip (ADR 0017).
func changedSharing(c model.Companion, j model.CompanionJSON) (model.Companion, error) {
	if j.Email != nil {
		email := strings.TrimSpace(*j.Email)
		if address, err := mail.ParseAddress(email); email != "" && (err != nil || address.Address != email) {
			return c, errors.New("companion.email must be an email address, such as name@example.com, or empty")
		}
		c.Email = email
	}
	if j.SharedCalendar != nil {
		c.SharedCalendar = strings.TrimSpace(*j.SharedCalendar)
	}
	if sent, ok := j.DocsLanguage.Get(); ok {
		tag := strings.TrimSpace(sent)
		if tag != "" && !languageTag.MatchString(tag) {
			return c, errors.New("companion.docsLanguage must be a BCP 47 language tag, such as ja, or empty for English only")
		}
		if tag == "en" || strings.HasPrefix(tag, "en-") {
			return c, errors.New("companion.docsLanguage is the language given before English, which the Docs always have: leave it empty for English only")
		}
		c.DocsLanguage = tag
	}
	if r, ok := j.WeeklyReview.Get(); ok {
		if r.Time.IsAbsent() && r.Minutes.IsAbsent() {
			return c, errors.New("companion.weeklyReview must give time, minutes or both")
		}
		if t, ok := r.Time.Get(); ok {
			if !coreutils.IsHalfHour(t) {
				return c, errors.New("companion.weeklyReview.time must be HH:MM on the hour or half hour")
			}
			c.WeeklyReview.Time = t
		}
		if minutes, ok := r.Minutes.Get(); ok {
			if minutes < minReviewMinutes || minutes > maxReviewMinutes {
				return c, fmt.Errorf("companion.weeklyReview.minutes must be %d to %d", minReviewMinutes, maxReviewMinutes)
			}
			c.WeeklyReview.Minutes = minutes
		}
	}
	return c, nil
}

// checkCodes takes airport or city codes of 3 capital letters, none twice.
func checkCodes(field string, codes []string) error {
	for i, code := range codes {
		if len(code) != 3 || strings.ToUpper(code) != code || strings.ContainsFunc(code, func(r rune) bool { return r < 'A' || r > 'Z' }) {
			return fmt.Errorf("%s: %q isn't a code of 3 capital letters, such as an IATA airport or city code", field, code)
		}
		if slices.Contains(codes[:i], code) {
			return fmt.Errorf("%s has %s twice", field, code)
		}
	}
	return nil
}
