package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
	"github.com/feriosch/nando-server/internal/money/utils"
)

// RatesService fetches each month's Rate from Frankfurter (ADR 0014).
type RatesService struct {
	rates model.RatesRepository
	core  coremodel.CoreService
	url   string // Frankfurter's API
	http  *http.Client
}

func NewRates(rates model.RatesRepository, core coremodel.CoreService, url string) *RatesService {
	return &RatesService{rates: rates, core: core, url: url, http: &http.Client{Timeout: 20 * time.Second}}
}

// Rate is month's stored Rate, or else fetched, and stored once the month has ended.
func (s *RatesService) Rate(ctx context.Context, month string) mo.Result[model.RateJSON] {
	rate, err := s.rates.Find(ctx, month).Get()
	if err == nil {
		return mo.Ok(model.RateJSON{Month: rate.Month, Average: rate.Average, MonthEnd: rate.MonthEnd})
	}
	if !errors.Is(err, coreutils.ErrNotFound) {
		return mo.Err[model.RateJSON](err)
	}
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[model.RateJSON](err)
	}
	ended := string(today) > utils.LastDay(month)
	rate, err = s.fetch(ctx, month).Get()
	if err != nil {
		return mo.Err[model.RateJSON](fmt.Errorf("couldn't fetch %s's Rate from Frankfurter just now, try once more: %w", month, err))
	}
	if ended {
		if err := s.rates.Insert(ctx, rate).Error(); err != nil {
			return mo.Err[model.RateJSON](err)
		}
	}
	return mo.Ok(model.RateJSON{Month: month, Average: rate.Average, MonthEnd: rate.MonthEnd, Provisional: !ended})
}

// fetch works out month's Rate from Frankfurter's daily rates of a peso in yen.
func (s *RatesService) fetch(ctx context.Context, month string) mo.Result[model.Rate] {
	url := fmt.Sprintf("%s/v1/%s-01..%s?base=MXN&symbols=JPY", s.url, month, utils.LastDay(month))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return mo.Err[model.Rate](err)
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return mo.Err[model.Rate](err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return mo.Err[model.Rate](fmt.Errorf("Frankfurter answered %s", resp.Status))
	}
	var body struct {
		Rates map[string]map[string]float64 `json:"rates"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return mo.Err[model.Rate](err)
	}
	days := make([]string, 0, len(body.Rates))
	for day, r := range body.Rates {
		if r["JPY"] > 0 && day[:len(utils.MonthLayout)] == month {
			days = append(days, day)
		}
	}
	if len(days) == 0 {
		return mo.Err[model.Rate](errors.New("Frankfurter published no rate for that month"))
	}
	sort.Strings(days)
	sum := 0.0
	for _, day := range days {
		sum += body.Rates[day]["JPY"]
	}
	return mo.Ok(model.Rate{
		Month:    month,
		Average:  math.Round(sum/float64(len(days))*10000) / 10000,
		MonthEnd: body.Rates[days[len(days)-1]]["JPY"],
	})
}

func (s *RatesService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "money_get_rate",
		Description: "month's Rate (YYYY-MM): a peso in yen, its average for Transactions and its last day's for " +
			"balances, from the European Central Bank. Fetched once a month has ended and never changed; provisional " +
			"while it hasn't.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"month":{"type":"string"}},"required":["month"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			var args struct {
				Month string `json:"month"`
			}
			if err := json.Unmarshal(arguments, &args); err != nil {
				return nil, err
			}
			if !utils.IsMonth(args.Month) {
				return nil, utils.Refusal{Message: "month must be YYYY-MM"}
			}
			return s.Rate(ctx, args.Month).Get()
		},
	}}
}
