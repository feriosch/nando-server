package model

import (
	"context"

	"github.com/samber/mo"
)

// Rate is a month's pesos in yen (ADR 0014): its average, for Transactions, and its last day's, for balances. Once
// stored, it never changes.
type Rate struct {
	Month    string  `bson:"_id"` // such as "2026-10"
	Average  float64 `bson:"average"`
	MonthEnd float64 `bson:"monthEnd"`
}

type RatesRepository interface {
	Find(ctx context.Context, month string) mo.Result[Rate]
	// Insert leaves a Rate already stored as it is.
	Insert(ctx context.Context, rate Rate) mo.Result[bool]
}

type RateJSON struct {
	Month       string  `json:"month"`
	Average     float64 `json:"average"`
	MonthEnd    float64 `json:"monthEnd"`
	Provisional bool    `json:"provisional,omitempty"` // a month not over yet, fetched again until it ends
}
