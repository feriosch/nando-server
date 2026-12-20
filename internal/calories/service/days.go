package service

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	"github.com/feriosch/nando-server/internal/calories/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// DaysService answers how each Day went.
type DaysService struct {
	entries     model.EntriesRepository
	dailyLimits model.DailyLimitsRepository
	activity    *ActivityService
	core        coremodel.CoreService
}

func NewDays(entries model.EntriesRepository, dailyLimits model.DailyLimitsRepository, activity *ActivityService,
	core coremodel.CoreService) *DaysService {
	return &DaysService{entries: entries, dailyLimits: dailyLimits, activity: activity, core: core}
}

func (s *DaysService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calories/days/{day}", s.getDay)
	mux.HandleFunc("GET /api/calories/history", s.history)
	mux.HandleFunc("GET /api/calories/home-card", s.homeCard)
}

func toCaloriesJSON(d model.DayCalories) model.CaloriesJSON {
	return model.CaloriesJSON{
		Day:              d.Day,
		ConsumedCalories: d.ConsumedCalories,
		DailyLimit:       d.DailyLimit,
		Remaining:        d.Remaining(),
		OverLimit:        d.OverLimit(),
	}
}

func (s *DaysService) dayView(ctx context.Context, day coremodel.Day) mo.Result[model.DayJSON] {
	eatenRes := s.dayCalories(ctx, day)
	if eatenRes.IsError() {
		return mo.Err[model.DayJSON](eatenRes.Error())
	}
	eaten := eatenRes.MustGet()
	activityRes := s.activity.dayActivity(ctx, day)
	if activityRes.IsError() {
		return mo.Err[model.DayJSON](activityRes.Error())
	}
	activity := activityRes.MustGet()
	return mo.Ok(model.DayJSON{
		CaloriesJSON:       toCaloriesJSON(eaten.calories),
		ActivityTotalsJSON: toActivityTotalsJSON(activity),
		Entries:            utils.ToEntryJSONs(eaten.entries),
		Activity:           toActivityJSON(activity),
	})
}

// eatenOnDay is a Day's Consumed Calories and the Entries they come from.
type eatenOnDay struct {
	calories model.DayCalories
	entries  []model.Entry
}

func (s *DaysService) dayCalories(ctx context.Context, day coremodel.Day) mo.Result[eatenOnDay] {
	return dayCalories(ctx, s.entries, s.dailyLimits, day)
}

func dayCalories(ctx context.Context, entries model.EntriesRepository, dailyLimits model.DailyLimitsRepository,
	day coremodel.Day) mo.Result[eatenOnDay] {
	listRes := entries.ListOnDay(ctx, day)
	if listRes.IsError() {
		return mo.Err[eatenOnDay](listRes.Error())
	}
	list := listRes.MustGet()
	limits := dailyLimits.List(ctx)
	if limits.IsError() {
		return mo.Err[eatenOnDay](limits.Error())
	}
	return mo.Ok(eatenOnDay{calories: limits.MustGet().Calories(day, model.ConsumedCalories(list)), entries: list})
}

func (s *DaysService) getDay(w http.ResponseWriter, r *http.Request) {
	day, ok := utils.PathDay(w, r)
	if !ok {
		return
	}
	view := s.dayView(r.Context(), day)
	if view.IsError() {
		coreutils.ServerError(w, view.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, view.MustGet())
}

func (s *DaysService) homeCard(w http.ResponseWriter, r *http.Request) {
	today, err := s.core.Today(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	viewRes := s.dayView(r.Context(), today)
	if viewRes.IsError() {
		coreutils.ServerError(w, viewRes.Error())
		return
	}
	view := viewRes.MustGet()
	coreutils.WriteJSON(w, http.StatusOK, model.DayTotalsJSON{CaloriesJSON: view.CaloriesJSON, ActivityTotalsJSON: view.ActivityTotalsJSON})
}

const maxHistoryDays = 366 // a leap year

// history is newest first, and includes both ?from= and ?to=.
func (s *DaysService) history(w http.ResponseWriter, r *http.Request) {
	from, errFrom := coremodel.ParseDay(r.URL.Query().Get("from"))
	to, errTo := coremodel.ParseDay(r.URL.Query().Get("to"))
	if errFrom != nil || errTo != nil {
		http.Error(w, "from and to must be Days written YYYY-MM-DD", http.StatusBadRequest)
		return
	}
	if from > to || from.AddDays(maxHistoryDays-1) < to {
		http.Error(w, "from must be at most 366 Days before to, and not after it", http.StatusBadRequest)
		return
	}
	today, err := s.core.Today(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	if to > today {
		http.Error(w, "to must be today or before it", http.StatusBadRequest)
		return
	}
	consumed := s.entries.ConsumedByDay(r.Context(), from, to)
	if consumed.IsError() {
		coreutils.ServerError(w, consumed.Error())
		return
	}
	limits := s.dailyLimits.List(r.Context())
	if limits.IsError() {
		coreutils.ServerError(w, limits.Error())
		return
	}
	activity := s.activity.activityBetween(r.Context(), from, to)
	if activity.IsError() {
		coreutils.ServerError(w, activity.Error())
		return
	}
	list := []model.DayTotalsJSON{}
	for day := to; day >= from; day = day.AddDays(-1) {
		kcal, logged := consumed.MustGet()[day]
		list = append(list, model.DayTotalsJSON{
			CaloriesJSON:       toCaloriesJSON(limits.MustGet().Calories(day, mo.TupleToOption(kcal, logged))),
			ActivityTotalsJSON: toActivityTotalsJSON(activity.MustGet()[day]),
		})
	}
	coreutils.WriteJSON(w, http.StatusOK, list)
}

func (s *DaysService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "calories_get_day",
		Description: "A Day as the Nando app shows it: its Entries in the order they were logged, its Consumed Calories " +
			"against the Daily Limit it had, and its Steps and Burned Calories (an estimate) with the Health Sync and Treadmill Walks " +
			"they come from. An Unlogged Day has no Entries, and null Consumed Calories: not recorded, never 0 kcal. " +
			"Null Steps mean nothing synced or logged, never 0 steps.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"day":{"type":"string","description":"YYYY-MM-DD in the Owner Time Zone; leave out for today."}}}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getDayTool(ctx, arguments).Get()
		},
	}}
}

func (s *DaysService) getDayTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Day string `json:"day"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	day := toolDay(ctx, s.core, args.Day)
	if day.IsError() {
		return mo.Err[any](day.Error())
	}
	return mo.TupleToResult[any](s.dayView(ctx, day.MustGet()).Get())
}
