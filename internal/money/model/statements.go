package model

import (
	"context"
	"fmt"

	"github.com/samber/mo"
)

// Statement is one record of an Account for one period, with its Transactions in it, so that saving or replacing
// one is a single write (ADR 0014).
type Statement struct {
	ID        string   `bson:"_id"`
	AccountID string   `bson:"accountId"`
	From      string   `bson:"from"` // Days, both included
	To        string   `bson:"to"`
	Source    Source   `bson:"source"`
	FileIDs   []string `bson:"fileIds"` // Telegram's
	// Files are the FileStore objects, in FileIDs' order, leaving out any Telegram had dropped.
	Files []string `bson:"files"`
	// Total and ClosingBalance are in the Account's minor unit, None when the Statement states none.
	Total          mo.Option[int64] `bson:"total"`
	ClosingBalance mo.Option[int64] `bson:"closingBalance"`
	Transactions   []Transaction    `bson:"transactions"`
}

type Source string

var Sources = []Source{"csv", "pdf", "screenshots"}

// Transaction is one line of a Statement, counted in the month of its Day.
type Transaction struct {
	ID        string          `bson:"id"`
	Kind      TransactionKind `bson:"kind"`
	Day       string          `bson:"day"`                 // the purchase date
	Amount    int64           `bson:"amount"`              // in the Account's minor unit; negative for a refund
	Direction string          `bson:"direction,omitempty"` // a Transfer's "in" or "out"
	RawText   string          `bson:"rawText"`             // exactly as written
	Note      string          `bson:"note"`
	// OtherAccountID is a Transfer's other Account.
	OtherAccountID string `bson:"otherAccountId,omitempty"`
	Category       string `bson:"category,omitempty"` // "" until Claude says; a Transfer has none
	SubcategoryID  string `bson:"subcategoryId,omitempty"`
	MerchantID     string `bson:"merchantId,omitempty"`
	// Essential stays a pointer: with omitempty, a mo.Option holding false would be left out like None.
	Essential   *bool `bson:"essential,omitempty"`
	Unconfirmed bool  `bson:"unconfirmed,omitempty"`
	OneOff      bool  `bson:"oneOff,omitempty"`    // #241
	Duplicate   bool  `bson:"duplicate,omitempty"` // left out of every read
}

// Key tells two copies of one Transaction on two Statements from two Transactions.
func (t Transaction) Key() string {
	return fmt.Sprintf("%s|%d|%s", t.Day, t.Amount, t.RawText)
}

type TransactionKind string

const (
	Expense  TransactionKind = "expense"
	Income   TransactionKind = "income"
	Transfer TransactionKind = "transfer"
)

var TransactionKinds = []TransactionKind{Expense, Income, Transfer}

// TransactionFilter's empty fields pick any.
type TransactionFilter struct {
	AccountID                           string
	FromMonth, ToMonth                  string // both included
	Kind                                TransactionKind
	Text                                string // in the raw text or note, in any case
	Category, SubcategoryID, MerchantID string
	Unconfirmed                         mo.Option[bool]
	OneOff                              mo.Option[bool]
	Limit                               int
}

type FoundTransaction struct {
	Transaction `bson:"transaction"`
	StatementID string `bson:"statementId"`
	AccountID   string `bson:"accountId"`
}

type StatementsRepository interface {
	MovesSubcategories
	// Save gives statement and its Transactions IDs, replacing the Account's Statement for the same period.
	Save(ctx context.Context, statement Statement) mo.Result[Statement]
	Find(ctx context.Context, id string) mo.Result[Statement]
	// ForAccount is by period, without Transactions, overlapping fromDay to toDay; "" leaves that end open.
	ForAccount(ctx context.Context, accountID, fromDay, toDay string) mo.Result[[]Statement]
	Delete(ctx context.Context, id string) mo.Result[bool]
	AccountHasStatements(ctx context.Context, accountID string) mo.Result[bool]
	// HasTransaction is whether another Statement of the Account counts it, not as a Duplicate.
	HasTransaction(ctx context.Context, accountID, exceptStatementID, day string, amount int64, rawText string) mo.Result[bool]
	Duplicates(ctx context.Context, accountID, exceptStatementID string) mo.Result[[]FoundTransaction]
	// Count makes the Duplicate with id count.
	Count(ctx context.Context, id string) mo.Result[bool]
	// Transactions is by Day, without Duplicates.
	Transactions(ctx context.Context, filter TransactionFilter) mo.Result[[]FoundTransaction]
	UpdateTransaction(ctx context.Context, t Transaction) mo.Result[bool]
	FindTransaction(ctx context.Context, id string) mo.Result[FoundTransaction]
}

type LineJSON struct {
	Kind         string          `json:"kind"`
	Day          string          `json:"day"`
	Amount       float64         `json:"amount"`
	Direction    string          `json:"direction"`
	RawText      string          `json:"rawText"`
	Note         string          `json:"note"`
	OtherAccount string          `json:"otherAccount"`
	Category     string          `json:"category"`
	Subcategory  string          `json:"subcategory"`
	Merchant     string          `json:"merchant"`
	Essential    mo.Option[bool] `json:"essential"`
	Unconfirmed  bool            `json:"unconfirmed"`
	OneOff       bool            `json:"oneOff"`
}

// StatementArgsJSON is what money_save_statement is sent.
type StatementArgsJSON struct {
	Account        string             `json:"account"`
	From           string             `json:"from"`
	To             string             `json:"to"`
	Source         string             `json:"source"`
	FileIDs        []string           `json:"fileIds"`
	Total          mo.Option[float64] `json:"total"`
	ClosingBalance mo.Option[float64] `json:"closingBalance"`
	Transactions   []LineJSON         `json:"transactions"`
}

type TransactionJSON struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	Day          string  `json:"day"`
	Amount       float64 `json:"amount"`
	Direction    string  `json:"direction,omitempty"`
	RawText      string  `json:"rawText"`
	Note         string  `json:"note"`
	OtherAccount string  `json:"otherAccount,omitempty"`
	Category     string  `json:"category,omitempty"`
	Subcategory  string  `json:"subcategory,omitempty"`
	Merchant     string  `json:"merchant,omitempty"`
	// EssentialOverride stays a pointer, as omitempty must keep false. Essential is what it counts as: its override,
	// else its Subcategory's mark, else null.
	EssentialOverride *bool           `json:"essentialOverride,omitempty"`
	Essential         mo.Option[bool] `json:"essential"`
	Unconfirmed       bool            `json:"unconfirmed,omitempty"`
	OneOff            bool            `json:"oneOff,omitempty"`
	Statement         string          `json:"statement,omitempty"`
	Account           string          `json:"account,omitempty"`
}

type StatementJSON struct {
	ID      string   `json:"id"`
	Account string   `json:"account"`
	From    string   `json:"from"`
	To      string   `json:"to"`
	Source  string   `json:"source"`
	FileIDs []string `json:"fileIds"`
	// MissingFiles are the file_ids Telegram had dropped, and FilesNote why none were kept.
	Files          []string           `json:"files"`
	MissingFiles   []string           `json:"missingFiles,omitempty"`
	FilesNote      string             `json:"filesNote,omitempty"`
	Total          mo.Option[float64] `json:"total"`
	ClosingBalance mo.Option[float64] `json:"closingBalance"`
	Transactions   []TransactionJSON  `json:"transactions,omitempty"`
	// Late counts the Transactions dated before the period, and Skipped those left out as another Statement has them.
	Late    int `json:"late,omitempty"`
	Skipped int `json:"skipped,omitempty"`
}

// MonthJSON is what money_get_month answers.
type MonthJSON struct {
	Month    string `json:"month"`
	Complete bool   `json:"complete"`
	// Missing are the Accounts the month waits for, and Late those that don't hold it and haven't reached its end.
	Missing []AccountRefJSON `json:"missing"`
	Late    []AccountRefJSON `json:"late"`
}

type AccountRefJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
