package model

import (
	"context"

	"github.com/samber/mo"
)

// Category is where an Expense or Income belongs, from one fixed list so that months always compare (ADR 0014).
type Category struct {
	Key  string // as the Tools and the database name it
	Name string
	Kind TransactionKind
}

// Categories are in the order they are shown.
var Categories = []Category{
	{"rent", "Rent", Expense},
	{"utilities", "Water, Gas & Electricity", Expense},
	{"phone_internet", "Phone & Internet", Expense},
	{"groceries", "Groceries", Expense},
	{"eating_out", "Eating Out", Expense},
	{"convenience_store", "Convenience Store", Expense},
	{"public_transport", "Public Transport", Expense},
	{"travel", "Travel", Expense},
	{"subscriptions", "Subscriptions", Expense},
	{"shopping", "Shopping", Expense},
	{"personal_care", "Personal Care", Expense},
	{"beauty", "Beauty", Expense},
	{"health", "Health", Expense},
	{"entertainment", "Entertainment", Expense},
	{"education", "Education", Expense},
	{"gifts", "Gifts", Expense},
	{"fees_interest", "Fees & Interest", Expense},
	{"cash_paypay", "Cash & PayPay (unitemized)", Expense},
	{"other", "Other", Expense},
	{"salary", "Salary", Income},
	{"interest", "Interest", Income},
	{"other_income", "Other income", Income},
}

func CategoryOf(key string) (Category, bool) {
	for _, c := range Categories {
		if c.Key == key {
			return c, true
		}
	}
	return Category{}, false
}

// Subcategory is a finer place inside a Category, Essential or Optional (ADR 0014).
type Subcategory struct {
	ID        string `bson:"_id"`
	Category  string `bson:"category"`
	Name      string `bson:"name"`
	Essential bool   `bson:"essential"`
}

type SubcategoriesRepository interface {
	Insert(ctx context.Context, s Subcategory) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[Subcategory]
	// Named is the Category's Subcategory called name, in any case.
	Named(ctx context.Context, category, name string) mo.Result[Subcategory]
	// List is by name.
	List(ctx context.Context) mo.Result[[]Subcategory]
	Replace(ctx context.Context, s Subcategory) mo.Result[bool]
	Delete(ctx context.Context, id string) mo.Result[bool]
}

// MovesSubcategories is a repository whose documents point at Subcategories.
type MovesSubcategories interface {
	// MoveSubcategory points everything at from at into, in intoCategory, instead.
	MoveSubcategory(ctx context.Context, from, into, intoCategory string) mo.Result[bool]
}

type SubcategoryJSON struct {
	ID        string `json:"id"`
	Category  string `json:"category"`
	Name      string `json:"name"`
	Essential bool   `json:"essential"`
}

type CategoryJSON struct {
	Key           string            `json:"key"`
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	Subcategories []SubcategoryJSON `json:"subcategories"`
}
