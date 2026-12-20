package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
)

// notificationArea is Music's, which Core sends in the Music Assistant's chat.
const notificationArea = "music"

// HuntsService asks the Music Assistant for Song Hunts, and keeps each one's record (ADR 0022).
type HuntsService struct {
	hunts    model.HuntsRepository
	settings *SettingsService
	songs    model.SongsRepository
	core     coremodel.CoreService
}

func NewHunts(hunts model.HuntsRepository, settings *SettingsService, songs model.SongsRepository, core coremodel.CoreService) *HuntsService {
	return &HuntsService{hunts: hunts, settings: settings, songs: songs, core: core}
}

func (s *HuntsService) DueNotifications(ctx context.Context, slot time.Time) ([]coremodel.Notification, error) {
	saved := s.settings.savedOrDefault(ctx)
	if saved.IsError() {
		return nil, saved.Error()
	}
	settings := saved.MustGet()
	h := settings.SongHunt
	if !h.Enabled || slot.Weekday() != h.Weekday || !coreutils.IsAt(slot, h.Time) {
		return nil, nil
	}
	if asks := s.asksAt(ctx, settings, slot); asks.IsError() || !asks.MustGet() {
		return nil, asks.Error()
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

const fortnight = 13 * 24 * time.Hour

// asksAt is whether nothing holds back the ask at slot, the Song Hunt's weekday and time.
func (s *HuntsService) asksAt(ctx context.Context, settings model.Settings, slot time.Time) mo.Result[bool] {
	if !settings.SongHunt.Enabled {
		return mo.Ok(false)
	}
	counts := s.songs.CountByProgress(ctx)
	if counts.IsError() {
		return mo.Err[bool](counts.Error())
	}
	// 1.5 times the limit, rounded up.
	if counts.MustGet()[model.Learning] >= (3*settings.LearningLimit+1)/2 {
		return mo.Ok(false)
	}
	if settings.SongHunt.Cadence != model.Fortnightly {
		return mo.Ok(true)
	}
	last := s.hunts.LastFinished(ctx, false)
	if errors.Is(last.Error(), coreutils.ErrNotFound) {
		return mo.Ok(true)
	}
	if last.IsError() {
		return mo.Err[bool](last.Error())
	}
	return mo.Ok(!last.MustGet().FinishedAt.OrEmpty().After(slot.Add(-fortnight)))
}

// nextAsk is the next ask after now as things stand, or None.
func (s *HuntsService) nextAsk(ctx context.Context) mo.Result[mo.Option[time.Time]] {
	none := mo.Ok(mo.None[time.Time]())
	saved := s.settings.savedOrDefault(ctx)
	if saved.IsError() {
		return mo.Err[mo.Option[time.Time]](saved.Error())
	}
	settings := saved.MustGet()
	if !settings.SongHunt.Enabled {
		return none
	}
	loc, err := s.core.OwnerTimeZone(ctx)
	if err != nil {
		return mo.Err[mo.Option[time.Time]](err)
	}
	h := settings.SongHunt
	clock, err := time.Parse("15:04", h.Time)
	if err != nil {
		return mo.Err[mo.Option[time.Time]](fmt.Errorf("songHunt.time %q: %w", h.Time, err))
	}
	now := s.core.Now().In(loc)
	slot := time.Date(now.Year(), now.Month(), now.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
	for slot.Weekday() != h.Weekday || !slot.After(now) {
		slot = slot.AddDate(0, 0, 1)
	}
	// The last Hunt finished before now, so it holds back at most the next two fortnightly slots.
	for range 3 {
		asks := s.asksAt(ctx, settings, slot)
		if asks.IsError() {
			return mo.Err[mo.Option[time.Time]](asks.Error())
		}
		if asks.MustGet() {
			return mo.Ok(mo.Some(slot.UTC()))
		}
		if h.Cadence != model.Fortnightly {
			return none
		}
		slot = slot.AddDate(0, 0, 7)
	}
	return none
}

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
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.startHuntTool(ctx, arguments).Get()
		},
	}, {
		Name: "music_finish_hunt",
		Description: "Finishes the Song Hunt id, with a short summary, any errors, and askedOther: the ids of the Songs " +
			"Skipped as other that you asked the Owner about, which are never asked about again. A Hunt finishes once. Answers the Hunt.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"summary":{"type":"string"},` +
			`"errors":{"type":"array","items":{"type":"string"}},"askedOther":{"type":"array","items":{"type":"string"}}},` +
			`"required":["id","summary"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.finishHuntTool(ctx, arguments).Get()
		},
	}, {
		Name:        "music_list_hunts",
		Description: "The latest Song Hunts' records, newest first, as {hunts: [...]}: at most limit, 1 to 50, 10 by default.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","description":"1 to 50; 10 by default."}}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listHuntsTool(ctx, arguments).Get()
		},
	}}
}

var (
	starterPlan = model.Plan{Min: 18, Max: 22}
	weeklyPlan  = model.Plan{Min: 3, Max: 5}
	limitPlan   = model.Plan{Min: 1, Max: 2, OnlyBothClassics: true}
)

// now is as MongoDB keeps it.
func (s *HuntsService) now() time.Time {
	return s.core.Now().UTC().Truncate(time.Millisecond)
}

func (s *HuntsService) startHuntTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Kind model.HuntKind `json:"kind"`
	}
	if err := decode(arguments, &args, "music_start_hunt"); err != nil {
		return mo.Err[any](err)
	}
	if args.Kind != model.ScheduledHunt && args.Kind != model.AskedHunt {
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("kind must be scheduled or asked, not %q", args.Kind)})
	}
	if err := s.closeStuckHunt(ctx); err != nil {
		return mo.Err[any](err)
	}
	saved := s.settings.savedOrDefault(ctx)
	if saved.IsError() {
		return mo.Err[any](saved.Error())
	}
	settings := saved.MustGet()
	answer := model.HuntStartJSON{LearningLimit: settings.LearningLimit, TasteProfile: settings.TasteProfile.Text,
		OtherSkips: []model.SongRefJSON{}}
	last := s.hunts.LastFinished(ctx, false)
	switch {
	case last.IsOk():
		j := toHuntJSON(last.MustGet())
		answer.LastFinished = &j
	case !errors.Is(last.Error(), coreutils.ErrNotFound):
		return mo.Err[any](last.Error())
	}
	counts := s.songs.CountByProgress(ctx)
	if counts.IsError() {
		return mo.Err[any](counts.Error())
	}
	answer.Learning = counts.MustGet()[model.Learning]
	mix := s.mix(ctx, settings.MixTargets)
	if mix.IsError() {
		return mo.Err[any](mix.Error())
	}
	answer.Mix = mix.MustGet()
	otherSkips := s.otherSkips(ctx)
	if otherSkips.IsError() {
		return mo.Err[any](otherSkips.Error())
	}
	answer.OtherSkips = otherSkips.MustGet()
	withSongs := s.hunts.LastFinished(ctx, true)
	switch {
	case errors.Is(withSongs.Error(), coreutils.ErrNotFound):
		answer.Starter, answer.Plan = true, starterPlan
	case withSongs.IsError():
		return mo.Err[any](withSongs.Error())
	case answer.Learning >= settings.LearningLimit:
		answer.Plan = limitPlan
	default:
		answer.Plan = weeklyPlan
	}
	hunt := model.Hunt{Kind: args.Kind, Starter: answer.Starter, StartedAt: s.now(), Plan: answer.Plan,
		SongIDs: []string{}, Errors: []string{}, AskedOther: []string{}}
	id := s.hunts.Insert(ctx, hunt)
	if errors.Is(id.Error(), model.ErrHuntOpen) {
		return mo.Err[any](utils.Refusal{Message: "another Song Hunt started meanwhile: finish it with music_finish_hunt"})
	}
	if id.IsError() {
		return mo.Err[any](id.Error())
	}
	answer.ID = id.MustGet()
	return mo.Ok[any](answer)
}

// stuckAfter is how long a run may take before the next start closes its Hunt as failed.
const stuckAfter = 2 * time.Hour

// closeStuckHunt closes the open Hunt as failed once it is stuck, or refuses while it is younger.
func (s *HuntsService) closeStuckHunt(ctx context.Context) error {
	open := s.hunts.FindOpen(ctx)
	if errors.Is(open.Error(), coreutils.ErrNotFound) {
		return nil
	}
	if open.IsError() {
		return open.Error()
	}
	hunt := open.MustGet()
	now := s.now()
	if age := now.Sub(hunt.StartedAt); age < stuckAfter {
		return utils.Refusal{Message: fmt.Sprintf("the Song Hunt %s started %s ago and isn't finished: finish it with "+
			"music_finish_hunt, or start another once it is 2 hours old", hunt.ID, age.Round(time.Minute))}
	}
	failed := s.hunts.Fail(ctx, hunt.ID, now, fmt.Sprintf("never finished: closed as failed when the next Song Hunt started at %s",
		now.Format(time.RFC3339)))
	if errors.Is(failed.Error(), coreutils.ErrNotFound) {
		// Finished or closed meanwhile.
		return nil
	}
	return failed.Error()
}

// mix counts the kept Songs by language and kind.
func (s *HuntsService) mix(ctx context.Context, targets model.MixTargets) mo.Result[model.MixJSON] {
	kept := s.songs.List(ctx, model.SongFilter{Progress: []model.Progress{model.Learning, model.Chorus, model.Full}})
	if kept.IsError() {
		return mo.Err[model.MixJSON](kept.Error())
	}
	counts := map[string]int{}
	for _, language := range languages {
		counts[string(language)] = 0
	}
	for _, kind := range kinds {
		counts[string(kind)] = 0
	}
	for _, song := range kept.MustGet() {
		counts[string(song.Language)]++
		counts[string(song.Kind)]++
	}
	return mo.Ok(model.MixJSON{Targets: toMixTargetsJSON(targets), Kept: counts})
}

// waitingToBeAsked is whether song was Skipped as other and never asked about.
func waitingToBeAsked(song model.Song) bool {
	skip, ok := song.Skip.Get()
	return ok && skip.Reason == mo.Some(model.OtherReason) && skip.AskedAt.IsAbsent()
}

// otherSkips are the longest Skipped first.
func (s *HuntsService) otherSkips(ctx context.Context) mo.Result[[]model.SongRefJSON] {
	skipped := s.songs.List(ctx, model.SongFilter{Progress: []model.Progress{model.Skipped}, OldestFirst: true})
	if skipped.IsError() {
		return mo.Err[[]model.SongRefJSON](skipped.Error())
	}
	refs := []model.SongRefJSON{}
	for _, song := range skipped.MustGet() {
		if waitingToBeAsked(song) {
			refs = append(refs, model.SongRefJSON{ID: song.ID, Title: song.Title, Artist: song.Artist})
		}
	}
	return mo.Ok(refs)
}

func (s *HuntsService) finishHuntTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID         string   `json:"id"`
		Summary    string   `json:"summary"`
		Errors     []string `json:"errors"`
		AskedOther []string `json:"askedOther"`
	}
	if err := decode(arguments, &args, "music_finish_hunt"); err != nil {
		return mo.Err[any](err)
	}
	if args.Errors == nil {
		args.Errors = []string{}
	}
	if open := s.openHunt(ctx, args.ID); open.IsError() {
		return mo.Err[any](open.Error())
	}
	asked := []string{}
	for _, id := range args.AskedOther {
		if slices.Contains(asked, id) {
			continue
		}
		found := s.songs.Find(ctx, id)
		if errors.Is(found.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](utils.Refusal{Message: "askedOther: there is no Song " + id})
		}
		if found.IsError() {
			return mo.Err[any](found.Error())
		}
		song := found.MustGet()
		if !waitingToBeAsked(song) {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("askedOther: %s by %s isn't a Song Skipped as other "+
				"waiting to be asked about: send only otherSkips' ids", song.Title, song.Artist)})
		}
		asked = append(asked, id)
	}
	now := s.now()
	// Marked before finishing, which can't be retried: the run asked either way.
	if marked := s.songs.MarkAsked(ctx, asked, now); marked.IsError() {
		return mo.Err[any](marked.Error())
	}
	finished := s.hunts.Finish(ctx, args.ID, now, strings.TrimSpace(args.Summary), args.Errors, asked)
	if errors.Is(finished.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](finishedRefusal(args.ID))
	}
	if finished.IsError() {
		return mo.Err[any](finished.Error())
	}
	hunt := s.hunts.Find(ctx, args.ID)
	if hunt.IsError() {
		return mo.Err[any](hunt.Error())
	}
	return mo.Ok[any](toHuntJSON(hunt.MustGet()))
}

// openHunt refuses a Hunt that doesn't exist or is finished.
func (s *HuntsService) openHunt(ctx context.Context, id string) mo.Result[model.Hunt] {
	hunt := s.hunts.Find(ctx, id)
	if errors.Is(hunt.Error(), coreutils.ErrNotFound) {
		return mo.Err[model.Hunt](utils.Refusal{Message: "there is no Song Hunt " + id + ": start one with music_start_hunt"})
	}
	if hunt.IsOk() && hunt.MustGet().FinishedAt.IsPresent() {
		return mo.Err[model.Hunt](finishedRefusal(id))
	}
	return hunt
}

func finishedRefusal(id string) error {
	return utils.Refusal{Message: "the Song Hunt " + id + " is finished: a Hunt finishes once, and takes no more Songs"}
}

func (s *HuntsService) listHuntsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Limit mo.Option[int] `json:"limit"`
	}
	if err := decode(arguments, &args, "music_list_hunts"); err != nil {
		return mo.Err[any](err)
	}
	limit := args.Limit.OrElse(defaultHuntsLimit)
	if limit < 1 || limit > maxHuntsLimit {
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("limit must be 1 to %d", maxHuntsLimit)})
	}
	list := s.hunts.List(ctx, limit)
	if list.IsError() {
		return mo.Err[any](list.Error())
	}
	hunts := []model.HuntJSON{}
	for _, hunt := range list.MustGet() {
		hunts = append(hunts, toHuntJSON(hunt))
	}
	return mo.Ok[any](map[string]any{"hunts": hunts})
}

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
