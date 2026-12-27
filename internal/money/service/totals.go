package service

import (
	"context"
	"encoding/json"
	"math"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/money/model"
	"github.com/feriosch/nando-server/internal/money/utils"
)

// TotalsService works out months' totals in yen (ADR 0014).
type TotalsService struct {
	statements    model.StatementsRepository
	accounts      *AccountsService
	categories    *CategoriesService
	rates         *RatesService
	statementsSvc *StatementsService
}

func NewTotals(statements model.StatementsRepository, accounts *AccountsService, categories *CategoriesService, rates *RatesService, statementsSvc *StatementsService) *TotalsService {
	return &TotalsService{statements: statements, accounts: accounts, categories: categories, rates: rates, statementsSvc: statementsSvc}
}

// balanceWithin is how many Days from a month's last Day a balance still counts as its month-end one.
const balanceWithin = 10

const maxTotalsMonths = 36

// converter turns amounts into yen at one month's Rate, fetched only when a peso amount needs it.
type converter struct {
	month string
	rates *RatesService
	rate  mo.Option[model.RateJSON]
}

// yen is minor in yen: at the month's average, or at its end for a balance.
func (c *converter) yen(ctx context.Context, currency string, minor int64, monthEnd bool) mo.Result[int64] {
	if currency == "JPY" {
		return mo.Ok(minor)
	}
	if c.rate.IsAbsent() {
		rate, err := c.rates.Rate(ctx, c.month).Get()
		if err != nil {
			return mo.Err[int64](err)
		}
		c.rate = mo.Some(rate)
	}
	rate := c.rate.MustGet().Average
	if monthEnd {
		rate = c.rate.MustGet().MonthEnd
	}
	return mo.Ok(int64(math.Round(utils.FromMinor(currency, minor) * rate)))
}

// figures are one month's spending and income in yen.
type figures struct {
	spending, income              int64
	essential, optional, unmarked int64
	// One-offs are left out of comparisons.
	oneOff                       int64
	oneOffByCategory             map[string]int64
	byCategory, incomeByCategory map[string]int64
	bySubcategory                map[string]map[string]int64
	unconfirmed                  model.UnconfirmedJSON
	// netIn is, by Account, the money Transferred in less out, in its own currency (info.md).
	netIn map[string]int64
}

func (s *TotalsService) figures(ctx context.Context, month string, currencies map[string]string, essentials marks, conv *converter) mo.Result[figures] {
	found, err := s.statements.Transactions(ctx, model.TransactionFilter{FromMonth: month, ToMonth: month}).Get()
	if err != nil {
		return mo.Err[figures](err)
	}
	f := figures{byCategory: map[string]int64{}, incomeByCategory: map[string]int64{}, bySubcategory: map[string]map[string]int64{},
		netIn: map[string]int64{}, oneOffByCategory: map[string]int64{}}
	own, counterpart := map[string]int64{}, map[string]int64{}
	hasOwn := map[string]bool{}
	for _, t := range found {
		currency := currencies[t.AccountID]
		if t.Kind == model.Transfer {
			sign := int64(1)
			if t.Direction == "out" {
				sign = -1
			}
			own[t.AccountID] += sign * t.Amount
			hasOwn[t.AccountID] = true
			if t.OtherAccountID != "" && currencies[t.OtherAccountID] == currency {
				counterpart[t.OtherAccountID] -= sign * t.Amount
			}
			if t.Unconfirmed {
				f.unconfirmed.Count++
			}
			continue
		}
		yen, err := conv.yen(ctx, currency, t.Amount, false).Get()
		if err != nil {
			return mo.Err[figures](err)
		}
		if t.Unconfirmed {
			f.unconfirmed.Count++
			f.unconfirmed.Yen += abs(yen)
		}
		if t.Kind == model.Income {
			f.income += yen
			f.incomeByCategory[t.Category] += yen
			continue
		}
		f.spending += yen
		f.byCategory[t.Category] += yen
		if t.OneOff {
			f.oneOff += yen
			f.oneOffByCategory[t.Category] += yen
		}
		if f.bySubcategory[t.Category] == nil {
			f.bySubcategory[t.Category] = map[string]int64{}
		}
		f.bySubcategory[t.Category][t.SubcategoryID] += yen
		mark, marked := essentials.of(t.Transaction)
		switch {
		case !marked:
			f.unmarked += yen
		case mark:
			f.essential += yen
		default:
			f.optional += yen
		}
	}
	for id := range currencies {
		if hasOwn[id] {
			f.netIn[id] = own[id]
		} else {
			f.netIn[id] = counterpart[id]
		}
	}
	return mo.Ok(f)
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// tracked is whether month is part of the Owner's history: any Account is tracked in it.
func tracked(accounts []model.Account, month string) bool {
	for _, a := range accounts {
		if a.TracksIn(month) {
			return true
		}
	}
	return false
}

// balance is account's month-end balance, in its minor unit, and whether it has one (info.md).
func (s *TotalsService) balance(ctx context.Context, account model.Account, month string) (int64, bool, error) {
	last := utils.LastDay(month)
	near, err := s.statements.ForAccount(ctx, account.ID, utils.AddDays(last, -balanceWithin), utils.AddDays(last, balanceWithin)).Get()
	if err != nil {
		return 0, false, err
	}
	best, found, bestDistance := int64(0), false, balanceWithin+1
	for _, st := range near {
		amount := st.ClosingBalance
		if amount.IsAbsent() && account.Kind == model.KindCard {
			amount = st.Total
		}
		if amount.IsAbsent() {
			continue
		}
		distance := dayDistance(st.To, last)
		balanceOnly := account.Kind == model.KindSavings || account.Kind == model.KindInvestment
		if distance > balanceWithin || distance >= bestDistance || (st.To > last && !balanceOnly) {
			continue
		}
		best, found, bestDistance = amount.MustGet(), true, distance
		if account.Kind == model.KindCard {
			best = -abs(best)
		}
	}
	return best, found, nil
}

func dayDistance(a, b string) int {
	for n := 0; n <= balanceWithin; n++ {
		if utils.AddDays(a, n) == b || utils.AddDays(a, -n) == b {
			return n
		}
	}
	return balanceWithin + 1
}

// netWorth is month's net worth, the Accounts' balances, and whether any had one.
func (s *TotalsService) netWorth(ctx context.Context, accounts []model.Account, month string, conv *converter) (model.NetWorthJSON, map[string]int64, bool, error) {
	nw := model.NetWorthJSON{Accounts: []model.BalanceJSON{}, Missing: []model.AccountRefJSON{}}
	balances := map[string]int64{}
	for _, a := range accounts {
		if !a.TracksIn(month) {
			continue
		}
		minor, ok, err := s.balance(ctx, a, month)
		if err != nil {
			return nw, nil, false, err
		}
		if !ok {
			nw.Missing = append(nw.Missing, model.AccountRefJSON{ID: a.ID, Name: a.Name})
			continue
		}
		yen, err := conv.yen(ctx, a.Currency, minor, true).Get()
		if err != nil {
			return nw, nil, false, err
		}
		balances[a.ID] = minor
		nw.Total += yen
		nw.Accounts = append(nw.Accounts, model.BalanceJSON{Account: a.ID, Name: a.Name, Currency: a.Currency, Balance: utils.FromMinor(a.Currency, minor), Yen: yen})
	}
	return nw, balances, len(balances) > 0, nil
}

func (s *TotalsService) MonthTotals(ctx context.Context, month string) mo.Result[model.MonthTotalsJSON] {
	accounts, err := s.accounts.accounts.List(ctx).Get()
	if err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	currencies := map[string]string{}
	for _, a := range accounts {
		currencies[a.ID] = a.Currency
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	names, err := s.categories.subcategoryNames(ctx).Get()
	if err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	conv := &converter{month: month, rates: s.rates}
	this, err := s.figures(ctx, month, currencies, essentials, conv).Get()
	if err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	// The months before, for comparing: those that are part of the history.
	var before []figures
	for n := 1; n <= 3; n++ {
		m := utils.AddMonths(month, -n)
		if !tracked(accounts, m) {
			break
		}
		f, err := s.figures(ctx, m, currencies, essentials, &converter{month: m, rates: s.rates}).Get()
		if err != nil {
			return mo.Err[model.MonthTotalsJSON](err)
		}
		before = append(before, f)
	}
	answer := model.MonthTotalsJSON{Month: month, Returns: []model.ReturnJSON{}}
	complete, err := s.statementsSvc.Month(ctx, month).Get()
	if err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	answer.Complete, answer.Missing = complete.Complete, complete.Missing
	answer.Spending = model.SpendingJSON{
		Total: this.spending, OneOff: this.oneOff, Essential: this.essential, Optional: this.optional, Unmarked: this.unmarked,
		ByCategory: []model.CategoryTotalJSON{},
	}
	answer.Spending.Previous, answer.Spending.Average3 = compare(before, func(f figures) int64 { return f.spending - f.oneOff })
	answer.Income = model.IncomeJSON{Total: this.income, ByCategory: []model.CategoryTotalJSON{}}
	for _, c := range model.Categories {
		if total, ok := this.incomeByCategory[c.Key]; ok {
			answer.Income.ByCategory = append(answer.Income.ByCategory, model.CategoryTotalJSON{Category: c.Key, Name: c.Name, Total: total})
		}
	}
	if total, ok := this.incomeByCategory[""]; ok {
		answer.Income.ByCategory = append(answer.Income.ByCategory, model.CategoryTotalJSON{Category: "", Name: "Uncategorized", Total: total})
	}
	for _, c := range append(model.Categories, model.Category{Key: "", Name: "Uncategorized", Kind: model.Expense}) {
		total, ok := this.byCategory[c.Key]
		if !ok || c.Kind != model.Expense {
			continue
		}
		ct := model.CategoryTotalJSON{Category: c.Key, Name: c.Name, Total: total, OneOff: this.oneOffByCategory[c.Key]}
		previous, average3 := compare(before, func(f figures) int64 { return f.byCategory[c.Key] - f.oneOffByCategory[c.Key] })
		ct.Previous, ct.Average3 = previous.ToPointer(), average3.ToPointer()
		for sub, subTotal := range this.bySubcategory[c.Key] {
			ct.Subcategories = append(ct.Subcategories, model.SubcategoryTotalJSON{Subcategory: sub, Name: names[sub], Total: subTotal})
		}
		sortSubcategoryTotals(ct.Subcategories)
		answer.Spending.ByCategory = append(answer.Spending.ByCategory, ct)
	}
	nw, balances, _, err := s.netWorth(ctx, accounts, month, conv)
	if err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	previousMonth := utils.AddMonths(month, -1)
	prevConv := &converter{month: previousMonth, rates: s.rates}
	prev, prevBalances, any, err := s.netWorth(ctx, accounts, previousMonth, prevConv)
	if err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	if any {
		nw.Previous = mo.Some(prev.Total)
	}
	answer.NetWorth = nw
	if answer.Returns, err = returns(ctx, accounts, balances, prevBalances, this.netIn, conv).Get(); err != nil {
		return mo.Err[model.MonthTotalsJSON](err)
	}
	answer.SavingRate = savingRate(this)
	answer.Unconfirmed = this.unconfirmed
	answer.Rate = conv.rate
	return mo.Ok(answer)
}

// returns is each savings and investment Account's growth less what was Transferred in, in yen at the month's end.
func returns(ctx context.Context, accounts []model.Account, balances, prevBalances, netIn map[string]int64, conv *converter) mo.Result[[]model.ReturnJSON] {
	list := []model.ReturnJSON{}
	for _, a := range accounts {
		if a.Kind != model.KindSavings && a.Kind != model.KindInvestment {
			continue
		}
		now, ok := balances[a.ID]
		then, okBefore := prevBalances[a.ID]
		if !ok || !okBefore {
			continue
		}
		yen, err := conv.yen(ctx, a.Currency, now-then-netIn[a.ID], true).Get()
		if err != nil {
			return mo.Err[[]model.ReturnJSON](err)
		}
		list = append(list, model.ReturnJSON{Account: a.ID, Name: a.Name, Yen: yen})
	}
	return mo.Ok(list)
}

func (s *TotalsService) NetWorths(ctx context.Context, months []string) mo.Result[[]model.NetWorthMonthJSON] {
	accounts, err := s.accounts.accounts.List(ctx).Get()
	if err != nil {
		return mo.Err[[]model.NetWorthMonthJSON](err)
	}
	currencies := map[string]string{}
	for _, a := range accounts {
		currencies[a.ID] = a.Currency
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[[]model.NetWorthMonthJSON](err)
	}
	// A month and the one after it share one reading.
	type reading struct {
		nw       model.NetWorthJSON
		balances map[string]int64
	}
	read := map[string]reading{}
	readMonth := func(m string, conv *converter) (reading, error) {
		if r, ok := read[m]; ok {
			return r, nil
		}
		nw, balances, _, err := s.netWorth(ctx, accounts, m, conv)
		if err != nil {
			return reading{}, err
		}
		read[m] = reading{nw: nw, balances: balances}
		return read[m], nil
	}
	list := []model.NetWorthMonthJSON{}
	for _, m := range months {
		conv := &converter{month: m, rates: s.rates}
		this, err := readMonth(m, conv)
		if err != nil {
			return mo.Err[[]model.NetWorthMonthJSON](err)
		}
		previousMonth := utils.AddMonths(m, -1)
		before, err := readMonth(previousMonth, &converter{month: previousMonth, rates: s.rates})
		if err != nil {
			return mo.Err[[]model.NetWorthMonthJSON](err)
		}
		f, err := s.figures(ctx, m, currencies, essentials, conv).Get()
		if err != nil {
			return mo.Err[[]model.NetWorthMonthJSON](err)
		}
		month := model.NetWorthMonthJSON{Month: m, Total: this.nw.Total, Accounts: this.nw.Accounts, Missing: this.nw.Missing}
		if month.Returns, err = returns(ctx, accounts, this.balances, before.balances, f.netIn, conv).Get(); err != nil {
			return mo.Err[[]model.NetWorthMonthJSON](err)
		}
		list = append(list, month)
	}
	return mo.Ok(list)
}

// savingRate is (income − spending) ÷ income, to 4 decimals, or None without income.
func savingRate(f figures) mo.Option[float64] {
	if f.income <= 0 {
		return mo.None[float64]()
	}
	return mo.Some(math.Round(float64(f.income-f.spending)/float64(f.income)*10000) / 10000)
}

func (s *TotalsService) Summaries(ctx context.Context, months []string) mo.Result[[]model.MonthSummaryJSON] {
	accounts, err := s.accounts.accounts.List(ctx).Get()
	if err != nil {
		return mo.Err[[]model.MonthSummaryJSON](err)
	}
	currencies := map[string]string{}
	for _, a := range accounts {
		currencies[a.ID] = a.Currency
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[[]model.MonthSummaryJSON](err)
	}
	list := []model.MonthSummaryJSON{}
	for _, m := range months {
		conv := &converter{month: m, rates: s.rates}
		f, err := s.figures(ctx, m, currencies, essentials, conv).Get()
		if err != nil {
			return mo.Err[[]model.MonthSummaryJSON](err)
		}
		nw, _, _, err := s.netWorth(ctx, accounts, m, conv)
		if err != nil {
			return mo.Err[[]model.MonthSummaryJSON](err)
		}
		summary := model.MonthSummaryJSON{Month: m, Income: f.income, SavingRate: savingRate(f)}
		summary.Spending.Total, summary.Spending.OneOff, summary.Spending.Essential = f.spending, f.oneOff, f.essential
		summary.Spending.Optional, summary.Spending.Unmarked = f.optional, f.unmarked
		summary.NetWorth.Total, summary.NetWorth.Missing = nw.Total, nw.Missing
		list = append(list, summary)
	}
	return mo.Ok(list)
}

// compare is the value of the month before, and the average of up to 3 before, from before, newest first.
func compare(before []figures, value func(figures) int64) (previous, average3 mo.Option[int64]) {
	if len(before) == 0 {
		return mo.None[int64](), mo.None[int64]()
	}
	p := value(before[0])
	sum := int64(0)
	for _, f := range before {
		sum += value(f)
	}
	avg := int64(math.Round(float64(sum) / float64(len(before))))
	return mo.Some(p), mo.Some(avg)
}

func (s *TotalsService) Totals(ctx context.Context, fromMonth, toMonth string) mo.Result[[]model.MonthSumJSON] {
	accounts, err := s.accounts.accounts.List(ctx).Get()
	if err != nil {
		return mo.Err[[]model.MonthSumJSON](err)
	}
	currencies := map[string]string{}
	for _, a := range accounts {
		currencies[a.ID] = a.Currency
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[[]model.MonthSumJSON](err)
	}
	list := []model.MonthSumJSON{}
	for m := fromMonth; m <= toMonth; m = utils.AddMonths(m, 1) {
		f, err := s.figures(ctx, m, currencies, essentials, &converter{month: m, rates: s.rates}).Get()
		if err != nil {
			return mo.Err[[]model.MonthSumJSON](err)
		}
		list = append(list, model.MonthSumJSON{Month: m, Spending: f.spending, OneOff: f.oneOff, Income: f.income, ByCategory: f.byCategory})
	}
	return mo.Ok(list)
}

func (s *TotalsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "money_get_month_totals",
		Description: "month's (YYYY-MM) totals in yen, each amount turned into yen at the month's Rate: spending " +
			"(total, by Category and Subcategory, Essential against Optional against unmarked, each against the month " +
			"before and the average of up to 3 before, which leave One-offs out: compare them with total less oneOff, the " +
			"One-offs' part), income by Category (Transfers are neither), net worth (each " +
			"Account's month-end balance; a card's is what it owes), Return of savings and investments (their growth " +
			"less what was Transferred in), the saving rate ((income − spending) ÷ income, without Return), the " +
			"Unconfirmed Transactions, and whether the month is Complete.",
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
			return s.MonthTotals(ctx, args.Month).Get()
		},
	}, {
		Name: "money_get_totals",
		Description: "Each month's spending (with oneOff, the part that is One-offs) and income in yen, and spending by Category key, from fromMonth to " +
			"toMonth (YYYY-MM, at most 36 months), for questions over time such as how much went on eating out since summer.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"fromMonth":{"type":"string"},"toMonth":{"type":"string"}},"required":["fromMonth","toMonth"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			var args struct {
				FromMonth string `json:"fromMonth"`
				ToMonth   string `json:"toMonth"`
			}
			if err := json.Unmarshal(arguments, &args); err != nil {
				return nil, err
			}
			if !utils.IsMonth(args.FromMonth) || !utils.IsMonth(args.ToMonth) || args.FromMonth > args.ToMonth {
				return nil, utils.Refusal{Message: "fromMonth and toMonth must be months, YYYY-MM, in order"}
			}
			if utils.AddMonths(args.FromMonth, maxTotalsMonths-1) < args.ToMonth {
				return nil, utils.Refusal{Message: "at most 36 months at once"}
			}
			return s.Totals(ctx, args.FromMonth, args.ToMonth).Get()
		},
	}}
}

// historyMonths is how many months a Category's page charts.
const historyMonths = 12

// CategoryPage works out category's page for month (info.md).
func (s *TotalsService) CategoryPage(ctx context.Context, month string, category model.Category, isComplete func(string) (bool, error)) mo.Result[model.CategoryPageJSON] {
	accounts, err := s.accounts.accounts.List(ctx).Get()
	if err != nil {
		return mo.Err[model.CategoryPageJSON](err)
	}
	currencies := map[string]string{}
	for _, a := range accounts {
		currencies[a.ID] = a.Currency
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[model.CategoryPageJSON](err)
	}
	key := category.Key
	page := model.CategoryPageJSON{Month: month, Category: key, Name: category.Name,
		Subcategories: []model.SubcategoryTotalJSON{}, History: []model.CategoryMonthJSON{}}
	byMonth := map[string]figures{}
	for n := historyMonths - 1; n >= 0; n-- {
		m := utils.AddMonths(month, -n)
		f, err := s.figures(ctx, m, currencies, essentials, &converter{month: m, rates: s.rates}).Get()
		if err != nil {
			return mo.Err[model.CategoryPageJSON](err)
		}
		byMonth[m] = f
		complete, err := isComplete(m)
		if err != nil {
			return mo.Err[model.CategoryPageJSON](err)
		}
		if complete {
			page.History = append(page.History, model.CategoryMonthJSON{Month: m, Total: f.byCategory[key], OneOff: f.oneOffByCategory[key]})
		}
	}
	this := byMonth[month]
	page.Total, page.OneOff = this.byCategory[key], this.oneOffByCategory[key]
	// The months before, for comparing, as MonthTotals picks them.
	var before []figures
	for n := 1; n <= 3; n++ {
		m := utils.AddMonths(month, -n)
		if !tracked(accounts, m) {
			break
		}
		before = append(before, byMonth[m])
	}
	page.Previous, page.Average3 = compare(before, func(f figures) int64 { return f.byCategory[key] - f.oneOffByCategory[key] })
	subcategories := this.bySubcategory[key]
	// A Category without Subcategories lists none, rather than one without a name.
	if _, none := subcategories[""]; len(subcategories) > 1 || (len(subcategories) == 1 && !none) {
		names, err := s.categories.subcategoryNames(ctx).Get()
		if err != nil {
			return mo.Err[model.CategoryPageJSON](err)
		}
		for sub, total := range subcategories {
			page.Subcategories = append(page.Subcategories, model.SubcategoryTotalJSON{Subcategory: sub, Name: names[sub], Total: total})
		}
		sortSubcategoryTotals(page.Subcategories)
	}
	if page.Transactions, err = s.categoryTransactions(ctx, accounts, essentials, month, key).Get(); err != nil {
		return mo.Err[model.CategoryPageJSON](err)
	}
	return mo.Ok(page)
}

// categoryTransactions are month's Expenses in the Category with key, by Day, in their currency and in yen.
func (s *TotalsService) categoryTransactions(ctx context.Context, accounts []model.Account, essentials marks, month, key string) mo.Result[[]model.ScreenTransactionJSON] {
	byID := map[string]model.Account{}
	for _, a := range accounts {
		byID[a.ID] = a
	}
	subcategories, err := s.categories.subcategoryNames(ctx).Get()
	if err != nil {
		return mo.Err[[]model.ScreenTransactionJSON](err)
	}
	merchants, err := s.statementsSvc.merchants.merchants.List(ctx).Get()
	if err != nil {
		return mo.Err[[]model.ScreenTransactionJSON](err)
	}
	merchantNames := map[string]string{}
	for _, m := range merchants {
		merchantNames[m.ID] = m.Name
	}
	// An empty Category filters nothing, so those in none are picked here.
	found, err := s.statements.Transactions(ctx, model.TransactionFilter{FromMonth: month, ToMonth: month, Kind: model.Expense, Category: key}).Get()
	if err != nil {
		return mo.Err[[]model.ScreenTransactionJSON](err)
	}
	conv := &converter{month: month, rates: s.rates}
	list := []model.ScreenTransactionJSON{}
	for _, t := range found {
		if t.Category != key {
			continue
		}
		account := byID[t.AccountID]
		yen, err := conv.yen(ctx, account.Currency, t.Amount, false).Get()
		if err != nil {
			return mo.Err[[]model.ScreenTransactionJSON](err)
		}
		name := merchantNames[t.MerchantID]
		if name == "" {
			name = t.RawText
		}
		listed := model.ScreenTransactionJSON{
			ID: t.ID, Day: t.Day, Merchant: name, Amount: utils.FromMinor(account.Currency, t.Amount), Currency: account.Currency,
			Yen: yen, OneOff: t.OneOff, Account: account.Name, Subcategory: subcategories[t.SubcategoryID], Unconfirmed: t.Unconfirmed, Note: t.Note,
		}
		if mark, marked := essentials.of(t.Transaction); marked {
			listed.Essential = mo.Some(mark)
		}
		list = append(list, listed)
	}
	return mo.Ok(list)
}
