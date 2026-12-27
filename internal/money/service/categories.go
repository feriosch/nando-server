package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
	"github.com/feriosch/nando-server/internal/money/utils"
)

// CategoriesService handles the fixed Categories and the Subcategories that grow inside them (ADR 0014).
type CategoriesService struct {
	subcategories model.SubcategoriesRepository
	settings      *SettingsService
	movers        []model.MovesSubcategories // what a merge moves
}

func NewCategories(subcategories model.SubcategoriesRepository, settings *SettingsService, movers ...model.MovesSubcategories) *CategoriesService {
	return &CategoriesService{subcategories: subcategories, settings: settings, movers: movers}
}

func toSubcategoryJSON(s model.Subcategory) model.SubcategoryJSON {
	return model.SubcategoryJSON{ID: s.ID, Category: s.Category, Name: s.Name, Essential: s.Essential}
}

// marks are the Subcategories' Essential marks, by ID, and the Categories' defaults, by key.
type marks struct {
	bySubcategory, byCategory map[string]bool
}

// of is whether t counts as Essential, and whether it is marked at all.
func (m marks) of(t model.Transaction) (essential, marked bool) {
	if t.Essential != nil {
		return *t.Essential, true
	}
	if mark, ok := m.bySubcategory[t.SubcategoryID]; ok && t.SubcategoryID != "" {
		return mark, true
	}
	mark, ok := m.byCategory[t.Category]
	return mark, ok
}

func (s *CategoriesService) essentials(ctx context.Context) mo.Result[marks] {
	list, err := s.subcategories.List(ctx).Get()
	if err != nil {
		return mo.Err[marks](err)
	}
	settings, err := s.settings.savedOrDefault(ctx).Get()
	if err != nil {
		return mo.Err[marks](err)
	}
	m := marks{bySubcategory: map[string]bool{}, byCategory: settings.EssentialByCategory}
	for _, sub := range list {
		m.bySubcategory[sub.ID] = sub.Essential
	}
	return mo.Ok(m)
}

// subcategoryNames is every Subcategory's name, by ID.
func (s *CategoriesService) subcategoryNames(ctx context.Context) mo.Result[map[string]string] {
	list, err := s.subcategories.List(ctx).Get()
	if err != nil {
		return mo.Err[map[string]string](err)
	}
	m := map[string]string{}
	for _, sub := range list {
		m[sub.ID] = sub.Name
	}
	return mo.Ok(m)
}

// sortSubcategoryTotals orders totals largest first, then by name.
func sortSubcategoryTotals(totals []model.SubcategoryTotalJSON) {
	sort.Slice(totals, func(i, j int) bool {
		if totals[i].Total != totals[j].Total {
			return totals[i].Total > totals[j].Total
		}
		return totals[i].Name < totals[j].Name
	})
}

// checkPlace says what is wrong with putting a Transaction or Merchant of kind in category and subcategoryID.
func (s *CategoriesService) checkPlace(ctx context.Context, kind model.TransactionKind, category, subcategoryID string) error {
	if category == "" {
		if subcategoryID != "" {
			return errors.New("a subcategory needs its category")
		}
		return nil
	}
	c, ok := model.CategoryOf(category)
	if !ok {
		return fmt.Errorf("category %q isn't one of money_list_categories' keys", category)
	}
	if kind != "" && c.Kind != kind {
		return fmt.Errorf("category %q is for %s, not %s", category, c.Kind, kind)
	}
	if subcategoryID == "" {
		return nil
	}
	sub, err := s.subcategories.Find(ctx, subcategoryID).Get()
	if errors.Is(err, coreutils.ErrNotFound) {
		return fmt.Errorf("there's no such subcategory %q", subcategoryID)
	}
	if err != nil {
		return err
	}
	if sub.Category != category {
		return fmt.Errorf("subcategory %q is in %s, not %s", sub.Name, sub.Category, category)
	}
	return nil
}

func (s *CategoriesService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "money_list_categories",
		Description: "The fixed Categories, in order, each with its key, name, kind (expense or income) and its " +
			"Subcategories, each Essential or Optional.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return s.listCategoriesTool(ctx).Get()
		},
	}, {
		Name: "money_save_subcategory",
		Description: "Saves a Subcategory: without id, a new one in category (name and essential needed); with id, " +
			"rename it or change essential. Names are unique in a Category, in any case. Answers it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` +
			`"category":{"type":"string","description":"A Category's key, for a new one."},"name":{"type":"string"},` +
			`"essential":{"type":"boolean","description":"Essential (a need) or Optional (a want)."}}}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveSubcategoryTool(ctx, arguments).Get()
		},
	}, {
		Name: "money_merge_subcategories",
		Description: "Moves every Transaction, Merchant and Subscription of Subcategory from into Subcategory into " +
			"(and into's Category), then removes from. Ask the Owner first.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"from":{"type":"string"},"into":{"type":"string"}},"required":["from","into"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.mergeTool(ctx, arguments).Get()
		},
	}}
}

func (s *CategoriesService) listCategoriesTool(ctx context.Context) mo.Result[any] {
	subs, err := s.subcategories.List(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	answer := make([]model.CategoryJSON, len(model.Categories))
	for i, c := range model.Categories {
		answer[i] = model.CategoryJSON{Key: c.Key, Name: c.Name, Kind: string(c.Kind), Subcategories: []model.SubcategoryJSON{}}
		for _, sub := range subs {
			if sub.Category == c.Key {
				answer[i].Subcategories = append(answer[i].Subcategories, toSubcategoryJSON(sub))
			}
		}
	}
	return mo.Ok[any](answer)
}

// findSubcategory refuses an unknown Subcategory.
func (s *CategoriesService) findSubcategory(ctx context.Context, id string) mo.Result[model.Subcategory] {
	sub := s.subcategories.Find(ctx, id)
	if errors.Is(sub.Error(), coreutils.ErrNotFound) {
		return mo.Err[model.Subcategory](utils.Refusal{Message: fmt.Sprintf("there's no such Subcategory %q", id)})
	}
	return sub
}

func (s *CategoriesService) saveSubcategoryTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID        *string `json:"id"`
		Category  *string `json:"category"`
		Name      *string `json:"name"`
		Essential *bool   `json:"essential"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](utils.Refusal{Message: "send id, category and name as strings, and essential as true or false"})
	}
	var sub model.Subcategory
	if args.ID != nil {
		found, err := s.findSubcategory(ctx, *args.ID).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		sub = found
		if args.Category != nil && *args.Category != sub.Category {
			return mo.Err[any](utils.Refusal{Message: "a Subcategory can't move to another Category: merge it into one there"})
		}
	} else {
		if args.Category == nil || args.Name == nil || args.Essential == nil {
			return mo.Err[any](utils.Refusal{Message: "a new Subcategory needs category, name and essential"})
		}
		c, ok := model.CategoryOf(*args.Category)
		if !ok {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("category %q isn't one of money_list_categories' keys", *args.Category)})
		}
		sub.Category = c.Key
	}
	if args.Name != nil {
		name := strings.TrimSpace(*args.Name)
		if name == "" {
			return mo.Err[any](utils.Refusal{Message: "name can't be empty"})
		}
		same, err := s.subcategories.Named(ctx, sub.Category, name).Get()
		if err == nil && same.ID != sub.ID {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("%s already has %q (%s)", sub.Category, same.Name, same.ID)})
		}
		if err != nil && !errors.Is(err, coreutils.ErrNotFound) {
			return mo.Err[any](err)
		}
		sub.Name = name
	}
	if args.Essential != nil {
		sub.Essential = *args.Essential
	}
	if sub.ID == "" {
		id, err := s.subcategories.Insert(ctx, sub).Get()
		if err != nil {
			return mo.Err[any](err)
		}
		sub.ID = id
	} else if err := s.subcategories.Replace(ctx, sub).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](toSubcategoryJSON(sub))
}

func (s *CategoriesService) mergeTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		From string `json:"from"`
		Into string `json:"into"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if args.From == args.Into {
		return mo.Err[any](utils.Refusal{Message: "from and into are the same Subcategory"})
	}
	from, err := s.findSubcategory(ctx, args.From).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	into, err := s.findSubcategory(ctx, args.Into).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	fromCategory, _ := model.CategoryOf(from.Category)
	intoCategory, _ := model.CategoryOf(into.Category)
	if fromCategory.Kind != intoCategory.Kind {
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("%s is for %s and %s for %s: a merge keeps each Transaction's kind",
			from.Name, fromCategory.Kind, into.Name, intoCategory.Kind)})
	}
	for _, m := range s.movers {
		if err := m.MoveSubcategory(ctx, from.ID, into.ID, into.Category).Error(); err != nil {
			return mo.Err[any](err)
		}
	}
	if err := s.subcategories.Delete(ctx, from.ID).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](map[string]any{"merged": from.Name, "into": toSubcategoryJSON(into)})
}
