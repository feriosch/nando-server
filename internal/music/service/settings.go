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

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
)

// SettingsService: only the Music Assistant changes the settings, and the web app only reads them (ADR 0022).
type SettingsService struct {
	settings model.SettingsRepository
	spotify  model.SpotifyRepository
	core     coremodel.CoreService
}

func NewSettings(settings model.SettingsRepository, spotify model.SpotifyRepository, core coremodel.CoreService) *SettingsService {
	return &SettingsService{settings: settings, spotify: spotify, core: core}
}

func (s *SettingsService) savedOrDefault(ctx context.Context) mo.Result[model.Settings] {
	settings := s.settings.Find(ctx)
	if errors.Is(settings.Error(), coreutils.ErrNotFound) {
		return mo.Ok(model.DefaultSettings())
	}
	return settings
}

func (s *SettingsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/music/settings", s.getSettings)
}

func (s *SettingsService) getSettings(w http.ResponseWriter, r *http.Request) {
	answer := s.answer(r.Context())
	if answer.IsError() {
		coreutils.ServerError(w, answer.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, answer.MustGet())
}

func (s *SettingsService) answer(ctx context.Context) mo.Result[model.SettingsAnswerJSON] {
	settings := s.savedOrDefault(ctx)
	if settings.IsError() {
		return mo.Err[model.SettingsAnswerJSON](settings.Error())
	}
	spotify := s.spotify.Find(ctx)
	if spotify.IsError() {
		return mo.Err[model.SettingsAnswerJSON](spotify.Error())
	}
	return mo.Ok(toAnswer(settings.MustGet(), spotify.MustGet()))
}

func toAnswer(settings model.Settings, spotify model.Spotify) model.SettingsAnswerJSON {
	return model.SettingsAnswerJSON{
		SettingsJSON: model.SettingsJSON{
			LearningLimit: mo.Some(settings.LearningLimit),
			MixTargets:    mo.Some(toMixTargetsJSON(settings.MixTargets)),
			TasteProfile:  &model.TasteProfileJSON{Text: &settings.TasteProfile.Text, UpdatedAt: settings.TasteProfile.UpdatedAt},
			SongHunt:      mo.Some(toSongHuntJSON(settings.SongHunt)),
		},
		Spotify: toSpotifyJSON(spotify),
	}
}

// toSpotifyJSON never has a token.
func toSpotifyJSON(spotify model.Spotify) model.SpotifyJSON {
	j := model.SpotifyJSON{Connected: spotify.Tokens.IsPresent(), ConnectedAt: spotify.ConnectedAt}
	if r, ok := spotify.LastSync.Get(); ok {
		j.LastSync = toSyncRecordJSON(r)
	}
	return j
}

func toMixTargetsJSON(m model.MixTargets) model.MixTargetsJSON {
	l := m.Languages
	languages := map[string]int{"en": l.English, "ja": l.Japanese, "es": l.Spanish}
	return model.MixTargetsJSON{Languages: mo.Some(languages), ClassicShare: mo.Some(m.ClassicShare)}
}

func toSongHuntJSON(h model.SongHuntTime) model.SongHuntJSON {
	return model.SongHuntJSON{
		Enabled: mo.Some(h.Enabled), Cadence: mo.Some(h.Cadence),
		Weekday: mo.Some(strings.ToLower(h.Weekday.String())), Time: mo.Some(h.Time),
	}
}

func toSyncRecordJSON(r model.SyncRecord) *model.SyncRecordJSON {
	return &model.SyncRecordJSON{At: r.At, OK: r.Error == "", Error: r.Error}
}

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
			return s.answer(ctx).Get()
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
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveSettingsTool(ctx, arguments).Get()
		},
	}}
}

const (
	minLearningLimit = 1
	maxLearningLimit = 100
	maxTasteProfile  = 4000 // characters
)

// settingsArgs are what music_save_settings is sent. Its objects are pointers, as a mo.Option would let a misspelled
// field inside them through.
type settingsArgs struct {
	LearningLimit mo.Option[int]          `json:"learningLimit"`
	MixTargets    *model.MixTargetsJSON   `json:"mixTargets"`
	TasteProfile  *model.TasteProfileJSON `json:"tasteProfile"`
	SongHunt      *model.SongHuntJSON     `json:"songHunt"`
}

func (s *SettingsService) saveSettingsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args settingsArgs
	// A misplaced field, such as classicShare outside mixTargets, is refused rather than dropped.
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("%s isn't a setting: send learningLimit, mixTargets "+
				"{languages, classicShare}, tasteProfile {text} or songHunt {enabled, cadence, weekday, time}", field)})
		}
		return mo.Err[any](utils.Refusal{Message: "send learningLimit as a whole number, mixTargets with languages as an object of " +
			"whole percentages by language and classicShare as a whole percentage, tasteProfile with its text, and songHunt with enabled as a boolean and cadence, weekday and time as text"})
	}
	if args.LearningLimit.IsAbsent() && args.MixTargets == nil && args.TasteProfile == nil && args.SongHunt == nil {
		return mo.Err[any](utils.Refusal{Message: "give learningLimit, mixTargets, tasteProfile, songHunt or several"})
	}
	saved := s.savedOrDefault(ctx)
	if saved.IsError() {
		return mo.Err[any](saved.Error())
	}
	settings := saved.MustGet()
	// Read before saving, so the answer can't fail once the save is done.
	spotify := s.spotify.Find(ctx)
	if spotify.IsError() {
		return mo.Err[any](spotify.Error())
	}
	if l, ok := args.LearningLimit.Get(); ok {
		if l < minLearningLimit || l > maxLearningLimit {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("learningLimit must be %d to %d", minLearningLimit, maxLearningLimit)})
		}
		settings.LearningLimit = l
	}
	if m := args.MixTargets; m != nil {
		mix := changedMixTargets(settings.MixTargets, *m)
		if mix.IsError() {
			return mo.Err[any](mix.Error())
		}
		settings.MixTargets = mix.MustGet()
	}
	if t := args.TasteProfile; t != nil {
		if t.Text == nil {
			return mo.Err[any](utils.Refusal{Message: "tasteProfile must give its text; Nando sets updatedAt"})
		}
		text := strings.TrimSpace(*t.Text)
		if n := utf8.RuneCountInString(text); n > maxTasteProfile {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("tasteProfile.text has %d characters: it holds at most %d", n, maxTasteProfile)})
		}
		if text != settings.TasteProfile.Text {
			// As MongoDB keeps it, so the answer reads as a later get does.
			now := s.core.Now().UTC().Truncate(time.Millisecond)
			settings.TasteProfile = model.TasteProfile{Text: text, UpdatedAt: mo.Some(now)}
		}
	}
	if h := args.SongHunt; h != nil {
		hunt := changedSongHunt(settings.SongHunt, *h)
		if hunt.IsError() {
			return mo.Err[any](hunt.Error())
		}
		settings.SongHunt = hunt.MustGet()
	}
	if saved := s.settings.Save(ctx, settings); saved.IsError() {
		return mo.Err[any](saved.Error())
	}
	return mo.Ok[any](toAnswer(settings, spotify.MustGet()))
}

func changedMixTargets(m model.MixTargets, j model.MixTargetsJSON) mo.Result[model.MixTargets] {
	if j.Languages.IsAbsent() && j.ClassicShare.IsAbsent() {
		return mo.Err[model.MixTargets](utils.Refusal{Message: "mixTargets must give languages, classicShare or both"})
	}
	if shares, ok := j.Languages.Get(); ok {
		var languages model.Languages
		fields := map[string]*int{"en": &languages.English, "ja": &languages.Japanese, "es": &languages.Spanish}
		total := 0
		for code, share := range shares {
			field, ok := fields[code]
			if !ok {
				return mo.Err[model.MixTargets](utils.Refusal{Message: fmt.Sprintf("mixTargets.languages: %q isn't en, ja or es", code)})
			}
			if share < 0 || share > 100 {
				return mo.Err[model.MixTargets](utils.Refusal{Message: fmt.Sprintf("mixTargets.languages.%s must be a whole percentage, 0 to 100", code)})
			}
			*field = share
			total += share
		}
		if total != 100 {
			return mo.Err[model.MixTargets](utils.Refusal{Message: fmt.Sprintf("mixTargets.languages add up to %d: they must add up to 100", total)})
		}
		m.Languages = languages
	}
	if c, ok := j.ClassicShare.Get(); ok {
		if c < 0 || c > 100 {
			return mo.Err[model.MixTargets](utils.Refusal{Message: "mixTargets.classicShare must be a whole percentage, 0 to 100"})
		}
		m.ClassicShare = c
	}
	return mo.Ok(m)
}

func changedSongHunt(h model.SongHuntTime, j model.SongHuntJSON) mo.Result[model.SongHuntTime] {
	if j.Enabled.IsAbsent() && j.Cadence.IsAbsent() && j.Weekday.IsAbsent() && j.Time.IsAbsent() {
		return mo.Err[model.SongHuntTime](utils.Refusal{Message: "songHunt must give enabled, cadence, weekday, time or several"})
	}
	if e, ok := j.Enabled.Get(); ok {
		h.Enabled = e
	}
	if c, ok := j.Cadence.Get(); ok {
		if c != model.Weekly && c != model.Fortnightly {
			return mo.Err[model.SongHuntTime](utils.Refusal{Message: fmt.Sprintf("songHunt.cadence must be weekly or fortnightly, not %q", c)})
		}
		h.Cadence = c
	}
	if w, ok := j.Weekday.Get(); ok {
		day, ok := weekdays[w]
		if !ok {
			return mo.Err[model.SongHuntTime](utils.Refusal{Message: fmt.Sprintf("songHunt.weekday must be a weekday in lower case, such as thursday, not %q", w)})
		}
		h.Weekday = day
	}
	if t, ok := j.Time.Get(); ok {
		if !coreutils.IsHalfHour(t) {
			return mo.Err[model.SongHuntTime](utils.Refusal{Message: fmt.Sprintf("songHunt.time must be HH:MM on the hour or half hour, not %q", t)})
		}
		h.Time = t
	}
	return mo.Ok(h)
}

// weekdays are by their API names, such as "thursday".
var weekdays = func() map[string]time.Weekday {
	m := map[string]time.Weekday{}
	for d := time.Sunday; d <= time.Saturday; d++ {
		m[strings.ToLower(d.String())] = d
	}
	return m
}()
