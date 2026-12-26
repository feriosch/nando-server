package model

import (
	"context"

	"github.com/samber/mo"
)

// Subscription is a charge that repeats at one Merchant (ADR 0014).
type Subscription struct {
	ID            string `bson:"_id"`
	MerchantID    string `bson:"merchantId"`
	Amount        int64  `bson:"amount"` // in Currency's minor unit: yen, or centavos
	Currency      string `bson:"currency"`
	Every         string `bson:"every"` // "monthly" or "yearly"
	LastCharged   string `bson:"lastCharged"`
	Category      string `bson:"category"`
	SubcategoryID string `bson:"subcategoryId"`
	Essential     bool   `bson:"essential"`
	Active        bool   `bson:"active"`
}

type SubscriptionsRepository interface {
	MovesSubcategories
	Insert(ctx context.Context, s Subscription) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[Subscription]
	// List is active ones first, then by last charge.
	List(ctx context.Context) mo.Result[[]Subscription]
	Replace(ctx context.Context, s Subscription) mo.Result[bool]
}

type SubscriptionJSON struct {
	ID          string  `json:"id"`
	Merchant    string  `json:"merchant"`
	Amount      float64 `json:"amount"`
	Currency    string  `json:"currency"`
	Every       string  `json:"every"`
	LastCharged string  `json:"lastCharged"`
	Category    string  `json:"category"`
	Subcategory string  `json:"subcategory"`
	Essential   bool    `json:"essential"`
	Active      bool    `json:"active"`
	Late        bool    `json:"late"` // active, with its expected charge more than a week past
}

// ScreenSubscriptionJSON is a Subscription as the Money screen lists it.
type ScreenSubscriptionJSON struct {
	SubscriptionJSON
	MerchantName string           `json:"merchantName"`
	MonthlyYen   mo.Option[int64] `json:"monthlyYen"` // a yearly one's by 12, at the latest Rate; None while inactive
}

type SubscriptionsPageJSON struct {
	MonthlyTotal  int64                    `json:"monthlyTotal"`
	Subscriptions []ScreenSubscriptionJSON `json:"subscriptions"`
}
