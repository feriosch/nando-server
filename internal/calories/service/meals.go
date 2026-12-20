package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	"github.com/feriosch/nando-server/internal/calories/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

type MealsService struct {
	meals   model.MealsRepository
	entries model.EntriesRepository // counted to order the quick list
	core    coremodel.CoreService
	now     func() time.Time
}

func NewMeals(meals model.MealsRepository, entries model.EntriesRepository, core coremodel.CoreService, now func() time.Time) *MealsService {
	return &MealsService{meals: meals, entries: entries, core: core, now: now}
}

func (s *MealsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calories/meals", s.listMeals)
	mux.HandleFunc("GET /api/calories/meals/quick", s.quickList)
}

// quickList answers the Meals in use in the quick list's order, for the web app's one-tap log.
func (s *MealsService) quickList(w http.ResponseWriter, r *http.Request) {
	meals := s.quick(r.Context())
	if meals.IsError() {
		coreutils.ServerError(w, meals.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, toMealJSONs(meals.MustGet()))
}

func toMealJSON(m model.Meal) model.MealJSON {
	tags := m.Tags
	if tags == nil {
		tags = []string{}
	}
	return model.MealJSON{
		ID:       m.ID,
		Name:     m.Name,
		Kcal:     m.Kcal,
		Store:    mo.EmptyableToOption(m.Store).ToPointer(),
		Emoji:    mo.EmptyableToOption(m.Emoji).ToPointer(),
		ImageURL: mo.EmptyableToOption(m.ImageURL).ToPointer(),
		Tags:     tags,
		Pinned:   m.Pinned,
		Archived: m.ArchivedAt.IsPresent(),
	}
}

func (s *MealsService) listMeals(w http.ResponseWriter, r *http.Request) {
	meals := s.meals.List(r.Context(), r.URL.Query().Get("archived") == "true")
	if meals.IsError() {
		coreutils.ServerError(w, meals.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, toMealJSONs(meals.MustGet()))
}

func toMealJSONs(meals []model.Meal) []model.MealJSON {
	list := make([]model.MealJSON, len(meals))
	for i, m := range meals {
		list[i] = toMealJSON(m)
	}
	return list
}

func fromMealBody(j model.MealBody) mo.Result[model.Meal] {
	name := utils.CheckName("name", j.Name)
	if name.IsError() {
		return mo.Err[model.Meal](name.Error())
	}
	kcal := utils.CheckKcal("kcal", j.Kcal)
	if kcal.IsError() {
		return mo.Err[model.Meal](kcal.Error())
	}
	store := utils.CheckOptional("store", j.Store, utils.MaxNameLength)
	if store.IsError() {
		return mo.Err[model.Meal](store.Error())
	}
	emoji := utils.CheckOptional("emoji", j.Emoji, utils.MaxEmojiLength)
	if emoji.IsError() {
		return mo.Err[model.Meal](emoji.Error())
	}
	imageURL := j.ImageURL.OrEmpty()
	if u, err := url.Parse(imageURL); imageURL != "" && (err != nil || u.Scheme != "https" || u.Host == "") {
		return mo.Errf[model.Meal]("imageUrl must be an https: URL, or null")
	}
	tags := utils.CheckTags(j.Tags)
	if tags.IsError() {
		return mo.Err[model.Meal](tags.Error())
	}
	return mo.Ok(model.Meal{
		Name:     name.MustGet(),
		Kcal:     kcal.MustGet(),
		Store:    store.MustGet(),
		Emoji:    emoji.MustGet(),
		ImageURL: imageURL,
		Tags:     tags.MustGet(),
		Pinned:   j.Pinned,
	})
}

// quickListDays is how many Days, today included, the quick list counts Entries over.
const quickListDays = 30

// quick returns the Meals in use in the quick list's order.
func (s *MealsService) quick(ctx context.Context) mo.Result[[]model.Meal] {
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[[]model.Meal](err)
	}
	mealsRes := s.meals.List(ctx, false)
	if mealsRes.IsError() {
		return mealsRes
	}
	meals := mealsRes.MustGet()
	countsRes := s.entries.CountByMeal(ctx, today.AddDays(1-quickListDays), today)
	if countsRes.IsError() {
		return mo.Err[[]model.Meal](countsRes.Error())
	}
	counts := countsRes.MustGet()
	// meals are by name, which a stable sort keeps among equals.
	slices.SortStableFunc(meals, func(a, b model.Meal) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return counts[b.ID] - counts[a.ID]
	})
	return mo.Ok(meals)
}

func (s *MealsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "calories_list_meals",
		Description: "The Owner's Meals: what they eat repeatedly, saved with its kcal per serving, store and Meal Tags, " +
			"to log in one go. Those in use come as the Nando app's quick list has them: pinned first, then the most logged " +
			"in the last 30 Days. With archived, the archived ones instead, which can't be logged until restored.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"archived":{"type":"boolean","description":"List the archived Meals instead of those in use."}}}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listMealsTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_save_meal",
		Description: "Saves something the Owner eats repeatedly as a new Meal, with its kcal per serving, " +
			"and optionally the store it comes from, one emoji and free-form Meal Tags such as \"snack\". " +
			"With id, changes that Meal instead: only the fields sent change, and tags replaces all its Meal Tags. " +
			"Entries already logged from it keep their name and kcal. Answers the Meal.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string","description":"The Meal to change; leave out to save a new one."},` +
			`"name":{"type":"string","description":"1 to 100 characters."},` +
			`"kcal":{"type":"integer","description":"Per serving, 0 to 10,000."},` +
			`"store":{"type":"string"},` +
			`"emoji":{"type":"string"},` +
			`"tags":{"type":"array","items":{"type":"string"},"description":"Meal Tags, each 1 to 30 characters."},` +
			`"pinned":{"type":"boolean","description":"Pinned Meals lead the quick list."}},` +
			`"required":[]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveMealTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_archive_meal",
		Description: "Archives a Meal the Owner no longer eats: it leaves the lists and can't be logged, " +
			"but the Entries logged from it stay. calories_restore_meal brings it back. Answers the Meal.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.archiveMealTool(ctx, arguments).Get()
		},
	}, {
		Name:        "calories_restore_meal",
		Description: "Brings an archived Meal back into use, to be logged again. Answers the Meal.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.restoreMealTool(ctx, arguments).Get()
		},
	}}
}

func (s *MealsService) archiveMealTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	return s.setArchivedAtTool(ctx, arguments, mo.Some(s.now()))
}

func (s *MealsService) restoreMealTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	return s.setArchivedAtTool(ctx, arguments, mo.None[time.Time]())
}

// setArchivedAtTool restores the Meal if archivedAt is None.
func (s *MealsService) setArchivedAtTool(ctx context.Context, arguments json.RawMessage, archivedAt mo.Option[time.Time]) mo.Result[any] {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	updateRes := s.meals.SetArchivedAt(ctx, args.ID, archivedAt)
	if updateRes.IsError() {
		if errors.Is(updateRes.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](utils.Invalid("there's no such Meal"))
		}
		return mo.Err[any](updateRes.Error())
	}
	meal := s.meals.Find(ctx, args.ID)
	if meal.IsError() {
		return mo.Err[any](meal.Error())
	}
	return mo.Ok[any](toMealJSON(meal.MustGet()))
}

func (s *MealsService) saveMealTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID     string              `json:"id"`
		Name   mo.Option[string]   `json:"name"`
		Kcal   mo.Option[int]      `json:"kcal"`
		Store  mo.Option[string]   `json:"store"`
		Emoji  mo.Option[string]   `json:"emoji"`
		Tags   mo.Option[[]string] `json:"tags"`
		Pinned mo.Option[bool]     `json:"pinned"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	// A new Meal starts empty; a saved one, as it is.
	var saved model.Meal
	kcal := args.Kcal
	if args.ID != "" {
		savedRes := s.meals.Find(ctx, args.ID)
		if savedRes.IsError() {
			if errors.Is(savedRes.Error(), coreutils.ErrNotFound) {
				return mo.Err[any](utils.Invalid("there's no such Meal"))
			}
			return mo.Err[any](savedRes.Error())
		}
		saved = savedRes.MustGet()
		kcal = mo.Some(args.Kcal.OrElse(saved.Kcal))
	}
	mealRes := fromMealBody(model.MealBody{
		Name:     args.Name.OrElse(saved.Name),
		Kcal:     kcal,
		Store:    mo.Some(args.Store.OrElse(saved.Store)),
		Emoji:    mo.Some(args.Emoji.OrElse(saved.Emoji)),
		ImageURL: mo.Some(saved.ImageURL),
		Tags:     args.Tags.OrElse(saved.Tags),
		Pinned:   args.Pinned.OrElse(saved.Pinned),
	})
	if mealRes.IsError() {
		return mo.Err[any](utils.Invalid(mealRes.Error().Error()))
	}
	meal := mealRes.MustGet()
	if args.ID == "" {
		meal.CreatedAt = s.now()
		insertion := s.meals.Insert(ctx, meal)
		if insertion.IsError() {
			return mo.Err[any](insertion.Error())
		}
		meal.ID = insertion.MustGet()
		return mo.Ok[any](toMealJSON(meal))
	}
	meal.ID, meal.CreatedAt, meal.ArchivedAt = saved.ID, saved.CreatedAt, saved.ArchivedAt
	updateRes := s.meals.Update(ctx, meal)
	if updateRes.IsError() {
		return mo.Err[any](updateRes.Error())
	}
	return mo.Ok[any](toMealJSON(meal))
}

func (s *MealsService) listMealsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Archived bool `json:"archived"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	var meals mo.Result[[]model.Meal]
	if args.Archived {
		meals = s.meals.List(ctx, true)
	} else {
		meals = s.quick(ctx)
	}
	if meals.IsError() {
		return mo.Err[any](meals.Error())
	}
	return mo.Ok[any](struct {
		Meals []model.MealJSON `json:"meals"`
	}{toMealJSONs(meals.MustGet())})
}
