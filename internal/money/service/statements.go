package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
	"github.com/feriosch/nando-server/internal/money/utils"
)

// StatementsService handles the Statements and their Transactions. Money has no Editable Window (ADR 0014).
type StatementsService struct {
	statements model.StatementsRepository
	accounts   *AccountsService
	categories *CategoriesService
	merchants  *MerchantsService
	files      model.FileStore // nil keeps no files
	core       coremodel.CoreService
}

func NewStatements(statements model.StatementsRepository, accounts *AccountsService, categories *CategoriesService, merchants *MerchantsService, files model.FileStore, core coremodel.CoreService) *StatementsService {
	return &StatementsService{statements: statements, accounts: accounts, categories: categories, merchants: merchants, files: files, core: core}
}

const assistant = "money"

// keepFiles keeps statement's files from Telegram in the FileStore (info.md).
func (s *StatementsService) keepFiles(ctx context.Context, statement *model.Statement) (missing []string, note string, err error) {
	statement.Files = []string{}
	if len(statement.FileIDs) == 0 {
		return nil, "", nil
	}
	if s.files == nil {
		return nil, "files not kept: Nando has no Statements bucket here", nil
	}
	// A new folder for each save, as Nando may never overwrite a file.
	folder := fmt.Sprintf("%s/%s_%s/%s", statement.AccountID, statement.From, statement.To, bson.NewObjectID().Hex())
	for i, id := range statement.FileIDs {
		data, err := s.core.MessengerFile(ctx, assistant, id)
		if errors.Is(err, coremodel.ErrFileGone) {
			missing = append(missing, id)
			continue
		}
		if err != nil {
			return nil, "", fmt.Errorf("couldn't get file %s from Telegram, so nothing was saved: %w", id, err)
		}
		name := fmt.Sprintf("%s/%d", folder, i+1)
		if err := s.files.Put(ctx, name, data, http.DetectContentType(data)).Error(); err != nil {
			return nil, "", fmt.Errorf("couldn't keep file %s in the Statements bucket, so nothing was saved: %w", id, err)
		}
		statement.Files = append(statement.Files, name)
	}
	return missing, "", nil
}

func toTransactionJSON(currency string, t model.Transaction, essentials marks) model.TransactionJSON {
	j := model.TransactionJSON{
		ID: t.ID, Kind: string(t.Kind), Day: t.Day, Amount: utils.FromMinor(currency, t.Amount), Direction: t.Direction,
		RawText: t.RawText, Note: t.Note, OtherAccount: t.OtherAccountID, Category: t.Category, Subcategory: t.SubcategoryID,
		Merchant: t.MerchantID, EssentialOverride: t.Essential, Unconfirmed: t.Unconfirmed, OneOff: t.OneOff,
	}
	if mark, marked := essentials.of(t); marked {
		j.Essential = mo.Some(mark)
	}
	return j
}

// fromMinorOption is amount, in currency's minor unit, as the Tools answer it.
func fromMinorOption(currency string, amount mo.Option[int64]) mo.Option[float64] {
	if minor, ok := amount.Get(); ok {
		return mo.Some(utils.FromMinor(currency, minor))
	}
	return mo.None[float64]()
}

func toStatementJSON(currency string, s model.Statement, essentials marks) model.StatementJSON {
	j := model.StatementJSON{
		ID: s.ID, Account: s.AccountID, From: s.From, To: s.To, Source: string(s.Source), FileIDs: s.FileIDs,
		Total: fromMinorOption(currency, s.Total), ClosingBalance: fromMinorOption(currency, s.ClosingBalance),
	}
	if j.FileIDs == nil {
		j.FileIDs = []string{}
	}
	j.Files = s.Files
	if j.Files == nil {
		j.Files = []string{}
	}
	for _, t := range counted(s.Transactions) {
		j.Transactions = append(j.Transactions, toTransactionJSON(currency, t, essentials))
	}
	return j
}

const statementSchema = `{"type":"object","properties":{` +
	`"account":{"type":"string","description":"The Account's id."},` +
	`"from":{"type":"string","description":"The first Day of the period, YYYY-MM-DD."},` +
	`"to":{"type":"string","description":"The last Day of the period, YYYY-MM-DD."},` +
	`"source":{"type":"string","enum":["csv","pdf","screenshots"]},` +
	`"fileIds":{"type":"array","items":{"type":"string"},"description":"The ids of the files it was read from, from messenger_claim_talk."},` +
	`"total":{"type":"number","description":"The total it states, such as a card's billed amount."},` +
	`"closingBalance":{"type":"number","description":"The balance it states at its last Day."},` +
	`"transactions":{"type":"array","items":{"type":"object","properties":{` +
	`"kind":{"type":"string","enum":["expense","income","transfer"]},` +
	`"day":{"type":"string","description":"The purchase date, YYYY-MM-DD: on or before the period's last Day."},` +
	`"amount":{"type":"number","description":"In the Account's currency: whole yen, or pesos to centavos. Positive; negative only for a refund, an expense coming back."},` +
	`"direction":{"type":"string","enum":["in","out"],"description":"For a transfer only: whether the money came into this Account or went out of it."},` +
	`"rawText":{"type":"string","description":"The Statement's text for it, exactly as written."},` +
	`"note":{"type":"string","description":"What was bought, if known."},` +
	`"otherAccount":{"type":"string","description":"For a transfer, the Owner's other Account's id, when known."},` +
	`"category":{"type":"string","description":"For an expense or income, its Category's key, of its kind."},` +
	`"subcategory":{"type":"string","description":"Its Subcategory's id, in that Category."},` +
	`"merchant":{"type":"string","description":"Its Merchant's id."},` +
	`"essential":{"type":"boolean","description":"Only when this one is Essential or Optional apart from its Subcategory."},` +
	`"unconfirmed":{"type":"boolean","description":"True while what it is is your best guess, awaiting the Owner."},` +
	`"oneOff":{"type":"boolean","description":"For an expense only: true for a One-off the Owner named, such as a laptop or a lease renewal fee, and a Refund tied to one. It counts in its month, but not in the comparisons with the months before and after."}},` +
	`"required":["kind","day","amount","rawText"]}}},` +
	`"required":["account","from","to","source"]}`

func (s *StatementsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "money_save_statement",
		Description: "Saves a Statement of one Account and period, with all its Transactions, at once or not at all. " +
			"The same Account and period sent again replaces the earlier Statement and all its Transactions; a period " +
			"that overlaps another of the Account's is refused, naming it, so ask the Owner which to keep. A Transaction " +
			"dated before the period (one that posted late) joins its own month, and is left out if another Statement " +
			"of the Account already has it (same day, amount and raw text). Answers the Statement, with how many were late and skipped.",
		InputSchema: json.RawMessage(statementSchema),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveStatementTool(ctx, arguments).Get()
		},
	}, {
		Name: "money_get_statement_file",
		Description: "Reads back file n (1 for the first) of the Statement with id, as kept in the Statements bucket, " +
			"so an old Statement can be read again without Telegram: like messenger_get_file, a PDF's pages (pages " +
			"optional), a CSV's lines (lines optional), or a screenshot as an image.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"statement":{"type":"string"},"n":{"type":"integer"},` +
			`"pages":{"type":"string"},"lines":{"type":"string"}},"required":["statement","n"]}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getStatementFileTool(ctx, arguments).Get()
		},
	}, {
		Name:        "money_get_statement",
		Description: "The Statement with id, with its Transactions.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			var args struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(arguments, &args); err != nil {
				return nil, err
			}
			statement, account, err := s.find(ctx, args.ID)
			if err != nil {
				return nil, err
			}
			essentials, err := s.categories.essentials(ctx).Get()
			if err != nil {
				return nil, err
			}
			return toStatementJSON(account.Currency, statement, essentials), nil
		},
	}, {
		Name: "money_list_statements",
		Description: "An Account's Statements, by period, without their Transactions: those that reach into the months " +
			"from fromMonth to toMonth (YYYY-MM), or all.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"account":{"type":"string"},` +
			`"fromMonth":{"type":"string"},"toMonth":{"type":"string"}},"required":["account"]}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listStatementsTool(ctx, arguments).Get()
		},
	}, {
		Name: "money_delete_statement",
		Description: "Deletes the Statement with id and all its Transactions. Ask the Owner first, and act on their yes " +
			"in a later message.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			var args struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(arguments, &args); err != nil {
				return nil, err
			}
			statement, _, err := s.find(ctx, args.ID)
			if err != nil {
				return nil, err
			}
			if err := s.statements.Delete(ctx, args.ID).Error(); err != nil {
				return nil, err
			}
			if err := s.countDuplicatesOf(ctx, statement.AccountID, statement.ID, counted(statement.Transactions)); err != nil {
				return nil, err
			}
			return map[string]bool{"deleted": true}, nil
		},
	}, {
		Name: "money_list_transactions",
		Description: "Transactions, by Day, with their Statement and Account: of one account, in the months from " +
			"fromMonth to toMonth (YYYY-MM), of one kind, category, subcategory or merchant, unconfirmed or not, One-off or not, or " +
			"whose raw text or note contains text, in any case. At most limit (200 if not given, at most 1000).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"account":{"type":"string"},` +
			`"fromMonth":{"type":"string"},"toMonth":{"type":"string"},` +
			`"kind":{"type":"string","enum":["expense","income","transfer"]},"text":{"type":"string"},` +
			`"category":{"type":"string"},"subcategory":{"type":"string"},"merchant":{"type":"string"},` +
			`"unconfirmed":{"type":"boolean"},"oneOff":{"type":"boolean"},"limit":{"type":"integer"}}}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listTransactionsTool(ctx, arguments).Get()
		},
	}, {
		Name: "money_update_transaction",
		Description: "Changes the fields given of the Transaction with id: its note; for a transfer, the " +
			"otherAccount (empty for none); for an expense or income, its category (which clears its subcategory " +
			"unless one is given too), subcategory, merchant, essential (null to follow its Subcategory again) and " +
			"unconfirmed; and for an expense, oneOff, a One-off the Owner named (it counts in its month but not in the " +
			"comparisons with the months around it). With teachMerchant, its Merchant also learns its raw text and to usually take its category " +
			"and subcategory: do it for a correction that should stick, not for an exception. Answers it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"note":{"type":"string"},` +
			`"otherAccount":{"type":"string"},"category":{"type":"string"},"subcategory":{"type":"string"},` +
			`"merchant":{"type":"string"},"essential":{"type":["boolean","null"]},"unconfirmed":{"type":"boolean"},` +
			`"oneOff":{"type":"boolean"},"teachMerchant":{"type":"boolean"}},"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.updateTransactionTool(ctx, arguments).Get()
		},
	}, {
		Name: "money_get_month",
		Description: "Whether month (YYYY-MM) is Complete: every Account tracked in it that holds the month has " +
			"Statements reaching its last Day (a savings or investment Account, a balance on or after it). Answers " +
			"missing, the Accounts it still waits for, and late, those that don't hold the month and haven't reached it yet.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"month":{"type":"string"}},"required":["month"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getMonthTool(ctx, arguments).Get()
		},
	}}
}

func (s *StatementsService) getStatementFileTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Statement string `json:"statement"`
		N         int    `json:"n"`
		Pages     string `json:"pages"`
		Lines     string `json:"lines"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	statement, _, err := s.find(ctx, args.Statement)
	if err != nil {
		return mo.Err[any](err)
	}
	if args.N < 1 || args.N > len(statement.Files) {
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("the Statement has %d files kept: n must be 1 to %d", len(statement.Files), len(statement.Files))})
	}
	if s.files == nil {
		return mo.Err[any](utils.Refusal{Message: "Nando has no Statements bucket here to read files from"})
	}
	data, err := s.files.Get(ctx, statement.Files[args.N-1]).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	return mo.TupleToResult(s.core.ReadFile(ctx, data, args.Pages, args.Lines))
}

// find refuses an unknown Statement.
func (s *StatementsService) find(ctx context.Context, id string) (model.Statement, model.Account, error) {
	statement, err := s.statements.Find(ctx, id).Get()
	if errors.Is(err, coreutils.ErrNotFound) {
		return statement, model.Account{}, utils.Refusal{Message: fmt.Sprintf("there's no such Statement %q", id)}
	}
	if err != nil {
		return statement, model.Account{}, err
	}
	account, err := s.accounts.find(ctx, statement.AccountID).Get()
	return statement, account, err
}

// saveStatementTool saves a Statement, replacing the Account's one for the same period (info.md).
func (s *StatementsService) saveStatementTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args model.StatementArgsJSON
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](utils.Refusal{Message: "send account, from, to and source as strings, amounts as numbers, and transactions as a list"})
	}
	account, err := s.accounts.find(ctx, args.Account).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	statement, err := s.checkStatement(ctx, account, args).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	// Only the Statement for the same period, which this replaces, may overlap.
	overlapping, err := s.statements.ForAccount(ctx, account.ID, statement.From, statement.To).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	replaced := ""
	for _, other := range overlapping {
		if other.From == statement.From && other.To == statement.To {
			replaced = other.ID
			continue
		}
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("the period overlaps the Account's Statement %s (%s to %s): "+
			"ask the Owner which to keep, and delete the other first", other.ID, other.From, other.To)})
	}
	answer := model.StatementJSON{}
	for i, t := range statement.Transactions {
		if t.Day >= statement.From {
			continue
		}
		has, err := s.statements.HasTransaction(ctx, account.ID, replaced, t.Day, t.Amount, t.RawText).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		if has {
			statement.Transactions[i].Duplicate = true
			answer.Skipped++
		} else {
			answer.Late++
		}
	}
	missing, note, err := s.keepFiles(ctx, &statement)
	if err != nil {
		return mo.Err[any](err)
	}
	var old model.Statement
	if replaced != "" {
		if old, err = s.statements.Find(ctx, replaced).Get(); err != nil {
			return mo.Err[any](err)
		}
	}
	saved, err := s.statements.Save(ctx, statement).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	if err := s.countDuplicatesOf(ctx, account.ID, saved.ID, gone(old.Transactions, saved.Transactions)); err != nil {
		return mo.Err[any](err)
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	late, skipped := answer.Late, answer.Skipped
	answer = toStatementJSON(account.Currency, saved, essentials)
	answer.Late, answer.Skipped, answer.MissingFiles, answer.FilesNote = late, skipped, missing, note
	return mo.Ok[any](answer)
}

// counted is the Transactions of lines that count: not Duplicates.
func counted(lines []model.Transaction) []model.Transaction {
	var list []model.Transaction
	for _, t := range lines {
		if !t.Duplicate {
			list = append(list, t)
		}
	}
	return list
}

// gone is the counted Transactions of before that after no longer counts, copy for copy.
func gone(before, after []model.Transaction) []model.Transaction {
	left := map[string]int{}
	for _, t := range counted(after) {
		left[t.Key()]++
	}
	var list []model.Transaction
	for _, t := range counted(before) {
		if left[t.Key()] > 0 {
			left[t.Key()]--
			continue
		}
		list = append(list, t)
	}
	return list
}

// countDuplicatesOf makes a Duplicate copy count for each of lines, so no Transaction is lost (info.md).
func (s *StatementsService) countDuplicatesOf(ctx context.Context, accountID, statementID string, lines []model.Transaction) error {
	if len(lines) == 0 {
		return nil
	}
	duplicates, err := s.statements.Duplicates(ctx, accountID, statementID).Get()
	if err != nil || len(duplicates) == 0 {
		return err
	}
	byKey := map[string][]string{}
	for _, d := range duplicates {
		byKey[d.Key()] = append(byKey[d.Key()], d.ID)
	}
	for _, t := range lines {
		ids := byKey[t.Key()]
		if len(ids) == 0 {
			continue
		}
		byKey[t.Key()] = ids[1:]
		if err := s.statements.Count(ctx, ids[0]).Error(); err != nil {
			return err
		}
	}
	return nil
}

// checkStatement refuses saying what is wrong with the Statement args describe.
func (s *StatementsService) checkStatement(ctx context.Context, account model.Account, args model.StatementArgsJSON) mo.Result[model.Statement] {
	if !utils.IsDay(args.From) || !utils.IsDay(args.To) {
		return mo.Err[model.Statement](utils.Refusal{Message: "from and to must be Days, YYYY-MM-DD"})
	}
	if args.From > args.To {
		return mo.Err[model.Statement](utils.Refusal{Message: "from must be on or before to"})
	}
	if !slices.Contains(model.Sources, model.Source(args.Source)) {
		return mo.Err[model.Statement](utils.Refusal{Message: fmt.Sprintf("source %q isn't csv, pdf or screenshots", args.Source)})
	}
	statement := model.Statement{
		AccountID: account.ID, From: args.From, To: args.To, Source: model.Source(args.Source),
		FileIDs: args.FileIDs, Transactions: []model.Transaction{},
	}
	if statement.FileIDs == nil {
		statement.FileIDs = []string{}
	}
	for name, amount := range map[string]mo.Option[float64]{"total": args.Total, "closingBalance": args.ClosingBalance} {
		value, ok := amount.Get()
		if !ok {
			continue
		}
		minor, err := utils.ToMinor(account.Currency, value).Get()
		if err != nil {
			return mo.Err[model.Statement](utils.Refusal{Message: name + ": " + err.Error()})
		}
		if name == "total" {
			statement.Total = mo.Some(minor)
		} else {
			statement.ClosingBalance = mo.Some(minor)
		}
	}
	for i, line := range args.Transactions {
		t, err := s.checkLine(ctx, account, statement, line)
		if err != nil {
			return mo.Err[model.Statement](utils.Refusal{Message: fmt.Sprintf("transactions[%d]: %s", i, err)})
		}
		statement.Transactions = append(statement.Transactions, t)
	}
	return mo.Ok(statement)
}

// checkLine says what is wrong with the Transaction line describes.
func (s *StatementsService) checkLine(ctx context.Context, account model.Account, statement model.Statement, line model.LineJSON) (model.Transaction, error) {
	t := model.Transaction{
		Kind: model.TransactionKind(line.Kind), Day: line.Day, RawText: strings.TrimSpace(line.RawText),
		Note: strings.TrimSpace(line.Note),
	}
	if !slices.Contains(model.TransactionKinds, t.Kind) {
		return t, fmt.Errorf("kind %q isn't expense, income or transfer", line.Kind)
	}
	if !utils.IsDay(line.Day) {
		return t, fmt.Errorf("day %q isn't a Day, YYYY-MM-DD", line.Day)
	}
	if line.Day > statement.To {
		return t, fmt.Errorf("day %s is after the period, which ends %s", line.Day, statement.To)
	}
	if t.RawText == "" {
		return t, errors.New("rawText is empty: give the Statement's text for it")
	}
	var err error
	if t.Amount, err = utils.ToMinor(account.Currency, line.Amount).Get(); err != nil {
		return t, err
	}
	if t.Amount == 0 || (t.Amount < 0 && t.Kind != model.Expense) {
		return t, errors.New("amount must be above 0, or below 0 only for a refund, an expense coming back")
	}
	if t.Kind != model.Transfer {
		if line.Direction != "" || line.OtherAccount != "" {
			return t, errors.New("direction and otherAccount are for a transfer only")
		}
		if err := s.categories.checkPlace(ctx, t.Kind, line.Category, line.Subcategory); err != nil {
			return t, err
		}
		if line.Merchant != "" {
			if _, err := s.merchants.find(ctx, line.Merchant).Get(); err != nil {
				return t, err
			}
		}
		t.Category, t.SubcategoryID, t.MerchantID = line.Category, line.Subcategory, line.Merchant
		if line.OneOff && t.Kind != model.Expense {
			return t, errors.New("oneOff is for an expense only: income is never a One-off")
		}
		t.Essential, t.Unconfirmed, t.OneOff = line.Essential.ToPointer(), line.Unconfirmed, line.OneOff
		return t, nil
	}
	if line.OneOff {
		return t, errors.New("oneOff is for an expense only: a transfer is neither spending nor income")
	}
	if line.Category != "" || line.Subcategory != "" || line.Merchant != "" || line.Essential.IsPresent() {
		return t, errors.New("a transfer has no category, subcategory, merchant or essential: it is neither spending nor income")
	}
	t.Unconfirmed = line.Unconfirmed
	if line.Direction != "in" && line.Direction != "out" {
		return t, errors.New("a transfer needs direction, in or out of this Account")
	}
	t.Direction = line.Direction
	if line.OtherAccount != "" {
		if err := s.checkOtherAccount(ctx, account.ID, line.OtherAccount); err != nil {
			return t, err
		}
		t.OtherAccountID = line.OtherAccount
	}
	return t, nil
}

func (s *StatementsService) checkOtherAccount(ctx context.Context, accountID, other string) error {
	if other == accountID {
		return errors.New("otherAccount is this Account: a transfer moves money to or from another")
	}
	_, err := s.accounts.find(ctx, other).Get()
	return err
}

func (s *StatementsService) listStatementsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Account   string `json:"account"`
		FromMonth string `json:"fromMonth"`
		ToMonth   string `json:"toMonth"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	account, err := s.accounts.find(ctx, args.Account).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	fromDay, toDay, err := monthDays(args.FromMonth, args.ToMonth)
	if err != nil {
		return mo.Err[any](err)
	}
	list, err := s.statements.ForAccount(ctx, account.ID, fromDay, toDay).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	answer := make([]model.StatementJSON, len(list))
	for i, statement := range list {
		answer[i] = toStatementJSON(account.Currency, statement, marks{})
	}
	return mo.Ok[any](answer)
}

// monthDays is the first Day of fromMonth and the last of toMonth, each empty when its month is.
func monthDays(fromMonth, toMonth string) (fromDay, toDay string, err error) {
	for name, month := range map[string]string{"fromMonth": fromMonth, "toMonth": toMonth} {
		if month != "" && !utils.IsMonth(month) {
			return "", "", utils.Refusal{Message: name + " must be a month, YYYY-MM"}
		}
	}
	if fromMonth != "" {
		fromDay = fromMonth + "-01"
	}
	if toMonth != "" {
		toDay = utils.LastDay(toMonth)
	}
	return fromDay, toDay, nil
}

const (
	defaultTransactionsLimit = 200
	maxTransactionsLimit     = 1000
)

func (s *StatementsService) listTransactionsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Account     string          `json:"account"`
		FromMonth   string          `json:"fromMonth"`
		ToMonth     string          `json:"toMonth"`
		Kind        string          `json:"kind"`
		Text        string          `json:"text"`
		Category    string          `json:"category"`
		Subcategory string          `json:"subcategory"`
		Merchant    string          `json:"merchant"`
		Unconfirmed mo.Option[bool] `json:"unconfirmed"`
		OneOff      mo.Option[bool] `json:"oneOff"`
		Limit       int             `json:"limit"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if _, _, err := monthDays(args.FromMonth, args.ToMonth); err != nil {
		return mo.Err[any](err)
	}
	if args.Kind != "" && !slices.Contains(model.TransactionKinds, model.TransactionKind(args.Kind)) {
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("kind %q isn't expense, income or transfer", args.Kind)})
	}
	if args.Limit <= 0 {
		args.Limit = defaultTransactionsLimit
	}
	found, err := s.statements.Transactions(ctx, model.TransactionFilter{
		AccountID: args.Account, FromMonth: args.FromMonth, ToMonth: args.ToMonth, Kind: model.TransactionKind(args.Kind),
		Text: strings.TrimSpace(args.Text), Category: args.Category, SubcategoryID: args.Subcategory, MerchantID: args.Merchant,
		Unconfirmed: args.Unconfirmed, OneOff: args.OneOff, Limit: min(args.Limit, maxTransactionsLimit),
	}).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	currencies, err := s.currencies(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	answer := make([]model.TransactionJSON, len(found))
	for i, f := range found {
		answer[i] = toTransactionJSON(currencies[f.AccountID], f.Transaction, essentials)
		answer[i].Statement, answer[i].Account = f.StatementID, f.AccountID
	}
	return mo.Ok[any](answer)
}

// currencies is every Account's currency, by ID.
func (s *StatementsService) currencies(ctx context.Context) mo.Result[map[string]string] {
	accounts, err := s.accounts.accounts.List(ctx).Get()
	if err != nil {
		return mo.Err[map[string]string](err)
	}
	m := map[string]string{}
	for _, a := range accounts {
		m[a.ID] = a.Currency
	}
	return mo.Ok(m)
}

func (s *StatementsService) updateTransactionTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID            string          `json:"id"`
		Note          *string         `json:"note"`
		OtherAccount  *string         `json:"otherAccount"`
		Category      *string         `json:"category"`
		Subcategory   *string         `json:"subcategory"`
		Merchant      *string         `json:"merchant"`
		Essential     json.RawMessage `json:"essential"`
		Unconfirmed   *bool           `json:"unconfirmed"`
		OneOff        *bool           `json:"oneOff"`
		TeachMerchant bool            `json:"teachMerchant"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](utils.Refusal{Message: "send essential as true, false or null, unconfirmed, oneOff and teachMerchant as true or false, and the rest as strings"})
	}
	found, err := s.statements.FindTransaction(ctx, args.ID).Get()
	if errors.Is(err, coreutils.ErrNotFound) {
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("there's no such Transaction %q", args.ID)})
	}
	if err != nil {
		return mo.Err[any](err)
	}
	t := found.Transaction
	if args.Note != nil {
		t.Note = strings.TrimSpace(*args.Note)
	}
	if args.OtherAccount != nil {
		if t.Kind != model.Transfer {
			return mo.Err[any](utils.Refusal{Message: "otherAccount is for a transfer only"})
		}
		if *args.OtherAccount != "" {
			if err := s.checkOtherAccount(ctx, found.AccountID, *args.OtherAccount); err != nil {
				return mo.Err[any](utils.Refusal{Message: err.Error()})
			}
		}
		t.OtherAccountID = *args.OtherAccount
	}
	if err := s.changeWhatItIs(ctx, &t, args.Category, args.Subcategory, args.Merchant, args.Essential); err != nil {
		return mo.Err[any](utils.Refusal{Message: err.Error()})
	}
	if args.Unconfirmed != nil {
		t.Unconfirmed = *args.Unconfirmed
	}
	if args.OneOff != nil {
		if *args.OneOff && t.Kind != model.Expense {
			return mo.Err[any](utils.Refusal{Message: "oneOff is for an expense only"})
		}
		t.OneOff = *args.OneOff
	}
	if args.TeachMerchant {
		if t.MerchantID == "" {
			return mo.Err[any](utils.Refusal{Message: "teachMerchant needs the Transaction's merchant"})
		}
		if err := s.merchants.teach(ctx, t.MerchantID, t.RawText, t.Category, t.SubcategoryID).Error(); err != nil {
			return mo.Err[any](err)
		}
	}
	if err := s.statements.UpdateTransaction(ctx, t).Error(); err != nil {
		return mo.Err[any](err)
	}
	account, err := s.accounts.find(ctx, found.AccountID).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	essentials, err := s.categories.essentials(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	answer := toTransactionJSON(account.Currency, t, essentials)
	answer.Statement, answer.Account = found.StatementID, found.AccountID
	return mo.Ok[any](answer)
}

// changeWhatItIs sets the place and Essential override given on t; a null essential clears it.
func (s *StatementsService) changeWhatItIs(ctx context.Context, t *model.Transaction, category, subcategory, merchant *string, essential json.RawMessage) error {
	if category == nil && subcategory == nil && merchant == nil && essential == nil {
		return nil
	}
	if t.Kind == model.Transfer {
		return errors.New("a transfer has no category, subcategory, merchant or essential: it is neither spending nor income")
	}
	if category != nil {
		t.Category, t.SubcategoryID = *category, ""
	}
	if subcategory != nil {
		t.SubcategoryID = *subcategory
	}
	if err := s.categories.checkPlace(ctx, t.Kind, t.Category, t.SubcategoryID); err != nil {
		return err
	}
	if merchant != nil {
		if *merchant != "" {
			if _, err := s.merchants.find(ctx, *merchant).Get(); err != nil {
				return err
			}
		}
		t.MerchantID = *merchant
	}
	if essential != nil {
		if string(essential) == "null" {
			t.Essential = nil
		} else {
			var mark bool
			if err := json.Unmarshal(essential, &mark); err != nil {
				return errors.New("essential must be true, false or null")
			}
			t.Essential = &mark
		}
	}
	return nil
}

func (s *StatementsService) getMonthTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Month string `json:"month"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if !utils.IsMonth(args.Month) {
		return mo.Err[any](utils.Refusal{Message: "month must be YYYY-MM"})
	}
	return mo.TupleToResult[any](s.Month(ctx, args.Month).Get())
}

// Month answers whether month is Complete (ADR 0014).
func (s *StatementsService) Month(ctx context.Context, month string) mo.Result[model.MonthJSON] {
	accounts, err := s.accounts.accounts.List(ctx).Get()
	if err != nil {
		return mo.Err[model.MonthJSON](err)
	}
	answer := model.MonthJSON{Month: month, Missing: []model.AccountRefJSON{}, Late: []model.AccountRefJSON{}}
	lastDay := utils.LastDay(month)
	for _, a := range accounts {
		if !a.TracksIn(month) {
			continue
		}
		reached, err := s.reaches(ctx, a, lastDay).Get()
		if err != nil {
			return mo.Err[model.MonthJSON](err)
		}
		if reached {
			continue
		}
		ref := model.AccountRefJSON{ID: a.ID, Name: a.Name}
		if a.HoldsMonth {
			answer.Missing = append(answer.Missing, ref)
		} else {
			answer.Late = append(answer.Late, ref)
		}
	}
	answer.Complete = len(answer.Missing) == 0
	return mo.Ok(answer)
}

// reaches is whether account's Statements reach day (info.md).
func (s *StatementsService) reaches(ctx context.Context, account model.Account, day string) mo.Result[bool] {
	after, err := s.statements.ForAccount(ctx, account.ID, day, "").Get()
	if err != nil {
		return mo.Err[bool](err)
	}
	balanceOnly := account.Kind == model.KindSavings || account.Kind == model.KindInvestment
	for _, statement := range after {
		if statement.From <= day || (balanceOnly && statement.ClosingBalance.IsPresent()) {
			return mo.Ok(true)
		}
	}
	return mo.Ok(false)
}
