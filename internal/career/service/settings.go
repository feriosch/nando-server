package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/career/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// SettingsService serves the Career settings: whether the Owner is Looking, and the Gmail Career Sync.
type SettingsService struct {
	settings model.SettingsRepository
}

func NewSettings(settings model.SettingsRepository) *SettingsService {
	return &SettingsService{settings: settings}
}

func (s *SettingsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/career/settings", s.getSettings)
	mux.HandleFunc("PUT /api/career/settings", s.putSettings)
}

// Settings are the defaults until saved.
func (s *SettingsService) Settings(ctx context.Context) mo.Result[model.Settings] {
	settings, err := s.settings.Find(ctx).Get()
	if errors.Is(err, coreutils.ErrNotFound) {
		return mo.Ok(model.DefaultSettings)
	}
	if err != nil {
		return mo.Err[model.Settings](err)
	}
	if settings.GmailCareerSync.Time == "" {
		// Saved before the Gmail Career Sync existed.
		settings.GmailCareerSync = model.DefaultSettings.GmailCareerSync
	}
	return mo.Ok(settings)
}

func (s *SettingsService) getSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.Settings(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, model.SettingsJSON{
		Looking:         mo.Some(settings.Looking),
		GmailCareerSync: &model.GmailCareerSyncJSON{Enabled: settings.GmailCareerSync.Enabled, Time: settings.GmailCareerSync.Time},
	})
}

// putSettings keeps the saved Gmail Career Sync when the body leaves it out.
func (s *SettingsService) putSettings(w http.ResponseWriter, r *http.Request) {
	var j model.SettingsJSON
	if err := json.NewDecoder(r.Body).Decode(&j); err != nil {
		http.Error(w, "the body isn't settings", http.StatusBadRequest)
		return
	}
	looking, ok := j.Looking.Get()
	if !ok {
		http.Error(w, "looking must be true or false", http.StatusBadRequest)
		return
	}
	saved, err := s.Settings(r.Context()).Get()
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	sync := saved.GmailCareerSync
	if g := j.GmailCareerSync; g != nil {
		if !coreutils.IsHalfHour(g.Time) {
			http.Error(w, "gmailCareerSync.time must be HH:MM on the hour or half hour", http.StatusBadRequest)
			return
		}
		sync = model.GmailCareerSync{Enabled: g.Enabled, Time: g.Time}
	}
	if err := s.settings.Save(r.Context(), model.Settings{Looking: looking, GmailCareerSync: sync}).Error(); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *SettingsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_get_settings",
		Description: "Whether the Owner is Looking for a new role right now. " +
			"It sets the tone of every Suggested Reply. Only the Owner changes it, in Nando. " +
			"Answers {\"looking\": bool}.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getSettingsTool(ctx, arguments).Get()
		},
	}}
}

func (s *SettingsService) getSettingsTool(ctx context.Context, _ json.RawMessage) mo.Result[any] {
	settings, err := s.Settings(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](model.SettingsJSON{Looking: mo.Some(settings.Looking)})
}
