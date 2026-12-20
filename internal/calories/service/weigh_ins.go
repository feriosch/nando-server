package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	"github.com/feriosch/nando-server/internal/calories/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// WeighInsService keeps the Owner's weekly weight (ADR 0012).
type WeighInsService struct {
	weighIns model.WeighInsRepository
	core     coremodel.CoreService
}

func NewWeighIns(weighIns model.WeighInsRepository, core coremodel.CoreService) *WeighInsService {
	return &WeighInsService{weighIns: weighIns, core: core}
}

func (s *WeighInsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calories/weigh-ins", s.listWeighIns)
	mux.HandleFunc("GET /api/calories/weight-card", s.getWeightCard)
}

func round1(x float64) float64 {
	return math.Round(x*10) / 10
}

// bmi is always derived, never stored.
func bmi(kg float64, heightCm int) float64 {
	m := float64(heightCm) / 100
	return round1(kg / (m * m))
}

func (s *WeighInsService) weightCard(ctx context.Context) mo.Result[model.WeightCardJSON] {
	latestRes := s.weighIns.FindLatest(ctx)
	if latestRes.IsError() {
		if errors.Is(latestRes.Error(), coreutils.ErrNotFound) {
			return mo.Ok(model.WeightCardJSON{})
		}
		return mo.Err[model.WeightCardJSON](latestRes.Error())
	}
	latest := latestRes.MustGet()
	card := model.WeightCardJSON{Latest: mo.Some(model.WeighInJSON{Week: latest.Week, Kg: latest.Kg})}
	heightCm, err := s.core.HeightCm(ctx)
	if err != nil {
		return mo.Err[model.WeightCardJSON](err)
	}
	if heightCm != 0 {
		card.BMI = mo.Some(bmi(latest.Kg, heightCm))
	}
	previousRes := s.weighIns.Find(ctx, latest.Week.AddDays(-7))
	if previousRes.IsError() {
		if errors.Is(previousRes.Error(), coreutils.ErrNotFound) {
			return mo.Ok(card)
		}
		return mo.Err[model.WeightCardJSON](previousRes.Error())
	}
	card.Change = mo.Some(round1(latest.Kg - previousRes.MustGet().Kg))
	return mo.Ok(card)
}

func (s *WeighInsService) getWeightCard(w http.ResponseWriter, r *http.Request) {
	card := s.weightCard(r.Context())
	if card.IsError() {
		coreutils.ServerError(w, card.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, card.MustGet())
}

// listJSON is what the Weigh-in Tools answer.
func (s *WeighInsService) listJSON(ctx context.Context) mo.Result[model.WeighInsJSON] {
	list := s.list(ctx)
	if list.IsError() {
		return mo.Err[model.WeighInsJSON](list.Error())
	}
	card := s.weightCard(ctx)
	if card.IsError() {
		return mo.Err[model.WeighInsJSON](card.Error())
	}
	return mo.Ok(model.WeighInsJSON{WeighIns: list.MustGet(), WeightCardJSON: card.MustGet()})
}

func (s *WeighInsService) list(ctx context.Context) mo.Result[[]model.WeighInJSON] {
	weighInsRes := s.weighIns.List(ctx)
	if weighInsRes.IsError() {
		return mo.Err[[]model.WeighInJSON](weighInsRes.Error())
	}
	weighIns := weighInsRes.MustGet()
	list := make([]model.WeighInJSON, len(weighIns))
	for i, weighIn := range weighIns {
		list[i] = model.WeighInJSON{Week: weighIn.Week, Kg: weighIn.Kg}
	}
	return mo.Ok(list)
}

func (s *WeighInsService) listWeighIns(w http.ResponseWriter, r *http.Request) {
	list := s.list(r.Context())
	if list.IsError() {
		coreutils.ServerError(w, list.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, list.MustGet())
}

func (s *WeighInsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "calories_list_weigh_ins",
		Description: "Every Weigh-in, the Owner's weight for a week (named by the Monday it starts on), newest " +
			"first, with the latest's BMI (null until the Owner's height is set in Nando's settings) and its " +
			"change in kg since the week before (null if that week has none).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return s.listJSON(ctx).Get()
		},
	}, {
		Name: "calories_log_weigh_in",
		Description: "Logs the Owner's weight in kg (to 1 decimal) as the Weigh-in for the week of day " +
			"(YYYY-MM-DD; today if left out). A week runs Monday to Sunday and has at most one Weigh-in: this " +
			"one replaces any it had. Only this week's and last week's can be logged. Answers every Weigh-in, " +
			"as calories_list_weigh_ins does.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"kg":{"type":"number","exclusiveMinimum":0,"maximum":500,"description":"The weight, to 1 decimal."},` +
			`"day":{"type":"string","description":"Any Day of the week weighed in, YYYY-MM-DD; today if left out."}},` +
			`"required":["kg"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.logWeighInTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_delete_weigh_in",
		Description: "Deletes the Weigh-in for the week of day (YYYY-MM-DD, any Day of that week), for one logged " +
			"by mistake. It can't be undone. Only this week's and last week's can be deleted; deleting a week " +
			"with none also succeeds. Answers the Weigh-ins left, as calories_list_weigh_ins does.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"day":{"type":"string",` +
			`"description":"Any Day of the week, YYYY-MM-DD."}},"required":["day"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.deleteWeighInTool(ctx, arguments).Get()
		},
	}}
}

func (s *WeighInsService) deleteWeighInTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Day string `json:"day"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil || args.Day == "" {
		return mo.Err[any](utils.Invalid("day must be YYYY-MM-DD"))
	}
	week := s.editableWeek(ctx, args.Day)
	if week.IsError() {
		return mo.Err[any](week.Error())
	}
	deletion := s.weighIns.Delete(ctx, week.MustGet())
	if deletion.IsError() {
		return mo.Err[any](deletion.Error())
	}
	return mo.TupleToResult[any](s.listJSON(ctx).Get())
}

func (s *WeighInsService) logWeighInTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Kg  mo.Option[float64] `json:"kg"`
		Day string             `json:"day"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil || args.Kg.IsAbsent() {
		return mo.Err[any](utils.Invalid("kg must be a number"))
	}
	week := s.editableWeek(ctx, args.Day)
	if week.IsError() {
		return mo.Err[any](week.Error())
	}
	kg := toTenths(args.Kg.MustGet())
	if kg.IsError() {
		return mo.Err[any](utils.Invalid(kg.Error().Error()))
	}
	saveRes := s.weighIns.Save(ctx, model.WeighIn{Week: week.MustGet(), Kg: kg.MustGet()})
	if saveRes.IsError() {
		return mo.Err[any](saveRes.Error())
	}
	return mo.TupleToResult[any](s.listJSON(ctx).Get())
}

// editableWeek is the Monday of day's week, or of today's if day is "". It refuses any but this week and last week.
func (s *WeighInsService) editableWeek(ctx context.Context, day string) mo.Result[coremodel.Day] {
	parsed := toolDay(ctx, s.core, day)
	if parsed.IsError() {
		return parsed
	}
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[coremodel.Day](err)
	}
	week, thisWeek := parsed.MustGet().Week(), today.Week()
	if week != thisWeek && week != thisWeek.AddDays(-7) {
		return mo.Err[coremodel.Day](utils.Invalid("only this week's and last week's Weigh-ins can be changed, Monday " +
			string(thisWeek.AddDays(-7)) + " onwards"))
	}
	return mo.Ok(week)
}

// toTenths also rounds kg, as 72.4 may arrive as 72.40000000000001.
func toTenths(kg float64) mo.Result[float64] {
	tenths := math.Round(kg * 10)
	if math.Abs(kg*10-tenths) > 1e-6 || tenths <= 0 || tenths > 5000 {
		return mo.Errf[float64]("kg must be more than 0 and at most 500, to at most 1 decimal")
	}
	return mo.Ok(tenths / 10)
}
