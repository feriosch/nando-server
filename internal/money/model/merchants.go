package model

import (
	"context"

	"github.com/samber/mo"
)

// Merchant is who a Transaction was with, with the Category and Subcategory its Transactions usually take; none for
// one that sells everything (ADR 0014).
type Merchant struct {
	ID            string   `bson:"_id"`
	Name          string   `bson:"name"`
	RawTexts      []string `bson:"rawTexts"` // the Statements' texts it was seen as
	Category      string   `bson:"category"`
	SubcategoryID string   `bson:"subcategoryId"`
}

type MerchantsRepository interface {
	MovesSubcategories
	Insert(ctx context.Context, m Merchant) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[Merchant]
	// WithRawText is the Merchant seen as rawText exactly, else the one named rawText in any case.
	WithRawText(ctx context.Context, rawText string) mo.Result[Merchant]
	// List is by name.
	List(ctx context.Context) mo.Result[[]Merchant]
	Replace(ctx context.Context, m Merchant) mo.Result[bool]
}

type MerchantJSON struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	RawTexts    []string `json:"rawTexts"`
	Category    string   `json:"category"`
	Subcategory string   `json:"subcategory"`
}
