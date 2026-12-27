package model

import (
	"context"

	"github.com/samber/mo"
)

// Account is one place the Owner's money sits or is spent from, in one currency (ADR 0014).
type Account struct {
	ID          string `bson:"_id"`
	Name        string `bson:"name"`
	Kind        Kind   `bson:"kind"`
	Currency    string `bson:"currency"`
	Institution string `bson:"institution"`
	Last4       string `bson:"last4"` // never a full card or account number
	Note        string `bson:"note"`
	TrackedFrom string `bson:"trackedFrom"` // first month tracked, such as "2026-01"
	ClosedFrom  string `bson:"closedFrom"`  // first month no longer tracked, "" while open
	HoldsMonth  bool   `bson:"holdsMonth"`
}

type Kind string

const (
	KindBank       Kind = "bank"
	KindCard       Kind = "card"
	KindSavings    Kind = "savings"
	KindInvestment Kind = "investment"
)

var Kinds = []Kind{KindBank, KindCard, KindSavings, KindInvestment}

var Currencies = []string{"JPY", "MXN"}

func (a Account) TracksIn(month string) bool {
	return a.TrackedFrom <= month && (a.ClosedFrom == "" || month < a.ClosedFrom)
}

type AccountsRepository interface {
	Insert(ctx context.Context, account Account) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[Account]
	// List is by name.
	List(ctx context.Context) mo.Result[[]Account]
	Replace(ctx context.Context, account Account) mo.Result[bool]
}

// AccountJSON is what the Tools read and save: a field left out of a save keeps its value. Its texts stay pointers,
// as Core writes a Tool's answer without escaping & (info.md).
type AccountJSON struct {
	ID          *string         `json:"id"`
	Name        *string         `json:"name"`
	Kind        *string         `json:"kind"`
	Currency    *string         `json:"currency"`
	Institution *string         `json:"institution"`
	Last4       *string         `json:"last4"`
	Note        *string         `json:"note"`
	TrackedFrom *string         `json:"trackedFrom"`
	ClosedFrom  *string         `json:"closedFrom"`
	HoldsMonth  mo.Option[bool] `json:"holdsMonth"`
}
