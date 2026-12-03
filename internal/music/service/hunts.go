package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
)

// notificationArea is the area of Music's Notifications, which Core sends in
// the Music Assistant's chat.
const notificationArea = "music"

// HuntsService handles Song Hunts: Nando asks the Music Assistant for one with
// a Notification that asks for work, and each Hunt the Assistant runs leaves
// a record (ADR 0022).
type HuntsService struct {
	hunts    model.HuntsRepository
	settings *SettingsService
	songs    model.SongsRepository
	core     coremodel.CoreService
}

// NewHunts returns the HuntsService.
func NewHunts(hunts model.HuntsRepository, settings *SettingsService, songs model.SongsRepository, core coremodel.CoreService) *HuntsService {
	return &HuntsService{hunts: hunts, settings: settings, songs: songs, core: core}
}

// DueNotifications asks for a Song Hunt at slot, if it is the Song Hunt's
// weekday and time and nothing holds it back.
func (s *HuntsService) DueNotifications(ctx context.Context, slot time.Time) ([]coremodel.Notification, error) {
	settings, err := s.settings.savedOrDefault(ctx)
	if err != nil {
		return nil, err
	}
	h := settings.SongHunt
	if !h.Enabled || slot.Weekday() != h.Weekday || !coreutils.IsAt(slot, h.Time) {
		return nil, nil
	}
	if asks, err := s.asksAt(ctx, settings, slot); err != nil || !asks {
		return nil, err
	}
	day := coremodel.DayOf(slot, slot.Location())
	return []coremodel.Notification{{
		// Once a week, by its Monday, even if the weekday changes midweek.
		ID:    coremodel.NotificationID(notificationArea, "song-hunt", day.Week()),
		Title: "🎤 Song Hunt",
		Body:  "Finding new Songs for you to learn…",
		Asks:  true,
	}}, nil
}

// fortnight is how recently a Song Hunt finished holds back a fortnightly
// ask: one finished in the 13 days before it.
const fortnight = 13 * 24 * time.Hour

// asksAt reports whether nothing holds back the ask for a Song Hunt at slot,
// the Song Hunt's weekday and time: neither a fortnightly cadence with a Hunt
// finished in the 13 days before, nor Songs at Learning at 1.5 times the
// Learning Limit or more, rounded up.
func (s *HuntsService) asksAt(ctx context.Context, settings model.Settings, slot time.Time) (bool, error) {
	if !settings.SongHunt.Enabled {
		return false, nil
	}
	counts, err := s.songs.CountByProgress(ctx)
	if err != nil {
		return false, err
	}
	// 1.5 times the limit, rounded up.
	if counts[model.Learning] >= (3*settings.LearningLimit+1)/2 {
		return false, nil
	}
	if settings.SongHunt.Cadence != model.Fortnightly {
		return true, nil
	}
	last, err := s.hunts.LastFinished(ctx, false)
	if errors.Is(err, coreutils.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return !last.FinishedAt.After(slot.Add(-fortnight)), nil
}

// nextAsk is when the next ask for a Song Hunt after now comes, by the rules
// DueNotifications follows as things stand, or nil if none comes.
func (s *HuntsService) nextAsk(ctx context.Context) (*time.Time, error) {
	settings, err := s.settings.savedOrDefault(ctx)
	if err != nil || !settings.SongHunt.Enabled {
		return nil, err
	}
	loc, err := s.core.OwnerTimeZone(ctx)
	if err != nil {
		return nil, err
	}
	h := settings.SongHunt
	clock, err := time.Parse("15:04", h.Time)
	if err != nil {
		return nil, fmt.Errorf("songHunt.time %q: %w", h.Time, err)
	}
	now := s.core.Now().In(loc)
	slot := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
	for slot.Weekday() != h.Weekday || !slot.After(now) {
		slot = slot.AddDate(0, 0, 1)
	}
	// A fortnightly ask is held back by a Hunt finished in the 13 days
	// before it: as the Hunt finished before now, at most the next two
	// slots are, so the third is asked for unless Learning holds it back.
	for range 3 {
		asks, err := s.asksAt(ctx, settings, slot)
		if err != nil {
			return nil, err
		}
		if asks {
			at := slot.UTC()
			return &at, nil
		}
		if h.Cadence != model.Fortnightly {
			return nil, nil
		}
		slot = slot.AddDate(0, 0, 7)
	}
	return nil, nil
}

// Tools are what the HuntsService offers Connectors: starting, finishing and
// reading Song Hunts.
func (s *HuntsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "music_start_hunt",
		Description: "Starts a Song Hunt of kind scheduled (Nando's 🎤 Song Hunt ask) or asked (the Owner asked for one in the chat). " +
			"Answers its id, for music_add_song's huntId and music_finish_hunt; plan, how many Songs to bring (min to max) and " +
			"whether only Classics for the both Crowd (onlyBothClassics); starter, whether it is the Starter Hunt; lastFinished, " +
			"the last finished Hunt's record or null; learning and learningLimit; mix, the Mix Targets and the kept Songs " +
			"(Learning, Chorus or Full) by language and kind; tasteProfile; and otherSkips, the Songs Skipped as other never " +
			"asked about, to ask the Owner about in the Hunt's message.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","enum":["scheduled","asked"]}},"required":["kind"]}`),
		Handle:      s.startHuntTool,
	}, {
		Name: "music_finish_hunt",
		Description: "Finishes the Song Hunt id, with a short summary, any errors, and askedOther: the ids of the Songs " +
			"Skipped as other that you asked the Owner about, which are never asked about again. A Hunt finishes once. Answers the Hunt.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"summary":{"type":"string"},` +
			`"errors":{"type":"array","items":{"type":"string"}},"askedOther":{"type":"array","items":{"type":"string"}}},` +
			`"required":["id","summary"]}`),
		Handle: s.finishHuntTool,
	}, {
		Name:        "music_list_hunts",
		Description: "The latest Song Hunts' records, newest first, as {hunts: [...]}: at most limit, 1 to 50, 10 by default.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","description":"1 to 50; 10 by default."}}}`),
		ReadOnly:    true,
		Handle:      s.listHuntsTool,
	}}
}

// The plans Nando gives a Song Hunt (ADR 0022).
var (
	starterPlan = model.Plan{Min: 18, Max: 22}
	weeklyPlan  = model.Plan{Min: 3, Max: 5}
	limitPlan   = model.Plan{Min: 1, Max: 2, OnlyBothClassics: true}
)

// now is Nando's time, as MongoDB keeps it.
func (s *HuntsService) now() time.Time {
	return s.core.Now().UTC().Truncate(time.Millisecond)
}

// startHuntTool starts a Song Hunt, and answers what its run reads.
func (s *HuntsService) startHuntTool(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args struct {
		Kind model.HuntKind `json:"kind"`
	}
	if err := decode(arguments, &args, "music_start_hunt"); err != nil {
		return nil, err
	}
	if args.Kind != model.ScheduledHunt && args.Kind != model.AskedHunt {
		return nil, utils.Refusal{Message: fmt.Sprintf("kind must be scheduled or asked, not %q", args.Kind)}
	}
	if err := s.closeStuckHunt(ctx); err != nil {
		return nil, err
	}
	settings, err := s.settings.savedOrDefault(ctx)
	if err != nil {
		return nil, err
	}
	answer := model.HuntStartJSON{LearningLimit: settings.LearningLimit, TasteProfile: settings.TasteProfile.Text,
		OtherSkips: []model.SongRefJSON{}}
	last, err := s.hunts.LastFinished(ctx, false)
	switch {
	case err == nil:
		j := toHuntJSON(last)
		answer.LastFinished = &j
	case !errors.Is(err, coreutils.ErrNotFound):
		return nil, err
	}
	counts, err := s.songs.CountByProgress(ctx)
	if err != nil {
		return nil, err
	}
	answer.Learning = counts[model.Learning]
	if answer.Mix, err = s.mix(ctx, settings.MixTargets); err != nil {
		return nil, err
	}
	if answer.OtherSkips, err = s.otherSkips(ctx); err != nil {
		return nil, err
	}
	_, err = s.hunts.LastFinished(ctx, true)
	switch {
	case errors.Is(err, coreutils.ErrNotFound):
		answer.Starter, answer.Plan = true, starterPlan
	case err != nil:
		return nil, err
	case answer.Learning >= settings.LearningLimit:
		answer.Plan = limitPlan
	default:
		answer.Plan = weeklyPlan
	}
	hunt := model.Hunt{Kind: args.Kind, Starter: answer.Starter, StartedAt: s.now(), Plan: answer.Plan,
		SongIDs: []string{}, Errors: []string{}, AskedOther: []string{}}
	answer.ID, err = s.hunts.Insert(ctx, hunt)
	if errors.Is(err, model.ErrHuntOpen) {
		return nil, utils.Refusal{Message: "another Song Hunt started meanwhile: finish it with music_finish_hunt"}
	}
	if err != nil {
		return nil, err
	}
	return answer, nil
}

// stuckAfter is how long a Song Hunt may stay unfinished before the next
// start closes it as failed: a run that long has stopped.
const stuckAfter = 2 * time.Hour

// closeStuckHunt closes the unfinished Song Hunt as failed if it started
// stuckAfter ago or more, or refuses a new start while it is younger.
func (s *HuntsService) closeStuckHunt(ctx context.Context) error {
	open, err := s.hunts.FindOpen(ctx)
	if errors.Is(err, coreutils.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	now := s.now()
	if age := now.Sub(open.StartedAt); age < stuckAfter {
		return utils.Refusal{Message: fmt.Sprintf("the Song Hunt %s started %s ago and isn't finished: finish it with "+
			"music_finish_hunt, or start another once it is 2 hours old", open.ID, age.Round(time.Minute))}
	}
	err = s.hunts.Fail(ctx, open.ID, now, fmt.Sprintf("never finished: closed as failed when the next Song Hunt started at %s",
		now.Format(time.RFC3339)))
	if errors.Is(err, coreutils.ErrNotFound) {
		// Finished or closed in the meantime.
		return nil
	}
	return err
}

// mix is the Mix Targets, and how the Songs the Owner kept stand against
// them.
func (s *HuntsService) mix(ctx context.Context, targets model.MixTargets) (model.MixJSON, error) {
	kept, err := s.songs.List(ctx, model.SongFilter{Progress: []model.Progress{model.Learning, model.Chorus, model.Full}})
	if err != nil {
		return model.MixJSON{}, err
	}
	counts := map[string]int{}
	for _, language := range languages {
		counts[string(language)] = 0
	}
	for _, kind := range kinds {
		counts[string(kind)] = 0
	}
	for _, song := range kept {
		counts[string(song.Language)]++
		counts[string(song.Kind)]++
	}
	return model.MixJSON{Targets: toMixTargetsJSON(targets), Kept: counts}, nil
}

// otherSkips are the Songs Skipped as other that the Music Assistant never
// asked the Owner about, the longest Skipped first.
func (s *HuntsService) otherSkips(ctx context.Context) ([]model.SongRefJSON, error) {
	skipped, err := s.songs.List(ctx, model.SongFilter{Progress: []model.Progress{model.Skipped}, OldestFirst: true})
	if err != nil {
		return nil, err
	}
	refs := []model.SongRefJSON{}
	for _, song := range skipped {
		if k := song.Skip; k != nil && k.Reason != nil && *k.Reason == model.OtherReason && k.AskedAt == nil {
			refs = append(refs, model.SongRefJSON{ID: song.ID, Title: song.Title, Artist: song.Artist})
		}
	}
	return refs, nil
}

// finishHuntTool finishes a Song Hunt.
func (s *HuntsService) finishHuntTool(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args struct {
		ID         string   `json:"id"`
		Summary    string   `json:"summary"`
		Errors     []string `json:"errors"`
		AskedOther []string `json:"askedOther"`
	}
	if err := decode(arguments, &args, "music_finish_hunt"); err != nil {
		return nil, err
	}
	if args.Errors == nil {
		args.Errors = []string{}
	}
	if _, err := s.openHunt(ctx, args.ID); err != nil {
		return nil, err
	}
	asked := []string{}
	for _, id := range args.AskedOther {
		if slices.Contains(asked, id) {
			continue
		}
		song, err := s.songs.Find(ctx, id)
		if errors.Is(err, coreutils.ErrNotFound) {
			return nil, utils.Refusal{Message: "askedOther: there is no Song " + id}
		}
		if err != nil {
			return nil, err
		}
		if k := song.Skip; k == nil || k.Reason == nil || *k.Reason != model.OtherReason || k.AskedAt != nil {
			return nil, utils.Refusal{Message: fmt.Sprintf("askedOther: %s by %s isn't a Song Skipped as other "+
				"waiting to be asked about: send only otherSkips' ids", song.Title, song.Artist)}
		}
		asked = append(asked, id)
	}
	now := s.now()
	// Marked before the Hunt finishes: the run asked about them either way,
	// and a Hunt finishes once, so a failure after finishing could never be
	// retried and they would be asked about again.
	if err := s.songs.MarkAsked(ctx, asked, now); err != nil {
		return nil, err
	}
	err := s.hunts.Finish(ctx, args.ID, now, strings.TrimSpace(args.Summary), args.Errors, asked)
	if errors.Is(err, coreutils.ErrNotFound) {
		return nil, finishedRefusal(args.ID)
	}
	if err != nil {
		return nil, err
	}
	hunt, err := s.hunts.Find(ctx, args.ID)
	return toHuntJSON(hunt), err
}

// openHunt is the unfinished Song Hunt with id, or a Refusal saying there is
// none.
func (s *HuntsService) openHunt(ctx context.Context, id string) (model.Hunt, error) {
	hunt, err := s.hunts.Find(ctx, id)
	if errors.Is(err, coreutils.ErrNotFound) {
		return hunt, utils.Refusal{Message: "there is no Song Hunt " + id + ": start one with music_start_hunt"}
	}
	if err == nil && hunt.FinishedAt != nil {
		return hunt, finishedRefusal(id)
	}
	return hunt, err
}

func finishedRefusal(id string) error {
	return utils.Refusal{Message: "the Song Hunt " + id + " is finished: a Hunt finishes once, and takes no more Songs"}
}

// listHuntsTool answers the latest Song Hunts.
func (s *HuntsService) listHuntsTool(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args struct {
		Limit *int `json:"limit"`
	}
	if err := decode(arguments, &args, "music_list_hunts"); err != nil {
		return nil, err
	}
	limit := defaultHuntsLimit
	if l := args.Limit; l != nil {
		if *l < 1 || *l > maxHuntsLimit {
			return nil, utils.Refusal{Message: fmt.Sprintf("limit must be 1 to %d", maxHuntsLimit)}
		}
		limit = *l
	}
	list, err := s.hunts.List(ctx, limit)
	if err != nil {
		return nil, err
	}
	hunts := []model.HuntJSON{}
	for _, hunt := range list {
		hunts = append(hunts, toHuntJSON(hunt))
	}
	return map[string]any{"hunts": hunts}, nil
}

// How many Song Hunts music_list_hunts answers.
const (
	defaultHuntsLimit = 10
	maxHuntsLimit     = 50
)

func toHuntJSON(h model.Hunt) model.HuntJSON {
	return model.HuntJSON{
		ID: h.ID, Kind: h.Kind, Starter: h.Starter, StartedAt: h.StartedAt, FinishedAt: h.FinishedAt, Failed: h.Failed,
		Plan: h.Plan, SongIDs: h.SongIDs, Summary: h.Summary, Errors: h.Errors, AskedOther: h.AskedOther,
	}
}
