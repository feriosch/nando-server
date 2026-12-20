package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/samber/mo"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
)

// SettingsService serves the Japanese Settings Section (ADR 0018). The Owner writes them, like Core's settings.
type SettingsService struct {
	settings model.SettingsRepository
}

func NewSettings(settings model.SettingsRepository) *SettingsService {
	return &SettingsService{settings: settings}
}

func (s *SettingsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/settings", s.getSettings)
	mux.HandleFunc("PUT /api/japanese/settings", s.putSettings)
}

const (
	maxNewCards       = 50
	minRetention      = 0.70
	maxRetention      = 0.97
	newCardsRangeText = "a whole number from 0 to 50"
)

func (s *SettingsService) SavedOrDefault(ctx context.Context) mo.Result[model.Settings] {
	settings := s.settings.Find(ctx)
	if settings.IsError() && errors.Is(settings.Error(), coreutils.ErrNotFound) {
		return mo.Ok(model.DefaultSettings)
	}
	return settings
}

func (s *SettingsService) getSettings(w http.ResponseWriter, r *http.Request) {
	settingsRes := s.SavedOrDefault(r.Context())
	if settingsRes.IsError() {
		coreutils.ServerError(w, settingsRes.Error())
		return
	}
	settings := settingsRes.MustGet()
	recognition, production := float64(settings.NewCards.Recognition), float64(settings.NewCards.Production)
	coreutils.WriteJSON(w, http.StatusOK, model.SettingsJSON{
		NewCards:         mo.Some(model.NewCardsJSON{Recognition: mo.Some(recognition), Production: mo.Some(production)}),
		DesiredRetention: mo.Some(settings.DesiredRetention),
	})
}

func (s *SettingsService) putSettings(w http.ResponseWriter, r *http.Request) {
	var body model.SettingsJSON
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "the body isn't the Japanese settings", http.StatusBadRequest)
		return
	}
	settings, problem := settingsFrom(body)
	if problem != "" {
		http.Error(w, problem, http.StatusBadRequest)
		return
	}
	saveRes := s.settings.Save(r.Context(), settings)
	if saveRes.IsError() {
		coreutils.ServerError(w, saveRes.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// settingsFrom is the settings body sends, or what is wrong with them.
func settingsFrom(body model.SettingsJSON) (model.Settings, string) {
	newCards, ok := body.NewCards.Get()
	if !ok {
		return model.Settings{}, "newCards must be sent, with recognition and production"
	}
	recognition, ok := newCardLimit(newCards.Recognition)
	if !ok {
		return model.Settings{}, "newCards.recognition must be " + newCardsRangeText
	}
	production, ok := newCardLimit(newCards.Production)
	if !ok {
		return model.Settings{}, "newCards.production must be " + newCardsRangeText
	}
	retention, ok := body.DesiredRetention.Get()
	if !ok || retention < minRetention || retention > maxRetention {
		return model.Settings{}, fmt.Sprintf("desiredRetention must be from %.2f to %.2f", minRetention, maxRetention)
	}
	return model.Settings{
		NewCards:         model.NewCards{Recognition: recognition, Production: production},
		DesiredRetention: retention,
	}, ""
}

func newCardLimit(n mo.Option[float64]) (int, bool) {
	v, ok := n.Get()
	if !ok || v != math.Trunc(v) || v < 0 || v > maxNewCards {
		return 0, false
	}
	return int(v), true
}
