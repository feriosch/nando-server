package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/calories/model"
	"github.com/feriosch/nando-server/internal/calories/utils"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

type EntriesService struct {
	entries     model.EntriesRepository
	meals       model.MealsRepository
	dailyLimits model.DailyLimitsRepository // to answer how a changed Day now stands
	core        coremodel.CoreService
	now         func() time.Time
}

func NewEntries(entries model.EntriesRepository, meals model.MealsRepository, dailyLimits model.DailyLimitsRepository,
	core coremodel.CoreService, now func() time.Time) *EntriesService {
	return &EntriesService{entries: entries, meals: meals, dailyLimits: dailyLimits, core: core, now: now}
}

func (s *EntriesService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calories/days/{day}/entries", s.listEntries)
	mux.HandleFunc("POST /api/calories/days/{day}/entries", s.quickLog)
}

// quickLog is the web app's one tap: Servings of a Meal, by the rules the Tool follows.
// One-offs and saveAsMeal stay the Calories Assistant's, so any other field is 400.
func (s *EntriesService) quickLog(w http.ResponseWriter, r *http.Request) {
	day, ok := utils.PathDay(w, r)
	if !ok {
		return
	}
	var body struct {
		MealID   string `json:"mealId"`
		Servings int    `json:"servings"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || body.MealID == "" {
		http.Error(w, "the body must be only a mealId and its servings", http.StatusBadRequest)
		return
	}
	if err := utils.CheckServings(body.Servings); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	entry := s.log(r.Context(), day, logRequest{MealID: mo.Some(body.MealID), EntryValues: model.EntryValues{Servings: body.Servings}})
	var refusal utils.Refusal
	if errors.As(entry.Error(), &refusal) {
		http.Error(w, refusal.Message, http.StatusConflict)
		return
	}
	if entry.IsError() {
		coreutils.ServerError(w, entry.Error())
		return
	}
	changed := s.changed(r.Context(), entry.MustGet())
	if changed.IsError() {
		coreutils.ServerError(w, changed.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusCreated, changed.MustGet())
}

func fromEntryValues(v model.EntryValues) mo.Result[model.Entry] {
	name := utils.CheckName("name", v.Name)
	if name.IsError() {
		return mo.Err[model.Entry](name.Error())
	}
	kcal := utils.CheckKcal("kcalPerServing", v.KcalPerServing)
	if kcal.IsError() {
		return mo.Err[model.Entry](kcal.Error())
	}
	if err := utils.CheckServings(v.Servings); err != nil {
		return mo.Err[model.Entry](err)
	}
	return mo.Ok(model.Entry{Name: name.MustGet(), KcalPerServing: kcal.MustGet(), Servings: v.Servings})
}

// checkEditable refuses a day outside the Editable Window.
func (s *EntriesService) checkEditable(ctx context.Context, day coremodel.Day) error {
	today, err := s.core.Today(ctx)
	if err != nil {
		return err
	}
	if !utils.InEditableWindow(day, today) {
		return utils.Refusal{Message: "only today and the 7 Days before it can be changed"}
	}
	return nil
}

func (s *EntriesService) listEntries(w http.ResponseWriter, r *http.Request) {
	day, ok := utils.PathDay(w, r)
	if !ok {
		return
	}
	entries := s.entries.ListOnDay(r.Context(), day)
	if entries.IsError() {
		coreutils.ServerError(w, entries.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, utils.ToEntryJSONs(entries.MustGet()))
}

// logRequest is a Meal and its Servings, or a one-off's own values.
type logRequest struct {
	MealID mo.Option[string] `json:"mealId"`
	model.EntryValues
	SaveAsMeal bool `json:"saveAsMeal"` // also saves a one-off as a Meal, which the Entry then belongs to
}

func (s *EntriesService) log(ctx context.Context, day coremodel.Day, req logRequest) mo.Result[model.Entry] {
	if err := s.checkEditable(ctx, day); err != nil {
		return mo.Err[model.Entry](err)
	}
	entryRes := s.requestedEntry(ctx, req)
	if entryRes.IsError() {
		return entryRes
	}
	entry := entryRes.MustGet()
	entry.Day, entry.LoggedAt = day, s.now()
	insertion := s.entries.Insert(ctx, entry)
	if insertion.IsError() {
		return mo.Err[model.Entry](insertion.Error())
	}
	entry.ID = insertion.MustGet()
	return mo.Ok(entry)
}

func (s *EntriesService) requestedEntry(ctx context.Context, req logRequest) mo.Result[model.Entry] {
	if mealID, ok := req.MealID.Get(); ok {
		if req.SaveAsMeal {
			return mo.Err[model.Entry](utils.Invalid("saveAsMeal is only for a one-off Entry, not one logged from a Meal"))
		}
		return s.entryFromMeal(ctx, mealID, req.Servings)
	}
	entryRes := fromEntryValues(req.EntryValues)
	if entryRes.IsError() {
		return mo.Err[model.Entry](utils.Invalid(entryRes.Error().Error()))
	}
	if !req.SaveAsMeal {
		return entryRes
	}
	entry := entryRes.MustGet()
	mealID := s.meals.Insert(ctx, model.Meal{
		Name:      entry.Name,
		Kcal:      entry.KcalPerServing,
		CreatedAt: s.now(),
	})
	if mealID.IsError() {
		return mo.Err[model.Entry](mealID.Error())
	}
	entry.MealID = mealID.MustGet()
	return mo.Ok(entry)
}

// entryFromMeal refuses an archived Meal.
func (s *EntriesService) entryFromMeal(ctx context.Context, mealID string, servings int) mo.Result[model.Entry] {
	if err := utils.CheckServings(servings); err != nil {
		return mo.Err[model.Entry](utils.Invalid(err.Error()))
	}
	mealRes := s.meals.Find(ctx, mealID)
	if mealRes.IsError() {
		if errors.Is(mealRes.Error(), coreutils.ErrNotFound) {
			return mo.Err[model.Entry](utils.Invalid("there's no such Meal"))
		}
		return mo.Err[model.Entry](mealRes.Error())
	}
	meal := mealRes.MustGet()
	if meal.ArchivedAt.IsPresent() {
		return mo.Err[model.Entry](utils.Invalid("that Meal is archived; restore it to log it"))
	}
	return mo.Ok(model.Entry{MealID: meal.ID, Name: meal.Name, KcalPerServing: meal.Kcal, Servings: servings})
}

// editableEntry refuses an Entry on a Day outside the Editable Window.
func (s *EntriesService) editableEntry(ctx context.Context, id string) mo.Result[model.Entry] {
	entryRes := s.entries.Find(ctx, id)
	if entryRes.IsError() {
		if errors.Is(entryRes.Error(), coreutils.ErrNotFound) {
			return mo.Err[model.Entry](utils.Refusal{Message: "there's no such Entry"})
		}
		return entryRes
	}
	if err := s.checkEditable(ctx, entryRes.MustGet().Day); err != nil {
		return mo.Err[model.Entry](err)
	}
	return entryRes
}

func (s *EntriesService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "calories_log_entry",
		Description: "Logs that the Owner ate something on a Day: either servings of a saved Meal (mealId), " +
			"which copies its name and kcal, or a one-off with its own name and kcalPerServing. " +
			"Answers the Entry, and the Day's Consumed Calories against its Daily Limit.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"day":{"type":"string","description":"The Day eaten on, YYYY-MM-DD in the Owner Time Zone; leave out for today."},` +
			`"mealId":{"type":"string","description":"The Meal eaten; leave out for a one-off."},` +
			`"name":{"type":"string","description":"A one-off's name."},` +
			`"kcalPerServing":{"type":"integer","description":"A one-off's kcal for one serving."},` +
			`"servings":{"type":"integer","description":"How many servings were eaten, 1 to 100."},` +
			`"saveAsMeal":{"type":"boolean","description":"Also save a one-off as a new Meal, to log it from later."}},` +
			`"required":["servings"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.logEntryTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_update_entry",
		Description: "Corrects an Entry: only the values sent change. Its Day must be in the Editable Window, " +
			"today and the 7 Days before it. Answers the Entry, and the Day's Consumed Calories against its Daily Limit.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string"},` +
			`"name":{"type":"string"},` +
			`"kcalPerServing":{"type":"integer"},` +
			`"servings":{"type":"integer","description":"1 to 100."}},` +
			`"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.updateEntryTool(ctx, arguments).Get()
		},
	}, {
		Name: "calories_delete_entry",
		Description: "Deletes an Entry, for something the Owner didn't eat or that was logged twice. It can't be undone. " +
			"Its Day must be in the Editable Window, today and the 7 Days before it. " +
			"Answers the Day's Consumed Calories against its Daily Limit without it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.deleteEntryTool(ctx, arguments).Get()
		},
	}}
}

func (s *EntriesService) deleteEntryTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	entryRes := s.editableEntry(ctx, args.ID)
	if entryRes.IsError() {
		return mo.Err[any](entryRes.Error())
	}
	entry := entryRes.MustGet()
	deletion := s.entries.Delete(ctx, entry.ID)
	if deletion.IsError() {
		return mo.Err[any](deletion.Error())
	}
	eaten := dayCalories(ctx, s.entries, s.dailyLimits, entry.Day)
	if eaten.IsError() {
		return mo.Err[any](eaten.Error())
	}
	return mo.Ok[any](struct {
		Day model.CaloriesJSON `json:"day"`
	}{toCaloriesJSON(eaten.MustGet().calories)})
}

func (s *EntriesService) updateEntryTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID             string            `json:"id"`
		Name           mo.Option[string] `json:"name"`
		KcalPerServing mo.Option[int]    `json:"kcalPerServing"`
		Servings       mo.Option[int]    `json:"servings"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	entryRes := s.editableEntry(ctx, args.ID)
	if entryRes.IsError() {
		return mo.Err[any](entryRes.Error())
	}
	entry := entryRes.MustGet()
	editedRes := fromEntryValues(model.EntryValues{
		Name:           args.Name.OrElse(entry.Name),
		KcalPerServing: mo.Some(args.KcalPerServing.OrElse(entry.KcalPerServing)),
		Servings:       args.Servings.OrElse(entry.Servings),
	})
	if editedRes.IsError() {
		return mo.Err[any](utils.Invalid(editedRes.Error().Error()))
	}
	edited := editedRes.MustGet()
	entry.Name, entry.KcalPerServing, entry.Servings = edited.Name, edited.KcalPerServing, edited.Servings
	updateRes := s.entries.Update(ctx, entry)
	if updateRes.IsError() {
		return mo.Err[any](updateRes.Error())
	}
	return mo.TupleToResult[any](s.changed(ctx, entry).Get())
}

func (s *EntriesService) logEntryTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Day string `json:"day"`
		logRequest
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	day := toolDay(ctx, s.core, args.Day)
	if day.IsError() {
		return mo.Err[any](day.Error())
	}
	entry := s.log(ctx, day.MustGet(), args.logRequest)
	if entry.IsError() {
		return mo.Err[any](entry.Error())
	}
	return mo.TupleToResult[any](s.changed(ctx, entry.MustGet()).Get())
}

// toolDay is the Day a Tool was sent, or today if it was sent none.
func toolDay(ctx context.Context, core coremodel.CoreService, day string) mo.Result[coremodel.Day] {
	if day == "" {
		return mo.TupleToResult(core.Today(ctx))
	}
	parsed, err := coremodel.ParseDay(day)
	if err != nil {
		return mo.Err[coremodel.Day](utils.Invalid("the Day must be YYYY-MM-DD"))
	}
	return mo.Ok(parsed)
}

// changedJSON has how the Entry's Day stands with the change.
type changedJSON struct {
	Entry model.EntryJSON    `json:"entry"`
	Day   model.CaloriesJSON `json:"day"`
}

func (s *EntriesService) changed(ctx context.Context, entry model.Entry) mo.Result[changedJSON] {
	eaten := dayCalories(ctx, s.entries, s.dailyLimits, entry.Day)
	if eaten.IsError() {
		return mo.Err[changedJSON](eaten.Error())
	}
	return mo.Ok(changedJSON{Entry: utils.ToEntryJSONs([]model.Entry{entry})[0], Day: toCaloriesJSON(eaten.MustGet().calories)})
}
