package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
)

// SettingsService handles Music's settings. Only the Music Assistant changes
// them, through its Tools; the web app only reads them (ADR 0022).
type SettingsService struct {
	settings model.SettingsRepository
	spotify  model.SpotifyRepository
	core     coremodel.CoreService
}

// NewSettings returns the SettingsService.
func NewSettings(settings model.SettingsRepository, spotify model.SpotifyRepository, core coremodel.CoreService) *SettingsService {
	return &SettingsService{settings: settings, spotify: spotify, core: core}
}

// savedOrDefault returns the saved settings, or the defaults if none were saved.
func (s *SettingsService) savedOrDefault(ctx context.Context) (model.Settings, error) {
	settings, err := s.settings.Find(ctx)
	if errors.Is(err, coreutils.ErrNotFound) {
		return model.DefaultSettings(), nil
	}
	return settings, err
}

// Routes adds the web app's read of the settings, for Music's Settings
// Section, which only shows them: the Music Assistant changes them.
func (s *SettingsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/music/settings", s.getSettings)
}

func (s *SettingsService) getSettings(w http.ResponseWriter, r *http.Request) {
	answer, err := s.answer(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, answer)
}

// answer is the settings as the Tools and the web app answer with them.
func (s *SettingsService) answer(ctx context.Context) (model.SettingsAnswerJSON, error) {
	settings, err := s.savedOrDefault(ctx)
	if err != nil {
		return model.SettingsAnswerJSON{}, err
	}
	spotify, err := s.spotify.Find(ctx)
	return toAnswer(settings, spotify), err
}

// toAnswer is settings as the Tools and the web app answer with them, with
// how Nando stands with the Owner's Spotify, as spotify says.
func toAnswer(settings model.Settings, spotify model.Spotify) model.SettingsAnswerJSON {
	mixTargets := toMixTargetsJSON(settings.MixTargets)
	return model.SettingsAnswerJSON{
		SettingsJSON: model.SettingsJSON{
			LearningLimit: &settings.LearningLimit,
			MixTargets:    &mixTargets,
			TasteProfile:  &model.TasteProfileJSON{Text: &settings.TasteProfile.Text, UpdatedAt: settings.TasteProfile.UpdatedAt},
			SongHunt:      toSongHuntJSON(settings.SongHunt),
		},
		Spotify: toSpotifyJSON(spotify),
	}
}

// toSpotifyJSON is how Nando stands with the Owner's Spotify, as spotify
// says: never a token.
func toSpotifyJSON(spotify model.Spotify) model.SpotifyJSON {
	j := model.SpotifyJSON{Connected: spotify.Tokens != nil, ConnectedAt: spotify.ConnectedAt}
	if r := spotify.LastSync; r != nil {
		j.LastSync = toSyncRecordJSON(*r)
	}
	return j
}

// toMixTargetsJSON is m as the Tools answer it.
func toMixTargetsJSON(m model.MixTargets) model.MixTargetsJSON {
	l := m.Languages
	languages := map[string]int{"en": l.English, "ja": l.Japanese, "es": l.Spanish}
	return model.MixTargetsJSON{Languages: &languages, ClassicShare: &m.ClassicShare}
}

// toSongHuntJSON is when Nando asks for a Song Hunt, as the Tools and the
// web app answer it.
func toSongHuntJSON(h model.SongHuntTime) *model.SongHuntJSON {
	weekday := strings.ToLower(h.Weekday.String())
	return &model.SongHuntJSON{Enabled: &h.Enabled, Cadence: &h.Cadence, Weekday: &weekday, Time: &h.Time}
}

func toSyncRecordJSON(r model.SyncRecord) *model.SyncRecordJSON {
	return &model.SyncRecordJSON{At: r.At, OK: r.Error == "", Error: r.Error}
}

// Tools are what the SettingsService offers Connectors: reading and changing
// Music's settings.
func (s *SettingsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "music_get_settings",
		Description: "Music's settings: learningLimit, how many Songs at Learning hold back a Song Hunt; mixTargets, " +
			"the running shares Song Hunts aim for across the Songs the Owner kept, languages {en, ja, es} in whole " +
			"percentages adding up to 100 and classicShare, the Classic percentage (Trending is the rest); and " +
			"tasteProfile {text, updatedAt}, your summary of what the Owner likes and doesn't in music; and songHunt " +
			"{enabled, cadence, weekday, time}, when Nando asks you for a Song Hunt in the Music chat.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return s.answer(ctx)
		},
	}, {
		Name: "music_save_settings",
		Description: "Changes Music's settings. Only the fields given change, within mixTargets too: such as " +
			"mixTargets {classicShare: 60} alone. tasteProfile takes only its text, the whole new summary. songHunt is off " +
			"until the Owner asks you to turn it on. Answers the settings.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"learningLimit":{"type":"integer","description":"1 to 100."},` +
			`"mixTargets":{"type":"object","properties":{` +
			`"languages":{"type":"object","properties":{"en":{"type":"integer"},"ja":{"type":"integer"},"es":{"type":"integer"}},` +
			`"description":"Whole percentages adding up to 100; replaces all three, a language left out being 0."},` +
			`"classicShare":{"type":"integer","description":"The Classic percentage, 0 to 100; Trending is the rest."}}},` +
			`"tasteProfile":{"type":"object","properties":{"text":{"type":"string",` +
			`"description":"The whole new summary, at most 4000 characters; Nando sets updatedAt when it changes."}}},` +
			`"songHunt":{"type":"object","properties":{` +
			`"enabled":{"type":"boolean"},` +
			`"cadence":{"type":"string","enum":["weekly","fortnightly"],"description":"fortnightly skips the week after a finished Song Hunt."},` +
			`"weekday":{"type":"string","enum":["monday","tuesday","wednesday","thursday","friday","saturday","sunday"]},` +
			`"time":{"type":"string","description":"HH:MM on the hour or half hour, in the Owner Time Zone."}}}}}`),
		Handle: s.saveSettingsTool,
	}}
}

// The limits of the settings (ADR 0022).
const (
	minLearningLimit = 1
	maxLearningLimit = 100
	// maxTasteProfile is the most characters the Taste Profile's text holds.
	maxTasteProfile = 4000
)

// saveSettingsTool changes the settings fields given.
func (s *SettingsService) saveSettingsTool(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args model.SettingsJSON
	// A misplaced or misspelled field, such as classicShare outside
	// mixTargets, is refused rather than dropped while the rest saves.
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return nil, utils.Refusal{Message: fmt.Sprintf("%s isn't a setting: send learningLimit, mixTargets "+
				"{languages, classicShare}, tasteProfile {text} or songHunt {enabled, cadence, weekday, time}", field)}
		}
		return nil, utils.Refusal{Message: "send learningLimit as a whole number, mixTargets with languages as an object of " +
			"whole percentages by language and classicShare as a whole percentage, tasteProfile with its text, and songHunt with enabled as a boolean and cadence, weekday and time as text"}
	}
	if args.LearningLimit == nil && args.MixTargets == nil && args.TasteProfile == nil && args.SongHunt == nil {
		return nil, utils.Refusal{Message: "give learningLimit, mixTargets, tasteProfile, songHunt or several"}
	}
	settings, err := s.savedOrDefault(ctx)
	if err != nil {
		return nil, err
	}
	// Read before saving, so the answer can't fail once the save is done.
	spotify, err := s.spotify.Find(ctx)
	if err != nil {
		return nil, err
	}
	if l := args.LearningLimit; l != nil {
		if *l < minLearningLimit || *l > maxLearningLimit {
			return nil, utils.Refusal{Message: fmt.Sprintf("learningLimit must be %d to %d", minLearningLimit, maxLearningLimit)}
		}
		settings.LearningLimit = *l
	}
	if m := args.MixTargets; m != nil {
		if settings.MixTargets, err = changedMixTargets(settings.MixTargets, *m); err != nil {
			return nil, err
		}
	}
	if t := args.TasteProfile; t != nil {
		if t.Text == nil {
			return nil, utils.Refusal{Message: "tasteProfile must give its text; Nando sets updatedAt"}
		}
		text := strings.TrimSpace(*t.Text)
		if n := utf8.RuneCountInString(text); n > maxTasteProfile {
			return nil, utils.Refusal{Message: fmt.Sprintf("tasteProfile.text has %d characters: it holds at most %d", n, maxTasteProfile)}
		}
		if text != settings.TasteProfile.Text {
			// As MongoDB keeps it, so the answer reads as a later get does.
			now := s.core.Now().UTC().Truncate(time.Millisecond)
			settings.TasteProfile = model.TasteProfile{Text: text, UpdatedAt: &now}
		}
	}
	if h := args.SongHunt; h != nil {
		if settings.SongHunt, err = changedSongHunt(settings.SongHunt, *h); err != nil {
			return nil, err
		}
	}
	if err := s.settings.Save(ctx, settings); err != nil {
		return nil, err
	}
	return toAnswer(settings, spotify), nil
}

// changedMixTargets is m with the fields j gives, or a Refusal saying what's
// wrong with them.
func changedMixTargets(m model.MixTargets, j model.MixTargetsJSON) (model.MixTargets, error) {
	if j.Languages == nil && j.ClassicShare == nil {
		return m, utils.Refusal{Message: "mixTargets must give languages, classicShare or both"}
	}
	if j.Languages != nil {
		var languages model.Languages
		fields := map[string]*int{"en": &languages.English, "ja": &languages.Japanese, "es": &languages.Spanish}
		total := 0
		for code, share := range *j.Languages {
			field, ok := fields[code]
			if !ok {
				return m, utils.Refusal{Message: fmt.Sprintf("mixTargets.languages: %q isn't en, ja or es", code)}
			}
			if share < 0 || share > 100 {
				return m, utils.Refusal{Message: fmt.Sprintf("mixTargets.languages.%s must be a whole percentage, 0 to 100", code)}
			}
			*field = share
			total += share
		}
		if total != 100 {
			return m, utils.Refusal{Message: fmt.Sprintf("mixTargets.languages add up to %d: they must add up to 100", total)}
		}
		m.Languages = languages
	}
	if c := j.ClassicShare; c != nil {
		if *c < 0 || *c > 100 {
			return m, utils.Refusal{Message: "mixTargets.classicShare must be a whole percentage, 0 to 100"}
		}
		m.ClassicShare = *c
	}
	return m, nil
}

// changedSongHunt is h with the fields j gives, or a Refusal saying what's
// wrong with them.
func changedSongHunt(h model.SongHuntTime, j model.SongHuntJSON) (model.SongHuntTime, error) {
	if j.Enabled == nil && j.Cadence == nil && j.Weekday == nil && j.Time == nil {
		return h, utils.Refusal{Message: "songHunt must give enabled, cadence, weekday, time or several"}
	}
	if j.Enabled != nil {
		h.Enabled = *j.Enabled
	}
	if c := j.Cadence; c != nil {
		if *c != model.Weekly && *c != model.Fortnightly {
			return h, utils.Refusal{Message: fmt.Sprintf("songHunt.cadence must be weekly or fortnightly, not %q", *c)}
		}
		h.Cadence = *c
	}
	if w := j.Weekday; w != nil {
		day, ok := weekdays[*w]
		if !ok {
			return h, utils.Refusal{Message: fmt.Sprintf("songHunt.weekday must be a weekday in lower case, such as thursday, not %q", *w)}
		}
		h.Weekday = day
	}
	if t := j.Time; t != nil {
		if !coreutils.IsHalfHour(*t) {
			return h, utils.Refusal{Message: fmt.Sprintf("songHunt.time must be HH:MM on the hour or half hour, not %q", *t)}
		}
		h.Time = *t
	}
	return h, nil
}

// weekdays are the weekdays by their API names, such as "thursday".
var weekdays = func() map[string]time.Weekday {
	m := map[string]time.Weekday{}
	for d := time.Sunday; d <= time.Saturday; d++ {
		m[strings.ToLower(d.String())] = d
	}
	return m
}()
