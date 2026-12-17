package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	// The Owner Time Zone mustn't depend on the image having a zone info database.
	_ "time/tzdata"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/samber/mo"
)

// SettingsService handles requests about the Owner's settings, and answers
// what other services and Modules need of them: the Owner Time Zone and Today.
type SettingsService struct {
	settings model.SettingsRepository
	now      func() time.Time
}

// NewSettings returns the SettingsService, with now as its clock.
func NewSettings(settings model.SettingsRepository, now func() time.Time) *SettingsService {
	return &SettingsService{settings: settings, now: now}
}

// Routes adds the settings routes to mux, under /api/settings.
func (s *SettingsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
}

// Settings returns the saved settings, or the defaults if none were saved.
func (s *SettingsService) Settings(ctx context.Context) mo.Result[model.Settings] {
	settingsRes := s.settings.Find(ctx)
	if settingsRes.IsError() {
		if errors.Is(settingsRes.Error(), utils.ErrNotFound) {
			return mo.Ok(model.DefaultSettings)
		}
		return mo.Err[model.Settings](settingsRes.Error())
	}
	settings := settingsRes.MustGet()
	if settings.GmailDigest.Time == "" {
		// Saved before the Gmail Digest existed: it is off, at its default time.
		settings.GmailDigest = model.DefaultSettings.GmailDigest
	}
	return mo.Ok(settings)
}

func toSettingsJSON(settings model.Settings) model.SettingsJSON {
	var height *int
	if settings.HeightCm != 0 {
		height = &settings.HeightCm
	}
	return model.SettingsJSON{
		TimeZone: settings.TimeZone,
		HeightCm: height,
		GmailDigest: &model.GmailDigestJSON{
			Enabled: settings.GmailDigest.Enabled,
			Time:    settings.GmailDigest.Time,
		},
	}
}

func (s *SettingsService) getSettings(w http.ResponseWriter, r *http.Request) {
	settings := s.Settings(r.Context())
	if settings.IsError() {
		utils.ServerError(w, settings.Error())
		return
	}
	utils.WriteJSON(w, http.StatusOK, toSettingsJSON(settings.MustGet()))
}

// fromSettingsJSON turns the settings the API was sent into Settings, or
// explains what's wrong with them. saved gives what j leaves out: the Gmail
// Digest, which a web app that doesn't know it yet doesn't send.
func fromSettingsJSON(j model.SettingsJSON, saved model.Settings) mo.Result[model.Settings] {
	// "" and "Local" load too, as UTC and the server's own zone.
	if _, err := time.LoadLocation(j.TimeZone); err != nil || j.TimeZone == "" || j.TimeZone == "Local" {
		return mo.Errf[model.Settings]("timeZone must be an IANA time zone such as Asia/Tokyo")
	}
	if j.HeightCm != nil && (*j.HeightCm < 1 || *j.HeightCm > 300) {
		return mo.Errf[model.Settings]("heightCm must be a whole number of cm from 1 to 300, or null")
	}
	digest := saved.GmailDigest
	if j.GmailDigest != nil {
		if !utils.IsHalfHour(j.GmailDigest.Time) {
			return mo.Errf[model.Settings]("gmailDigest.time must be HH:MM on the hour or half hour")
		}
		digest = model.GmailDigest{Enabled: j.GmailDigest.Enabled, Time: j.GmailDigest.Time}
	}
	settings := model.Settings{
		TimeZone:    j.TimeZone,
		GmailDigest: digest,
	}
	if j.HeightCm != nil {
		settings.HeightCm = *j.HeightCm
	}
	return mo.Ok(settings)
}

// putSettings replaces all of the settings, keeping the saved Gmail Digest
// when the body leaves it out.
func (s *SettingsService) putSettings(w http.ResponseWriter, r *http.Request) {
	var j model.SettingsJSON
	if err := json.NewDecoder(r.Body).Decode(&j); err != nil {
		http.Error(w, "the body isn't settings", http.StatusBadRequest)
		return
	}
	savedRes := s.Settings(r.Context())
	if savedRes.IsError() {
		utils.ServerError(w, savedRes.Error())
		return
	}
	settingsRes := fromSettingsJSON(j, savedRes.MustGet())
	if settingsRes.IsError() {
		http.Error(w, settingsRes.Error().Error(), http.StatusBadRequest)
		return
	}
	saveRes := s.settings.Save(r.Context(), settingsRes.MustGet())
	if saveRes.IsError() {
		utils.ServerError(w, saveRes.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// OwnerTimeZone is the time zone all of Nando's dates and clock times are in.
func (s *SettingsService) OwnerTimeZone(ctx context.Context) mo.Result[*time.Location] {
	settings := s.Settings(ctx)
	if settings.IsError() {
		return mo.Err[*time.Location](settings.Error())
	}
	timezone, err := time.LoadLocation(settings.MustGet().TimeZone)
	if err != nil {
		return mo.Err[*time.Location](err)
	}
	return mo.Ok(timezone)
}

// Today is the current Day in the Owner Time Zone.
func (s *SettingsService) Today(ctx context.Context) mo.Result[model.Day] {
	timezone := s.OwnerTimeZone(ctx)
	if timezone.IsError() {
		return mo.Err[model.Day](timezone.Error())
	}
	return mo.Ok(model.DayOf(s.now(), timezone.MustGet()))
}
