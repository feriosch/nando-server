package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	"github.com/feriosch/nando-server/internal/calories/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

const (
	healthSyncRoute = "POST /api/calories/health-sync" // called with a Sync Key (ADR 0015)
	maxSteps        = 200000                           // in a Day
	maxWalkKm       = 100
	strideFactor    = 0.415 // a walking stride as a share of the Owner's height
	kcalPerKgKm     = 0.5   // estimates a walk's kcal from the Owner's weight and its km
)

// ActivityService takes Health Syncs and Treadmill Walks, which Steps and Burned Calories come from.
type ActivityService struct {
	healthSyncs model.HealthSyncsRepository
	walks       model.TreadmillWalksRepository
	weighIns    model.WeighInsRepository // the Owner's weight, to estimate a walk's kcal
	core        coremodel.CoreService
	now         func() time.Time
}

func NewActivity(healthSyncs model.HealthSyncsRepository, walks model.TreadmillWalksRepository,
	weighIns model.WeighInsRepository, core coremodel.CoreService, now func() time.Time) *ActivityService {
	return &ActivityService{healthSyncs: healthSyncs, walks: walks, weighIns: weighIns, core: core, now: now}
}

func (s *ActivityService) Routes(mux *http.ServeMux) {
	mux.HandleFunc(healthSyncRoute, s.healthSync)
}

// SyncKeyRoutes are the routes a Sync Key may call.
func (s *ActivityService) SyncKeyRoutes() []string {
	return []string{healthSyncRoute}
}

func (s *ActivityService) dayActivity(ctx context.Context, day coremodel.Day) mo.Result[model.DayActivity] {
	byDay := s.activityBetween(ctx, day, day)
	if byDay.IsError() {
		return mo.Err[model.DayActivity](byDay.Error())
	}
	return mo.Ok(byDay.MustGet()[day])
}

// activityBetween includes both Days, and leaves out those with nothing synced or logged.
func (s *ActivityService) activityBetween(ctx context.Context, from, to coremodel.Day) mo.Result[map[coremodel.Day]model.DayActivity] {
	syncs := s.healthSyncs.ListBetween(ctx, from, to)
	if syncs.IsError() {
		return mo.Err[map[coremodel.Day]model.DayActivity](syncs.Error())
	}
	walks := s.walks.ListBetween(ctx, from, to)
	if walks.IsError() {
		return mo.Err[map[coremodel.Day]model.DayActivity](walks.Error())
	}
	byDay := map[coremodel.Day]model.DayActivity{}
	for _, sync := range syncs.MustGet() {
		a := byDay[sync.Day]
		a.HealthSync = mo.Some(sync)
		byDay[sync.Day] = a
	}
	for _, walk := range walks.MustGet() {
		a := byDay[walk.Day]
		a.Walks = append(a.Walks, walk)
		byDay[walk.Day] = a
	}
	return mo.Ok(byDay)
}

// healthSync takes no Day if any is malformed.
func (s *ActivityService) healthSync(w http.ResponseWriter, r *http.Request) {
	var req model.HealthSyncRequestJSON
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		// Health's sums are often fractional: say so, rather than blame the body's shape.
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && strings.HasPrefix(typeErr.Value, "number ") {
			http.Error(w, "steps and activeKcal must be whole numbers: round them in the Shortcut", http.StatusBadRequest)
			return
		}
		http.Error(w, `body must be {"days": [{"day", "steps", "activeKcal"}]}`, http.StatusBadRequest)
		return
	}
	today, err := s.core.Today(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	syncsRes := s.checkHealthSync(req, today)
	if syncsRes.IsError() {
		http.Error(w, syncsRes.Error().Error(), http.StatusBadRequest)
		return
	}
	for _, sync := range syncsRes.MustGet() {
		saveRes := s.healthSyncs.Save(r.Context(), sync)
		if saveRes.IsError() {
			coreutils.ServerError(w, saveRes.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *ActivityService) checkHealthSync(req model.HealthSyncRequestJSON, today coremodel.Day) mo.Result[[]model.HealthSync] {
	if len(req.Days) == 0 {
		return mo.Errf[[]model.HealthSync]("days must have at least one Day")
	}
	now := s.now()
	var syncs []model.HealthSync
	for _, d := range req.Days {
		day, err := coremodel.ParseDay(d.Day)
		if err != nil {
			return mo.Errf[[]model.HealthSync]("each day must be YYYY-MM-DD, not %q", d.Day)
		}
		steps, ok := d.Steps.Get()
		if !ok || steps < 0 || steps > maxSteps {
			return mo.Errf[[]model.HealthSync]("steps must be a whole number from 0 to %d", maxSteps)
		}
		activeKcal := utils.CheckKcal("activeKcal", d.ActiveKcal)
		if activeKcal.IsError() {
			return mo.Err[[]model.HealthSync](activeKcal.Error())
		}
		// While the Owner travels, the iPhone's Days may not be Nando's (ADR 0015): the others still land.
		if day != today && day != today.AddDays(-1) {
			continue
		}
		syncs = append(syncs, model.HealthSync{Day: day, Steps: steps, ActiveKcal: activeKcal.MustGet(), SyncedAt: now})
	}
	return mo.Ok(syncs)
}

func toActivityJSON(a model.DayActivity) model.ActivityJSON {
	view := model.ActivityJSON{Walks: make([]model.TreadmillWalkJSON, len(a.Walks))}
	if sync, ok := a.HealthSync.Get(); ok {
		view.HealthSync = mo.Some(model.HealthSyncJSON{
			Steps:      sync.Steps,
			ActiveKcal: sync.ActiveKcal,
			SyncedAt:   utcString(sync.SyncedAt),
			Corrected:  sync.Corrected,
		})
	}
	for i, walk := range a.Walks {
		view.Walks[i] = toWalkJSON(walk)
	}
	return view
}

func toWalkJSON(walk model.TreadmillWalk) model.TreadmillWalkJSON {
	return model.TreadmillWalkJSON{
		ID:            walk.ID,
		Day:           walk.Day,
		Km:            walk.Km,
		Steps:         walk.Steps,
		Kcal:          walk.Kcal,
		KcalEstimated: walk.KcalEstimated,
		LoggedAt:      utcString(walk.LoggedAt),
	}
}

func toActivityTotalsJSON(a model.DayActivity) model.ActivityTotalsJSON {
	return model.ActivityTotalsJSON{Steps: a.Steps(), BurnedCalories: a.BurnedCalories()}
}

func utcString(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05Z")
}

// walkSteps is None without a height.
func walkSteps(km float64, heightCm int) mo.Option[int] {
	if heightCm <= 0 {
		return mo.None[int]()
	}
	return mo.Some(int(math.Round(km * 100000 / (strideFactor * float64(heightCm)))))
}

// checkKm also rounds km to 2 decimals.
func checkKm(km mo.Option[float64]) mo.Result[float64] {
	value, ok := km.Get()
	if !ok || value <= 0 || value > maxWalkKm {
		return mo.Err[float64](utils.Invalid(fmt.Sprintf("km must be more than 0 and at most %d", maxWalkKm)))
	}
	return mo.Ok(math.Round(value*100) / 100)
}

type burnedKcal struct {
	kcal      int
	estimated bool // not read off the treadmill's screen
}

// walkKcal is kcal if it was sent, or else an estimate from km and the latest Weigh-in. With neither, it refuses.
func (s *ActivityService) walkKcal(ctx context.Context, km float64, kcal mo.Option[int]) mo.Result[burnedKcal] {
	if kcal.IsPresent() {
		checked := utils.CheckKcal("kcal", kcal)
		if checked.IsError() {
			return mo.Err[burnedKcal](utils.Invalid(checked.Error().Error()))
		}
		return mo.Ok(burnedKcal{kcal: checked.MustGet()})
	}
	latest := s.weighIns.FindLatest(ctx)
	if latest.IsError() {
		if errors.Is(latest.Error(), coreutils.ErrNotFound) {
			return mo.Err[burnedKcal](utils.Invalid("there's no Weigh-in to estimate this walk's kcal from: ask the Owner for the kcal on the treadmill's screen"))
		}
		return mo.Err[burnedKcal](latest.Error())
	}
	return mo.Ok(burnedKcal{kcal: int(math.Round(kcalPerKgKm * latest.MustGet().Kg * km)), estimated: true})
}

// checkEditable refuses a day outside the Editable Window.
func (s *ActivityService) checkEditable(ctx context.Context, day coremodel.Day) error {
	today, err := s.core.Today(ctx)
	if err != nil {
		return err
	}
	if !utils.InEditableWindow(day, today) {
		return utils.Refusal{Message: "only today and the 7 Days before it can be changed"}
	}
	return nil
}

// walkChangedJSON has the Day's totals with the change.
type walkChangedJSON struct {
	Walk model.TreadmillWalkJSON `json:"walk"`
	Day  dayActivityJSON         `json:"day"`
}

type dayActivityJSON struct {
	Day coremodel.Day `json:"day"`
	model.ActivityTotalsJSON
}

func (s *ActivityService) dayTotals(ctx context.Context, day coremodel.Day) mo.Result[dayActivityJSON] {
	activity := s.dayActivity(ctx, day)
	if activity.IsError() {
		return mo.Err[dayActivityJSON](activity.Error())
	}
	return mo.Ok(dayActivityJSON{Day: day, ActivityTotalsJSON: toActivityTotalsJSON(activity.MustGet())})
}

func (s *ActivityService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "calories_log_walk",
		Description: "Logs a Treadmill Walk, which the iPhone never counts: its km, and its kcal from the treadmill's screen. " +
			"Its Steps are worked out from the km and the Owner's height, and are null until the height is set in Nando's settings. " +
			"Without kcal, they are estimated from the latest Weigh-in, and the walk says so; with no Weigh-in either, it is refused. " +
			"Answers the walk, and its Day's Steps and Burned Calories.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"day":{"type":"string","description":"The Day walked on, YYYY-MM-DD in the Owner Time Zone; leave out for today."},` +
			`"km":{"type":"number","description":"How far, more than 0 and at most 100."},` +
			`"kcal":{"type":"integer","description":"The kcal on the treadmill's screen; leave out to estimate."}},` +
			`"required":["km"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.logWalkTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_update_walk",
		Description: "Corrects a Treadmill Walk: only the values sent change. A new km gives it new Steps from the Owner's height, " +
			"and a new estimate if its kcal was estimated; kcal sent is the screen's, no longer an estimate. " +
			"Its Day must be in the Editable Window, today and the 7 Days before it. Answers the walk, and its Day's Steps and Burned Calories.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string"},` +
			`"km":{"type":"number","description":"More than 0 and at most 100."},` +
			`"kcal":{"type":"integer","description":"The kcal on the treadmill's screen."}},` +
			`"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.updateWalkTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_delete_walk",
		Description: "Deletes a Treadmill Walk logged by mistake. It can't be undone. " +
			"Its Day must be in the Editable Window, today and the 7 Days before it. Answers its Day's Steps and Burned Calories without it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.deleteWalkTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_correct_health_sync",
		Description: "Sets a Day's Health Sync to the steps and active kcal the Owner gives from the Health app, for a Day whose last " +
			"sync the iPhone missed (it was locked, or the automation didn't run). It replaces what the iPhone sent, and is marked " +
			"corrected; a later sync from the iPhone replaces it in turn. The Day must be in the Editable Window, today and the 7 Days " +
			"before it. Answers the Day's Steps and Burned Calories.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"day":{"type":"string","description":"YYYY-MM-DD in the Owner Time Zone; leave out for today."},` +
			`"steps":{"type":"integer","description":"The Day's steps in the Health app, 0 to 200000."},` +
			`"activeKcal":{"type":"integer","description":"The Day's active kcal (Active Energy, the Move ring) in the Health app, 0 to 10000."}},` +
			`"required":["steps","activeKcal"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.correctHealthSyncTool(ctx, arguments).Get()
		},
	}}
}

// editableWalk refuses a walk on a Day outside the Editable Window.
func (s *ActivityService) editableWalk(ctx context.Context, id string) mo.Result[model.TreadmillWalk] {
	walkRes := s.walks.Find(ctx, id)
	if walkRes.IsError() {
		if errors.Is(walkRes.Error(), coreutils.ErrNotFound) {
			return mo.Err[model.TreadmillWalk](utils.Refusal{Message: "there's no such Treadmill Walk"})
		}
		return mo.Err[model.TreadmillWalk](walkRes.Error())
	}
	walk := walkRes.MustGet()
	if err := s.checkEditable(ctx, walk.Day); err != nil {
		return mo.Err[model.TreadmillWalk](err)
	}
	return mo.Ok(walk)
}

func (s *ActivityService) updateWalkTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID   string             `json:"id"`
		Km   mo.Option[float64] `json:"km"`
		Kcal mo.Option[int]     `json:"kcal"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	walkRes := s.editableWalk(ctx, args.ID)
	if walkRes.IsError() {
		return mo.Err[any](walkRes.Error())
	}
	walk := walkRes.MustGet()
	if args.Km.IsPresent() {
		km := checkKm(args.Km)
		if km.IsError() {
			return mo.Err[any](km.Error())
		}
		heightCm, err := s.core.HeightCm(ctx)
		if err != nil {
			return mo.Err[any](err)
		}
		walk.Km, walk.Steps = km.MustGet(), walkSteps(km.MustGet(), heightCm)
	}
	if args.Kcal.IsPresent() || (args.Km.IsPresent() && walk.KcalEstimated) {
		burned := s.walkKcal(ctx, walk.Km, args.Kcal)
		if burned.IsError() {
			return mo.Err[any](burned.Error())
		}
		walk.Kcal, walk.KcalEstimated = burned.MustGet().kcal, burned.MustGet().estimated
	}
	updateRes := s.walks.Update(ctx, walk)
	if updateRes.IsError() {
		return mo.Err[any](updateRes.Error())
	}
	return mo.TupleToResult[any](s.walkChanged(ctx, walk).Get())
}

func (s *ActivityService) deleteWalkTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	walkRes := s.editableWalk(ctx, args.ID)
	if walkRes.IsError() {
		return mo.Err[any](walkRes.Error())
	}
	walk := walkRes.MustGet()
	deletion := s.walks.Delete(ctx, walk.ID)
	if deletion.IsError() {
		return mo.Err[any](deletion.Error())
	}
	totals := s.dayTotals(ctx, walk.Day)
	if totals.IsError() {
		return mo.Err[any](totals.Error())
	}
	return mo.Ok[any](struct {
		Day dayActivityJSON `json:"day"`
	}{totals.MustGet()})
}

func (s *ActivityService) logWalkTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Day  string             `json:"day"`
		Km   mo.Option[float64] `json:"km"`
		Kcal mo.Option[int]     `json:"kcal"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	dayRes := toolDay(ctx, s.core, args.Day)
	if dayRes.IsError() {
		return mo.Err[any](dayRes.Error())
	}
	day := dayRes.MustGet()
	if err := s.checkEditable(ctx, day); err != nil {
		return mo.Err[any](err)
	}
	kmRes := checkKm(args.Km)
	if kmRes.IsError() {
		return mo.Err[any](kmRes.Error())
	}
	km := kmRes.MustGet()
	burnedRes := s.walkKcal(ctx, km, args.Kcal)
	if burnedRes.IsError() {
		return mo.Err[any](burnedRes.Error())
	}
	burned := burnedRes.MustGet()
	heightCm, err := s.core.HeightCm(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	walk := model.TreadmillWalk{
		Day: day, Km: km, Steps: walkSteps(km, heightCm),
		Kcal: burned.kcal, KcalEstimated: burned.estimated, LoggedAt: s.now(),
	}
	insertion := s.walks.Insert(ctx, walk)
	if insertion.IsError() {
		return mo.Err[any](insertion.Error())
	}
	walk.ID = insertion.MustGet()
	return mo.TupleToResult[any](s.walkChanged(ctx, walk).Get())
}

func (s *ActivityService) walkChanged(ctx context.Context, walk model.TreadmillWalk) mo.Result[walkChangedJSON] {
	totals := s.dayTotals(ctx, walk.Day)
	if totals.IsError() {
		return mo.Err[walkChangedJSON](totals.Error())
	}
	return mo.Ok(walkChangedJSON{Walk: toWalkJSON(walk), Day: totals.MustGet()})
}

func (s *ActivityService) correctHealthSyncTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Day        string         `json:"day"`
		Steps      mo.Option[int] `json:"steps"`
		ActiveKcal mo.Option[int] `json:"activeKcal"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return mo.Err[any](utils.Invalid("steps and activeKcal must be whole numbers, and day YYYY-MM-DD"))
		}
		return mo.Err[any](err)
	}
	dayRes := toolDay(ctx, s.core, args.Day)
	if dayRes.IsError() {
		return mo.Err[any](dayRes.Error())
	}
	day := dayRes.MustGet()
	if err := s.checkEditable(ctx, day); err != nil {
		return mo.Err[any](err)
	}
	steps, ok := args.Steps.Get()
	if !ok || steps < 0 || steps > maxSteps {
		return mo.Err[any](utils.Invalid(fmt.Sprintf("steps must be a whole number from 0 to %d", maxSteps)))
	}
	activeKcal := utils.CheckKcal("activeKcal", args.ActiveKcal)
	if activeKcal.IsError() {
		return mo.Err[any](utils.Invalid(activeKcal.Error().Error()))
	}
	saveRes := s.healthSyncs.Save(ctx, model.HealthSync{
		Day: day, Steps: steps, ActiveKcal: activeKcal.MustGet(), SyncedAt: s.now(), Corrected: true,
	})
	if saveRes.IsError() {
		return mo.Err[any](saveRes.Error())
	}
	totals := s.dayTotals(ctx, day)
	if totals.IsError() {
		return mo.Err[any](totals.Error())
	}
	return mo.Ok[any](struct {
		Day dayActivityJSON `json:"day"`
	}{totals.MustGet()})
}
