package model

import "github.com/samber/mo"

// The totals are in yen. OneOff is the part of a total that is One-offs, which Previous and Average3 leave out:
// compare them with Total − OneOff.

// CategoryTotalJSON's Previous and Average3 stay pointers, as omitempty must keep 0.
type CategoryTotalJSON struct {
	Category      string                 `json:"category"`
	Name          string                 `json:"name"`
	Total         int64                  `json:"total"`
	OneOff        int64                  `json:"oneOff"`
	Previous      *int64                 `json:"previous,omitempty"`
	Average3      *int64                 `json:"average3,omitempty"`
	Subcategories []SubcategoryTotalJSON `json:"bySubcategory,omitempty"`
}

// SubcategoryTotalJSON's empty subcategory is what has none.
type SubcategoryTotalJSON struct {
	Subcategory string `json:"subcategory"`
	Name        string `json:"name"`
	Total       int64  `json:"total"`
}

type SpendingJSON struct {
	Total      int64               `json:"total"`
	OneOff     int64               `json:"oneOff"`
	Previous   mo.Option[int64]    `json:"previous"`
	Average3   mo.Option[int64]    `json:"average3"`
	Essential  int64               `json:"essential"`
	Optional   int64               `json:"optional"`
	Unmarked   int64               `json:"unmarked"`
	ByCategory []CategoryTotalJSON `json:"byCategory"`
}

type IncomeJSON struct {
	Total      int64               `json:"total"`
	ByCategory []CategoryTotalJSON `json:"byCategory"`
}

// BalanceJSON is in the Account's currency and in yen at the month-end Rate. A card's is what it owes, below 0.
type BalanceJSON struct {
	Account  string  `json:"account"`
	Name     string  `json:"name"`
	Currency string  `json:"currency"`
	Balance  float64 `json:"balance"`
	Yen      int64   `json:"yen"`
}

// NetWorthJSON's Missing are the Accounts with no balance near the month's end.
type NetWorthJSON struct {
	Total    int64            `json:"total"`
	Previous mo.Option[int64] `json:"previous"`
	Accounts []BalanceJSON    `json:"accounts"`
	Missing  []AccountRefJSON `json:"missing"`
}

// ReturnJSON is how much a savings or investment Account grew, less what was Transferred in.
type ReturnJSON struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Yen     int64  `json:"yen"`
}

type UnconfirmedJSON struct {
	Count int   `json:"count"`
	Yen   int64 `json:"yen"`
}

// MonthTotalsJSON is what money_get_month_totals answers.
type MonthTotalsJSON struct {
	Month       string              `json:"month"`
	Complete    bool                `json:"complete"`
	Missing     []AccountRefJSON    `json:"missing"`
	Rate        mo.Option[RateJSON] `json:"rate"` // when a peso amount was turned into yen
	Spending    SpendingJSON        `json:"spending"`
	Income      IncomeJSON          `json:"income"`
	NetWorth    NetWorthJSON        `json:"netWorth"`
	Returns     []ReturnJSON        `json:"returns"`
	SavingRate  mo.Option[float64]  `json:"savingRate"`
	Unconfirmed UnconfirmedJSON     `json:"unconfirmed"`
}

// MonthSumJSON is one month as money_get_totals answers it.
type MonthSumJSON struct {
	Month      string           `json:"month"`
	Spending   int64            `json:"spending"`
	OneOff     int64            `json:"oneOff"`
	Income     int64            `json:"income"`
	ByCategory map[string]int64 `json:"byCategory"`
}

// CardJSON is the Money Home Card: the latest Complete month, never the one under way, as Statements arrive after a
// month ends (ADR 0014).
type CardJSON struct {
	Month    string `json:"month"`
	Spending struct {
		Total     int64            `json:"total"`
		OneOff    int64            `json:"oneOff"`
		Average3  mo.Option[int64] `json:"average3"`
		Essential int64            `json:"essential"`
		Optional  int64            `json:"optional"`
		Unmarked  int64            `json:"unmarked"`
	} `json:"spending"`
	NetWorth struct {
		Total    int64            `json:"total"`
		Previous mo.Option[int64] `json:"previous"`
		Missing  []AccountRefJSON `json:"missing"`
	} `json:"netWorth"`
	Unconfirmed int `json:"unconfirmed"` // in every month
}

// MonthSummaryJSON is one Complete month as the Money screen lists it.
type MonthSummaryJSON struct {
	Month    string `json:"month"`
	Spending struct {
		Total     int64 `json:"total"`
		OneOff    int64 `json:"oneOff"`
		Essential int64 `json:"essential"`
		Optional  int64 `json:"optional"`
		Unmarked  int64 `json:"unmarked"`
	} `json:"spending"`
	Income     int64              `json:"income"`
	SavingRate mo.Option[float64] `json:"savingRate"`
	NetWorth   struct {
		Total   int64            `json:"total"`
		Missing []AccountRefJSON `json:"missing"`
	} `json:"netWorth"`
}

// ScreenTransactionJSON is an Expense as a Category's page lists it.
type ScreenTransactionJSON struct {
	ID          string          `json:"id"`
	Day         string          `json:"day"`
	Merchant    string          `json:"merchant"` // its raw text without one
	Amount      float64         `json:"amount"`
	Currency    string          `json:"currency"`
	Yen         int64           `json:"yen"`
	OneOff      bool            `json:"oneOff"`
	Account     string          `json:"account"`
	Subcategory string          `json:"subcategory"`
	Essential   mo.Option[bool] `json:"essential"` // None when unmarked
	Unconfirmed bool            `json:"unconfirmed"`
	Note        string          `json:"note"`
}

type CategoryMonthJSON struct {
	Month  string `json:"month"`
	Total  int64  `json:"total"`
	OneOff int64  `json:"oneOff"`
}

// CategoryPageJSON is an expense Category's page for a Complete month, with up to 12 months of history, oldest first.
type CategoryPageJSON struct {
	Month         string                  `json:"month"`
	Category      string                  `json:"category"`
	Name          string                  `json:"name"`
	Total         int64                   `json:"total"`
	OneOff        int64                   `json:"oneOff"`
	Previous      mo.Option[int64]        `json:"previous"`
	Average3      mo.Option[int64]        `json:"average3"`
	Subcategories []SubcategoryTotalJSON  `json:"subcategories"`
	Transactions  []ScreenTransactionJSON `json:"transactions"`
	History       []CategoryMonthJSON     `json:"history"`
}

// NetWorthMonthJSON's Missing are left out of Total.
type NetWorthMonthJSON struct {
	Month    string           `json:"month"`
	Total    int64            `json:"total"`
	Accounts []BalanceJSON    `json:"accounts"`
	Returns  []ReturnJSON     `json:"returns"`
	Missing  []AccountRefJSON `json:"missing"`
}
