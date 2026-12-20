package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	"github.com/feriosch/nando-server/internal/calories/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

type DailyLimitsService struct {
	dailyLimits model.DailyLimitsRepository
	core        coremodel.CoreService
}

func NewDailyLimits(dailyLimits model.DailyLimitsRepository, core coremodel.CoreService) *DailyLimitsService {
	return &DailyLimitsService{dailyLimits: dailyLimits, core: core}
}

func (s *DailyLimitsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calories/daily-limit", s.getDailyLimit)
}

// latest is the Daily Limit in force now, or None if none was ever set.
func (s *DailyLimitsService) latest(ctx context.Context) mo.Result[mo.Option[model.DailyLimitJSON]] {
	limits := s.dailyLimits.List(ctx)
	if limits.IsError() {
		return mo.Err[mo.Option[model.DailyLimitJSON]](limits.Error())
	}
	limit, ok := limits.MustGet().Latest().Get()
	return mo.Ok(mo.TupleToOption(model.DailyLimitJSON{Kcal: limit.Kcal, EffectiveFrom: limit.EffectiveFrom}, ok))
}

func (s *DailyLimitsService) getDailyLimit(w http.ResponseWriter, r *http.Request) {
	latest := s.latest(r.Context())
	if latest.IsError() {
		coreutils.ServerError(w, latest.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, latest.MustGet())
}

func (s *DailyLimitsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "calories_get_daily_limit",
		Description: "The Daily Limit in force now: the most kcal the Owner intends to consume in a Day, a ceiling to stay under, " +
			"and the Day it applies from. null if the Owner never set one.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return s.getDailyLimitTool(ctx).Get()
		},
	}, {
		Name: "calories_set_daily_limit",
		Description: "Sets the Daily Limit from today, in kcal (1 to 10,000): Days before today keep the limit they had, " +
			"and a second change on the same Day replaces the first. Answers the Daily Limit in force.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"kcal":{"type":"integer","minimum":1,"maximum":10000,` +
			`"description":"The most kcal the Owner means to consume in a Day."}},"required":["kcal"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.setDailyLimitTool(ctx, arguments).Get()
		},
	}}
}

func (s *DailyLimitsService) setDailyLimitTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Kcal mo.Option[int] `json:"kcal"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("kcal must be a whole number of kcal"))
	}
	kcal := utils.CheckDailyLimit("kcal", args.Kcal)
	if kcal.IsError() {
		return mo.Err[any](kcal.Error())
	}
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	saveRes := s.dailyLimits.Save(ctx, model.DailyLimit{EffectiveFrom: today, Kcal: kcal.MustGet()})
	if saveRes.IsError() {
		return mo.Err[any](saveRes.Error())
	}
	return s.getDailyLimitTool(ctx)
}

func (s *DailyLimitsService) getDailyLimitTool(ctx context.Context) mo.Result[any] {
	latest := s.latest(ctx)
	if latest.IsError() {
		return mo.Err[any](latest.Error())
	}
	return mo.Ok[any](struct {
		DailyLimit mo.Option[model.DailyLimitJSON] `json:"dailyLimit"`
	}{latest.MustGet()})
}
