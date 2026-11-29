package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
)

// SettingsService serves the Japanese Settings Section: how many new Cards
// each Deck shows per Review Day, and FSRS's desired retention (ADR 0018).
// The Owner writes them, like Core's settings.
type SettingsService struct {
	settings model.SettingsRepository
}

// NewSettings returns the SettingsService.
func NewSettings(settings model.SettingsRepository) *SettingsService {
	return &SettingsService{settings: settings}
}

// Routes adds the settings routes to mux, /api/japanese/settings.
func (s *SettingsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/settings", s.getSettings)
	mux.HandleFunc("PUT /api/japanese/settings", s.putSettings)
}

// The limits on what the Owner can set.
const (
	maxNewCards       = 50
	minRetention      = 0.70
	maxRetention      = 0.97
	newCardsRangeText = "a whole number from 0 to 50"
)

// SavedOrDefault returns the saved settings, or the defaults if none were saved.
func (s *SettingsService) SavedOrDefault(ctx context.Context) (model.Settings, error) {
	settings, err := s.settings.Find(ctx)
	if errors.Is(err, coreutils.ErrNotFound) {
		return model.DefaultSettings, nil
	}
	return settings, err
}

func (s *SettingsService) getSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.SavedOrDefault(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	recognition, production := float64(settings.NewCards.Recognition), float64(settings.NewCards.Production)
	coreutils.WriteJSON(w, http.StatusOK, model.SettingsJSON{
		NewCards:         &model.NewCardsJSON{Recognition: &recognition, Production: &production},
		DesiredRetention: &settings.DesiredRetention,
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
	if err := s.settings.Save(r.Context(), settings); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// settingsFrom is the settings body sends, or what is wrong with them.
func settingsFrom(body model.SettingsJSON) (model.Settings, string) {
	if body.NewCards == nil {
		return model.Settings{}, "newCards must be sent, with recognition and production"
	}
	recognition, ok := newCardLimit(body.NewCards.Recognition)
	if !ok {
		return model.Settings{}, "newCards.recognition must be " + newCardsRangeText
	}
	production, ok := newCardLimit(body.NewCards.Production)
	if !ok {
		return model.Settings{}, "newCards.production must be " + newCardsRangeText
	}
	retention := body.DesiredRetention
	if retention == nil || *retention < minRetention || *retention > maxRetention {
		return model.Settings{}, fmt.Sprintf("desiredRetention must be from %.2f to %.2f", minRetention, maxRetention)
	}
	return model.Settings{
		NewCards:         model.NewCards{Recognition: recognition, Production: production},
		DesiredRetention: *retention,
	}, ""
}

// newCardLimit is n as a Deck's new-card limit, if it is one.
func newCardLimit(n *float64) (int, bool) {
	if n == nil || *n != math.Trunc(*n) || *n < 0 || *n > maxNewCards {
		return 0, false
	}
	return int(*n), true
}
