package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
	"github.com/feriosch/nando-server/internal/money/utils"
)

// SubscriptionsService keeps the Subscriptions and says which are late (ADR 0014).
type SubscriptionsService struct {
	subscriptions model.SubscriptionsRepository
	merchants     *MerchantsService
	categories    *CategoriesService
	statements    model.StatementsRepository
	core          coremodel.CoreService
}

func NewSubscriptions(subscriptions model.SubscriptionsRepository, merchants *MerchantsService, categories *CategoriesService, statements model.StatementsRepository, core coremodel.CoreService) *SubscriptionsService {
	return &SubscriptionsService{subscriptions: subscriptions, merchants: merchants, categories: categories, statements: statements, core: core}
}

// seenUntil is the last Day a missing charge of sub could show by (info.md).
func (s *SubscriptionsService) seenUntil(ctx context.Context, sub model.Subscription, today string) mo.Result[string] {
	if !sub.Active {
		return mo.Ok(today)
	}
	charges, err := s.statements.Transactions(ctx, model.TransactionFilter{MerchantID: sub.MerchantID, Kind: model.Expense}).Get()
	if err != nil {
		return mo.Err[string](err)
	}
	if len(charges) == 0 {
		return mo.Ok(today)
	}
	last := charges[len(charges)-1]
	statements, err := s.statements.ForAccount(ctx, last.AccountID, "", "").Get()
	if err != nil {
		return mo.Err[string](err)
	}
	// Follow the Statements from the last charge's while each starts by the day after the one before ends.
	reach := ""
	for _, st := range statements {
		switch {
		case reach == "" && st.ID == last.StatementID:
			reach = st.To
		case reach != "" && st.From <= utils.AddDays(reach, 1):
			reach = max(reach, st.To)
		}
	}
	if reach == "" || reach > today {
		return mo.Ok(today)
	}
	return mo.Ok(reach)
}

const lateAfter = 7 * 24 * time.Hour

var everies = []string{"monthly", "yearly"}

// isLate is whether s is active and its expected charge is more than a week before until.
func isLate(s model.Subscription, until string) bool {
	last, err := time.Parse(utils.DayLayout, s.LastCharged)
	if err != nil || !s.Active {
		return false
	}
	next := last.AddDate(0, 1, 0)
	if s.Every == "yearly" {
		next = last.AddDate(1, 0, 0)
	}
	seen, _ := time.Parse(utils.DayLayout, until)
	return seen.Sub(next) > lateAfter
}

func toSubscriptionJSON(s model.Subscription, until string) model.SubscriptionJSON {
	return model.SubscriptionJSON{
		ID: s.ID, Merchant: s.MerchantID, Amount: utils.FromMinor(s.Currency, s.Amount), Currency: s.Currency,
		Every: s.Every, LastCharged: s.LastCharged, Category: s.Category, Subcategory: s.SubcategoryID,
		Essential: s.Essential, Active: s.Active, Late: isLate(s, until),
	}
}

// List is every Subscription, active ones first, then by last charge.
func (s *SubscriptionsService) List(ctx context.Context) mo.Result[[]model.SubscriptionJSON] {
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[[]model.SubscriptionJSON](err)
	}
	list, err := s.subscriptions.List(ctx).Get()
	if err != nil {
		return mo.Err[[]model.SubscriptionJSON](err)
	}
	answer := make([]model.SubscriptionJSON, len(list))
	for i, sub := range list {
		until, err := s.seenUntil(ctx, sub, string(today)).Get()
		if err != nil {
			return mo.Err[[]model.SubscriptionJSON](err)
		}
		answer[i] = toSubscriptionJSON(sub, until)
	}
	return mo.Ok(answer)
}

func (s *SubscriptionsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "money_save_subscription",
		Description: "Saves a Subscription: without id, a new one (merchant, amount, currency, every, lastCharged and " +
			"essential needed); with id, only the fields given change, such as a new lastCharged or active false once " +
			"the Owner cancelled it. Answers it, late when active and more than a week past its expected charge, by the " +
			"Statements of the Account that last charged it (never past today).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"merchant":{"type":"string"},` +
			`"amount":{"type":"number"},"currency":{"type":"string","enum":["JPY","MXN"]},` +
			`"every":{"type":"string","enum":["monthly","yearly"]},"lastCharged":{"type":"string","description":"YYYY-MM-DD"},` +
			`"category":{"type":"string"},"subcategory":{"type":"string"},"essential":{"type":"boolean"},"active":{"type":"boolean"}}}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveSubscriptionTool(ctx, arguments).Get()
		},
	}, {
		Name: "money_list_subscriptions",
		Description: "Every Subscription, active ones first, then by last charge, each saying whether it is late: more " +
			"than a week past its expected charge, by the Statements of the Account that last charged it (never past today).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return s.List(ctx).Get()
		},
	}}
}

func (s *SubscriptionsService) saveSubscriptionTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID          *string  `json:"id"`
		Merchant    *string  `json:"merchant"`
		Amount      *float64 `json:"amount"`
		Currency    *string  `json:"currency"`
		Every       *string  `json:"every"`
		LastCharged *string  `json:"lastCharged"`
		Category    *string  `json:"category"`
		Subcategory *string  `json:"subcategory"`
		Essential   *bool    `json:"essential"`
		Active      *bool    `json:"active"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](utils.Refusal{Message: "send amount as a number, essential and active as true or false, and the rest as strings"})
	}
	sub := model.Subscription{Active: true}
	if args.ID != nil {
		found, err := s.subscriptions.Find(ctx, *args.ID).Get()
		if errors.Is(err, coreutils.ErrNotFound) {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("there's no such Subscription %q", *args.ID)})
		}
		if err != nil {
			return mo.Err[any](err)
		}
		sub = found
	} else if args.Merchant == nil || args.Amount == nil || args.Currency == nil || args.Every == nil || args.LastCharged == nil || args.Essential == nil {
		return mo.Err[any](utils.Refusal{Message: "a new Subscription needs merchant, amount, currency, every, lastCharged and essential"})
	}
	if args.Merchant != nil {
		if err := s.merchants.find(ctx, *args.Merchant).Error(); err != nil {
			return mo.Err[any](err)
		}
		sub.MerchantID = *args.Merchant
	}
	if args.Currency != nil {
		if !slices.Contains(model.Currencies, *args.Currency) {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("currency %q isn't JPY or MXN", *args.Currency)})
		}
		if args.Amount == nil && *args.Currency != sub.Currency {
			return mo.Err[any](utils.Refusal{Message: "a new currency needs its amount too"})
		}
		sub.Currency = *args.Currency
	}
	if args.Amount != nil {
		minor, err := utils.ToMinor(sub.Currency, *args.Amount).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		if minor <= 0 {
			return mo.Err[any](utils.Refusal{Message: "amount must be above 0"})
		}
		sub.Amount = minor
	}
	if args.Every != nil {
		if !slices.Contains(everies, *args.Every) {
			return mo.Err[any](utils.Refusal{Message: "every must be monthly or yearly"})
		}
		sub.Every = *args.Every
	}
	if args.LastCharged != nil {
		if !utils.IsDay(*args.LastCharged) {
			return mo.Err[any](utils.Refusal{Message: "lastCharged must be a Day, YYYY-MM-DD"})
		}
		sub.LastCharged = *args.LastCharged
	}
	if args.Category != nil {
		// A new Category clears the Subcategory, unless one is given too.
		sub.Category, sub.SubcategoryID = *args.Category, ""
	}
	if args.Subcategory != nil {
		sub.SubcategoryID = *args.Subcategory
	}
	if err := s.categories.checkPlace(ctx, model.Expense, sub.Category, sub.SubcategoryID); err != nil {
		return mo.Err[any](utils.Refusal{Message: err.Error()})
	}
	if args.Essential != nil {
		sub.Essential = *args.Essential
	}
	if args.Active != nil {
		sub.Active = *args.Active
	}
	// Read before writing, so that a failed read doesn't leave a saved Subscription a retry would save again.
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	until, err := s.seenUntil(ctx, sub, string(today)).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	if sub.ID == "" {
		id, err := s.subscriptions.Insert(ctx, sub).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		sub.ID = id
	} else if err := s.subscriptions.Replace(ctx, sub).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](toSubscriptionJSON(sub, until))
}
